package doctor

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
)

type Plugin struct {
	Name  string `json:"name"`
	Scope string `json:"scope"`
}

type PluginInventory struct {
	Plugins  []Plugin `json:"plugins"`
	Warnings []string `json:"warnings"`
}

// DiscoverClaudePlugins reports installed registry entries, not enabled state.
func DiscoverClaudePlugins(home string) PluginInventory {
	result := PluginInventory{Plugins: []Plugin{}, Warnings: []string{}}
	if home == "" {
		result.Warnings = append(result.Warnings, "User home unavailable")
		return result
	}
	f, err := os.Open(filepath.Join(home, ".claude", "plugins", "installed_plugins.json"))
	if err != nil {
		result.Warnings = append(result.Warnings, "Installed plugin registry unavailable")
		return result
	}
	defer f.Close()
	const limit = 4 << 20
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	var registry struct {
		Version int `json:"version"`
		Plugins map[string][]struct {
			Scope string `json:"scope"`
		} `json:"plugins"`
	}
	if err != nil || len(data) > limit || json.Unmarshal(data, &registry) != nil || registry.Version != 2 {
		result.Warnings = append(result.Warnings, "Unsupported or invalid plugin registry")
		return result
	}
	for name, entries := range registry.Plugins {
		seen := map[string]bool{}
		for _, entry := range entries {
			scope := entry.Scope
			switch scope {
			case "user", "project", "local", "managed":
			default:
				scope = "unknown"
			}
			if !seen[scope] {
				result.Plugins = append(result.Plugins, Plugin{Name: name, Scope: scope})
				seen[scope] = true
			}
		}
	}
	sort.Slice(result.Plugins, func(i, j int) bool {
		if result.Plugins[i].Name == result.Plugins[j].Name {
			return result.Plugins[i].Scope < result.Plugins[j].Scope
		}
		return result.Plugins[i].Name < result.Plugins[j].Name
	})
	result.Warnings = append(result.Warnings, "Installed declarations only; enabled state and workspace applicability are unverified")
	return result
}
