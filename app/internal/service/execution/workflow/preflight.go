package issues

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/external/discovery"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	configuration "github.com/anvh2/agentic-engineering/app/internal/service/configuration/model"
	projectmodel "github.com/anvh2/agentic-engineering/app/internal/service/project/model"
	team "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
)

// toolMarkers map a project file to the command its checks need.
var toolMarkers = []struct{ file, tool string }{
	{"go.mod", "go"},
	{"package.json", "npm"},
	{"Cargo.toml", "cargo"},
	{"pyproject.toml", "python3"},
}

// linter is the one check tool that no manifest reveals; its configuration
// files do.
const linter = "golangci-lint"

var linterConfigs = []string{".golangci.yml", ".golangci.yaml", ".golangci.toml", ".golangci.json"}

const (
	// maxManifestDepth bounds how far below the checkout root a nested module
	// or package is looked for; maxManifestScan bounds the directories visited.
	maxManifestDepth = 3
	maxManifestScan  = 4000
)

// skippedDirectories never hold the repository's own manifests.
var skippedDirectories = map[string]bool{
	"node_modules": true, "vendor": true, "dist": true, "build": true, "target": true,
	"testdata": true, "__pycache__": true,
}

// manifestDirectories lists the directories, relative to root and root first,
// that hold a tool marker. It follows the repository's own layout instead of a
// fixed list, so nested modules, monorepo packages and workspaces are found.
// Hidden directories (including .git and .worktrees), dependency and build
// output directories are skipped, and symbolic links are not followed.
func manifestDirectories(root string) []string {
	var found []string
	visited := 0
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			if entry != nil && entry.IsDir() {
				return fs.SkipDir
			}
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

// environmentWarnings reports what is likely to stop a test run in a worktree
// without making the repository unusable. It runs nothing and grants nothing;
// the agents still verify for themselves.
func environmentWarnings(directory, searchPath string) []string {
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
	return warnings
}

// declaresDependencies reports whether a package needs an install at all. A
// package.json that cannot be read is reported by the environment check.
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

// installAdvice names an install command that can succeed: npm ci always fails
// without a lockfile, and an npm workspace keeps its lockfile in a directory
// above the package (Benchmark V1, finding F1).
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

// environmentPrompt tells an agent what its worktrees lack, so it does not
// spend requests on finding it out. It looks again for every turn, because an
// earlier turn may have installed something. It is empty when nothing is
// missing.
func environmentPrompt(p *participant, checkouts []workspace.Checkout, request StartRequest) string {
	if p.searchPath == "" {
		return "" // never checked, so nothing is known to be missing
	}
	var limits []string
	add := func(limit string) {
		if !slices.Contains(limits, limit) {
			limits = append(limits, limit)
		}
	}
	for _, text := range []string{request.Title, request.Description} {
		if strings.Contains(text, linter) && !onPath(linter, p.searchPath) {
			add(missingTool(linter))
		}
	}
	for _, checkout := range checkouts {
		for _, warning := range environmentWarnings(checkout.Dir, p.searchPath) {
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

// requiredProjectTools are enabled project tools whose absence blocks every
// execution. Anything else a project enables is advisory: it is reported, and
// work that does not need it still runs. The tools a repository itself needs
// are derived from its manifests by environmentCheck.
var requiredProjectTools = map[string]bool{"git": true}

// checkProjectTools applies the project's enabled tools to searchPath. A
// missing required tool fails; a missing optional one, or an integration the
// native harness owns, is returned as a note for the Execution Log.
func checkProjectTools(tools map[string]projectmodel.ProjectTool, searchPath string) (notes []string, err error) {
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
				return notes, newPreflightError(nil, codeToolMissing, "executable."+name, "executable "+name+" on the agent PATH", "",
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

// preflightTools verifies the environment each participant finds in the worktrees. A
// failed requirement returns a *PreflightError naming the repository; what
// merely may get in the way is recorded as a warning.
func (s *Service) preflightTools(ctx context.Context, e *execution) error {
	searchPath := agent.ResolvedPATH()
	if e.projectSnapshot != nil {
		notes, err := checkProjectTools(e.projectSnapshot.Tools, searchPath)
		s.mu.Lock()
		for _, note := range notes {
			s.recordLocked(e, "preflight", "Runtime", note)
		}
		s.mu.Unlock()
		if err != nil {
			return err
		}
	}
	for _, p := range []*participant{&e.assignee, &e.reviewer} {
		if err := s.preflightParticipant(ctx, e, p); err != nil {
			return err
		}
	}
	return nil
}

// preflightParticipant checks the worktrees of one agent with the PATH that
// agent's harness resolves tools from. The assignee and the reviewer can run
// different toolchains from the same machine, so each is verified on its own.
func (s *Service) preflightParticipant(ctx context.Context, e *execution, p *participant) error {
	label := fmt.Sprintf("%s (%s, %s)", p.profile.Name, p.profile.Role, p.profile.Harness)
	// An unsupported configuration is refused before any native process starts,
	// with the values the harness accepts, never left to fail inside a turn.
	if err := team.ValidateEffort(p.profile.Harness, p.profile.Effort); err != nil {
		failure := newPreflightError(nil, codeUnsupportedEffort, "agent.effort", "a reasoning effort "+p.profile.Harness+" accepts", "",
			err.Error(), "Change the agent's reasoning effort in Team, or clear it to use the native default, then retry.")
		failure.Agent = sanitizeDiagnostic(label)
		return failure
	}
	// The role's saved launch preferences are resolved as its turns resolve
	// them, so an override the harness cannot enforce fails here, before any
	// agent works, instead of at that role's first turn. Whether an override
	// is enforceable does not depend on the runtime profile, so the settings
	// are not read again here.
	if _, err := s.launchConfig(ctx, p, harnessKind(p.profile.Harness), configuration.NativeProfileNative); err != nil {
		return err
	}
	searchPath, probeErr := agent.HarnessSearchPath(ctx, harnessKind(p.profile.Harness), s.probeTimeout)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if probeErr != nil {
		// The application PATH says nothing about the environment this harness
		// resolves tools in (AEP-07), so a failed probe is a failed check, not a
		// reason to approve the worktree against a different PATH.
		failure := newPreflightError(nil, codeHarnessPathUnknown, "harness.path", "a verified tool search path for "+p.profile.Harness, "",
			"the "+p.profile.Harness+" harness PATH could not be probed: "+probeErr.Error(),
			"Fix the login shell so it starts cleanly, or retry; the application PATH is not accepted as evidence for this harness.")
		failure.Agent = sanitizeDiagnostic(label)
		return failure
	}
	for _, checkout := range e.checkouts {
		if err := environmentCheck(ctx, checkout.Dir, searchPath, s.probeTimeout); err != nil {
			if failure := preflightFailure(err); failure != nil {
				if failure.Repository == "" {
					failure.Repository = sanitizeDiagnostic(checkout.Repository.Name)
				}
				failure.Agent = sanitizeDiagnostic(label)
			}
			return err
		}
		warnings := environmentWarnings(checkout.Dir, searchPath)
		home, _ := os.UserHomeDir()
		for _, file := range oversizedInstructionFiles(checkout.Dir, home) {
			warnings = append(warnings, instructionWarning(file, home))
		}
		if len(warnings) == 0 {
			continue
		}
		s.mu.Lock()
		s.recordLocked(e, "preflight", "Runtime", label+": "+checkout.Repository.Name+": "+strings.Join(warnings, "; "))
		s.mu.Unlock()
	}
	p.searchPath = searchPath
	return nil
}

// harnessKind maps a Team harness name to the native harness it runs.
func harnessKind(harness string) agent.Kind {
	if strings.EqualFold(harness, string(agent.Codex)) {
		return agent.Codex
	}
	return agent.Claude
}

// recordModelRejection tells the Director which models the account offers.
func (s *Service) recordModelRejection(e *execution, p *participant, err error) {
	var unavailable *discovery.ModelUnavailableError
	if !errors.As(err, &unavailable) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recordLocked(e, "preflight", "Runtime", p.profile.Name+": "+unavailable.Error())
}
