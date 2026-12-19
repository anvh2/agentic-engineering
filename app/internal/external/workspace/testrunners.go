package workspace

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// TestRunner is a JavaScript test runner that, run in the canonical
// checkout, also collects the test files of issue worktrees under
// .worktrees/, with the ignore setting that keeps them out.
type TestRunner struct {
	Name   string
	Ignore string
}

// WorktreeCollectors lists the test runners of the repository at root that
// would collect tests under .worktrees/: Jest and Vitest do not skip that
// folder by default. A runner whose config, or package.json, already names
// .worktrees is left out.
func WorktreeCollectors(root string) []TestRunner {
	raw, _ := os.ReadFile(filepath.Join(root, "package.json"))
	var manifest struct {
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
		Scripts         map[string]string `json:"scripts"`
		Jest            json.RawMessage   `json:"jest"`
	}
	_ = json.Unmarshal(raw, &manifest)
	uses := func(name string) bool {
		if _, ok := manifest.Dependencies[name]; ok {
			return true
		}
		if _, ok := manifest.DevDependencies[name]; ok {
			return true
		}
		for _, script := range manifest.Scripts {
			if strings.Contains(script, name) {
				return true
			}
		}
		return false
	}
	// configs reports whether root holds a config file of the runner, and
	// whether one names .worktrees. A vite.config counts only for ignoring,
	// since Vite alone runs no tests.
	configs := func(prefixes ...string) (found bool, ignores bool) {
		entries, _ := os.ReadDir(root)
		for _, entry := range entries {
			for _, prefix := range prefixes {
				if entry.IsDir() || !strings.HasPrefix(entry.Name(), prefix+".") {
					continue
				}
				found = found || prefix != "vite.config"
				if body, err := os.ReadFile(filepath.Join(root, entry.Name())); err == nil && strings.Contains(string(body), ".worktrees") {
					ignores = true
				}
			}
		}
		return found, ignores
	}
	var runners []TestRunner
	jestConfig, jestIgnores := configs("jest.config")
	if (uses("jest") || jestConfig || len(manifest.Jest) > 0) && !jestIgnores && !strings.Contains(string(manifest.Jest), ".worktrees") {
		runners = append(runners, TestRunner{Name: "Jest", Ignore: `add "<rootDir>/.worktrees/" to testPathIgnorePatterns and modulePathIgnorePatterns`})
	}
	vitestConfig, vitestIgnores := configs("vitest.config", "vite.config")
	if (uses("vitest") || vitestConfig) && !vitestIgnores {
		runners = append(runners, TestRunner{Name: "Vitest", Ignore: `add "**/.worktrees/**" to test.exclude, next to the default excludes`})
	}
	return runners
}
