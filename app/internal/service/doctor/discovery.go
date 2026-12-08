// Package doctor provides read-only environment diagnostics.
package doctor

import (
	"os"
	"path/filepath"
	"sort"
)

// Skill describes a filesystem candidate, not a verified native capability.
type Skill struct {
	Name   string `json:"name"`
	Source string `json:"source"`
	Scope  string `json:"scope"`
	Path   string `json:"path"`
}

// Inventory explicitly distinguishes incomplete discovery from an empty inventory.
type Inventory struct {
	Skills   []Skill  `json:"skills"`
	Warnings []string `json:"warnings"`
}

// DiscoverSkills enumerates conventional skill directories without reading
// skill bodies, executing commands, or modifying native settings.
// Project roots must be supplied by the trusted workspace resolver.
func DiscoverSkills(home, project, harness string) Inventory {
	result := Inventory{Skills: []Skill{}, Warnings: []string{}}
	type root struct {
		path, source, scope string
	}
	var roots []root
	switch harness {
	case "Claude":
		if home != "" {
			roots = append(roots, root{filepath.Join(home, ".claude", "skills"), "User", "Global"})
		}
		if project != "" {
			roots = append(roots, root{filepath.Join(project, ".claude", "skills"), "Project", "Local"})
		}
	case "Codex":
		if home != "" {
			roots = append(roots, root{filepath.Join(home, ".agents", "skills"), "User", "Global"})
		}
		if project != "" {
			roots = append(roots, root{filepath.Join(project, ".agents", "skills"), "Project", "Local"})
		}
	default:
		result.Warnings = append(result.Warnings, "Unsupported harness")
		return result
	}
	for _, r := range roots {
		entries, err := os.ReadDir(r.path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			result.Warnings = append(result.Warnings, "Unable to inspect "+r.source+" skill directory")
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			path := filepath.Join(r.path, entry.Name(), "SKILL.md")
			info, err := os.Lstat(path)
			if err == nil && info.Mode().IsRegular() {
				result.Skills = append(result.Skills, Skill{Name: entry.Name(), Source: r.source, Scope: r.scope, Path: path})
			}
		}
	}
	sort.Slice(result.Skills, func(i, j int) bool {
		return result.Skills[i].Path < result.Skills[j].Path
	})
	result.Warnings = append(result.Warnings, "Filesystem candidates only; built-in, synced, plugin, managed and custom-path skills are not verified")
	return result
}
