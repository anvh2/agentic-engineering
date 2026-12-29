package environment

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
)

// Agent turns run in the native sandbox without network access, so steps
// that download code fail inside the turn. These checks read files only and
// never use the network themselves.

var remotePlugin = regexp.MustCompile(`(?m)^\s*-?\s*remote:\s*(\S+)`)

// networkWarnings names the steps in a repository that will need the
// network: remote Buf plugins, and Go modules missing from the local module
// cache (a private module, or one never downloaded on this machine).
func networkWarnings(directory string, directories []string) []string {
	var warnings []string
	checked := append([]string{"."}, directories...)
	slices.Sort(checked)
	for _, relative := range slices.Compact(checked) {
		base := filepath.Join(directory, relative)
		warnings = append(warnings, bufWarnings(base, relative)...)
		if warning := goModuleWarning(base, relative); warning != "" {
			warnings = append(warnings, warning)
		}
	}
	return warnings
}

func bufWarnings(base, relative string) []string {
	configs, _ := filepath.Glob(filepath.Join(base, "buf.gen*.yaml"))
	var warnings []string
	for _, config := range configs {
		raw, err := os.ReadFile(config)
		if err != nil || len(raw) > maxManifestBytes {
			continue
		}
		var plugins []string
		for _, match := range remotePlugin.FindAllStringSubmatch(string(raw), -1) {
			plugins = append(plugins, strings.Trim(match[1], `"'`))
		}
		if len(plugins) == 0 {
			continue
		}
		warnings = append(warnings, fmt.Sprintf(
			"%s uses remote Buf plugins (%s), so buf generate needs network access that agent turns do not have. Generate the code before the turn, or use local plugins.",
			filepath.ToSlash(filepath.Join(relative, filepath.Base(config))), shortList(plugins)))
	}
	return warnings
}

func goModuleWarning(base, relative string) string {
	name := filepath.Join(base, "go.mod")
	raw, err := os.ReadFile(name)
	if err != nil || len(raw) > maxManifestBytes {
		return ""
	}
	if _, err := os.Stat(filepath.Join(base, "vendor", "modules.txt")); err == nil {
		return ""
	}
	file, err := modfile.Parse(name, raw, nil)
	if err != nil {
		return ""
	}
	cache := moduleCache()
	if cache == "" {
		return ""
	}
	replaced := map[string]bool{}
	for _, r := range file.Replace {
		replaced[r.Old.Path] = true
	}
	var missing []string
	for _, r := range file.Require {
		if replaced[r.Mod.Path] {
			continue
		}
		path, perr := module.EscapePath(r.Mod.Path)
		version, verr := module.EscapeVersion(r.Mod.Version)
		if perr != nil || verr != nil {
			continue
		}
		if _, err := os.Stat(filepath.Join(cache, "cache", "download", path, "@v", version+".zip")); err != nil {
			missing = append(missing, r.Mod.Path+" "+r.Mod.Version)
		}
	}
	if len(missing) == 0 {
		return ""
	}
	return fmt.Sprintf(
		"%s needs Go modules that are not in the module cache (%s); agent turns have no network, so run go mod download in the repository first (a private module also needs GOPRIVATE and credentials).",
		filepath.ToSlash(filepath.Join(relative, "go.mod")), shortList(missing))
}

// moduleCache finds the Go module cache the way the go command does,
// without running it: GOMODCACHE, then the first GOPATH entry, then ~/go.
func moduleCache() string {
	if cache := os.Getenv("GOMODCACHE"); cache != "" {
		return cache
	}
	if gopath := filepath.SplitList(os.Getenv("GOPATH")); len(gopath) > 0 && gopath[0] != "" {
		return filepath.Join(gopath[0], "pkg", "mod")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "go", "pkg", "mod")
}

func shortList(items []string) string {
	if len(items) <= 3 {
		return strings.Join(items, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(items[:3], ", "), len(items)-3)
}
