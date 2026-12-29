package environment

import (
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	exemodels "github.com/anvh2/agentic-engineering/app/internal/service/execution/models"

	"github.com/anvh2/agentic-engineering/app/internal/models"
)

var toolMarkers = []struct{ file, tool string }{
	{"go.mod", "go"},
	{"package.json", "npm"},
	{"Cargo.toml", "cargo"},
	{"pyproject.toml", "python3"},
}

const linter = "golangci-lint"

var linterConfigs = []string{".golangci.yml", ".golangci.yaml", ".golangci.toml", ".golangci.json"}

const (
	maxManifestDepth = 3
	maxManifestScan  = 4000
)

var skippedDirectories = map[string]bool{
	"node_modules": true, "vendor": true, "dist": true, "build": true, "target": true,
	"testdata": true, "__pycache__": true,
}

func manifestDirectories(root string) []string {
	var found []string
	visited := 0
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil && entry != nil && entry.IsDir() {
			return fs.SkipDir
		}
		if err != nil {
			return nil
		}
		if !entry.IsDir() {
			return nil
		}
		relative, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return fs.SkipDir
		}
		if relative != "." {
			name := entry.Name()
			if strings.HasPrefix(name, ".") || skippedDirectories[name] || strings.Count(relative, string(filepath.Separator)) >= maxManifestDepth {
				return fs.SkipDir
			}
		}
		if visited++; visited > maxManifestScan {
			return fs.SkipAll
		}
		for _, marker := range toolMarkers {
			if _, statErr := os.Stat(filepath.Join(path, marker.file)); statErr == nil {
				found = append(found, relative)
				break
			}
		}
		return nil
	})
	return found
}

func Warnings(directory, searchPath string) []string {
	var warnings []string
	missing := map[string]bool{}
	directories := manifestDirectories(directory)
	if !onPath(linter, searchPath) && configuresLinter(directory, append([]string{"."}, directories...)) {
		warnings = append(warnings, missingTool(linter))
	}
	for _, relative := range directories {
		base := filepath.Join(directory, relative)
		for _, marker := range toolMarkers {
			if _, err := os.Stat(filepath.Join(base, marker.file)); err != nil {
				continue
			}
			if !onPath(marker.tool, searchPath) && !missing[marker.tool] {
				missing[marker.tool] = true
				warnings = append(warnings, missingTool(marker.tool))
			}
			if marker.tool == "npm" && declaresDependencies(base) && !dependenciesInstalled(base) {
				warnings = append(warnings, installAdvice(directory, relative))
			}
		}
	}
	return append(warnings, networkWarnings(directory, directories)...)
}

func declaresDependencies(dir string) bool {
	raw, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return false
	}
	var manifest struct {
		Dependencies         map[string]any `json:"dependencies"`
		DevDependencies      map[string]any `json:"devDependencies"`
		OptionalDependencies map[string]any `json:"optionalDependencies"`
		PeerDependencies     map[string]any `json:"peerDependencies"`
	}
	if json.Unmarshal(raw, &manifest) != nil {
		return false
	}
	return len(manifest.Dependencies)+len(manifest.DevDependencies)+len(manifest.OptionalDependencies)+len(manifest.PeerDependencies) > 0
}

func installAdvice(root, relative string) string {
	advice := filepath.ToSlash(filepath.Join(relative, "package.json")) + " has no installed node_modules; "
	for dir := relative; ; dir = filepath.Dir(dir) {
		for _, lock := range []string{"package-lock.json", "npm-shrinkwrap.json"} {
			if _, err := os.Stat(filepath.Join(root, dir, lock)); err == nil {
				return advice + "run npm ci in " + filepath.ToSlash(dir) + " before its checks (needs the npm cache or network access)"
			}
		}
		if dir == "." {
			return advice + "no npm lockfile exists, so npm ci cannot work: install with the package manager the repository names, or with npm install --no-package-lock, and add no lockfile"
		}
	}
}

func configuresLinter(root string, directories []string) bool {
	for _, relative := range directories {
		for _, name := range linterConfigs {
			if _, err := os.Stat(filepath.Join(root, relative, name)); err == nil {
				return true
			}
		}
	}
	return false
}

func missingTool(tool string) string { return tool + " was not found on the agent PATH" }

func Prompt(searchPath string, checkouts []workspace.Checkout, title, description string) string {
	if searchPath == "" {
		return ""
	}
	var limits []string
	add := func(limit string) {
		if !slices.Contains(limits, limit) {
			limits = append(limits, limit)
		}
	}
	for _, text := range []string{title, description} {
		if strings.Contains(text, linter) && !onPath(linter, searchPath) {
			add(missingTool(linter))
		}
	}
	for _, checkout := range checkouts {
		for _, warning := range Warnings(checkout.Dir, searchPath) {
			if len(checkouts) > 1 {
				warning = checkout.Repository.Name + ": " + warning
			}
			add(warning)
		}
	}
	if len(limits) == 0 {
		return ""
	}
	return "\n\nThe runtime checked your environment before this turn and found:\n- " + strings.Join(limits, "\n- ") +
		"\nDo not search for another copy of a missing tool or repeat a command that needs it. Run the checks you can, and report each check that could not run and why."
}

func onPath(tool, searchPath string) bool {
	for _, directory := range filepath.SplitList(searchPath) {
		if path, err := exec.LookPath(filepath.Join(directory, tool)); err == nil && path != "" {
			return true
		}
	}
	return false
}

var requiredProjectTools = map[string]bool{"git": true}

func CheckProjectTools(tools map[string]models.ProjectTool, searchPath string) (notes []string, err error) {
	names := make([]string, 0, len(tools))
	for name, tool := range tools {
		if tool.Enabled {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	for _, name := range names {
		switch name {
		case "git", "go", "node", "npm", "docker", "kubectl", "gh":
			if onPath(name, searchPath) {
				continue
			}
			if requiredProjectTools[name] {
				return notes, exemodels.NewPreflightError(nil, exemodels.CodeToolMissing, "executable."+name, "executable "+name+" on the agent PATH", "",
					"the project enables "+name+" but it is not on the agent PATH ("+searchPath+")",
					"Install "+name+" or add its directory to the PATH the application starts with, then retry.")
			}
			notes = append(notes, "Optional project tool "+name+" was not found on the agent PATH; work that needs it will be blocked")
		default:
			notes = append(notes, "Integration "+name+": availability is controlled by the native harness; not verified by host preflight")
		}
	}
	return notes, nil
}
