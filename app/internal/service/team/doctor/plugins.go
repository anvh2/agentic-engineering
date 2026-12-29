package doctor

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	doctorapi "github.com/anvh2/agentic-engineering/app/api/team"
)

func DiscoverClaudePlugins(home string) doctorapi.PluginInventory {
	result := doctorapi.PluginInventory{Plugins: []doctorapi.Plugin{}, Warnings: []string{}}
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
			scope := pluginScope(entry.Scope)
			if !seen[scope] {
				result.Plugins = append(result.Plugins, declaredPlugin(name, scope, doctorapi.StateUnverified))
				seen[scope] = true
			}
		}
	}
	sortPlugins(result.Plugins)
	result.Warnings = append(result.Warnings, "Installed declarations only; enabled state and workspace applicability are unverified")
	return result
}

var (
	codexPluginTable = regexp.MustCompile(`^\[\s*plugins\s*\.\s*("(?:[^"\\]|\\.)*"|'[^']*')\s*\]\s*(#.*)?$`)
	codexEnabledKey  = regexp.MustCompile(`^enabled\s*=\s*(true|false)\s*(#.*)?$`)
)

// DiscoverCodexPluginConfig reads the [plugins."<id>"] tables of the user's
// Codex config.toml. It is the file fallback when `codex plugin list` is not
// available; the enabled flag is what the file declares, not what Codex loaded.
func DiscoverCodexPluginConfig(codexHome string) doctorapi.PluginInventory {
	result := doctorapi.PluginInventory{Plugins: []doctorapi.Plugin{}, Warnings: []string{}}
	if codexHome == "" {
		result.Warnings = append(result.Warnings, "Codex home unavailable")
		return result
	}
	file, err := os.Open(filepath.Join(codexHome, "config.toml"))
	if os.IsNotExist(err) {
		return result
	}
	if err != nil {
		result.Warnings = append(result.Warnings, "Unable to read Codex plugin declarations")
		return result
	}
	defer file.Close()
	const maxBytes = 4 << 20
	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil || len(data) > maxBytes {
		result.Warnings = append(result.Warnings, "Invalid or oversized Codex configuration")
		return result
	}
	current := -1
	seen := map[string]bool{}
	lines := bufio.NewScanner(bytes.NewReader(data))
	lines.Buffer(make([]byte, 0, 64<<10), maxBytes)
	for lines.Scan() {
		line := strings.TrimSpace(lines.Text())
		if strings.HasPrefix(line, "[") {
			current = -1
			match := codexPluginTable.FindStringSubmatch(line)
			if match == nil {
				continue
			}
			id := match[1]
			if strings.HasPrefix(id, "'") {
				id = strings.Trim(id, "'")
			} else if id, err = strconv.Unquote(id); err != nil {
				continue
			}
			if id == "" || len(id) > 256 || seen[id] {
				continue
			}
			seen[id] = true
			result.Plugins = append(result.Plugins, declaredPlugin(id, "user", doctorapi.StateUnverified))
			current = len(result.Plugins) - 1
			continue
		}
		if current < 0 {
			continue
		}
		if match := codexEnabledKey.FindStringSubmatch(line); match != nil {
			result.Plugins[current].Enabled = doctorapi.StateDisabled
			if match[1] == "true" {
				result.Plugins[current].Enabled = doctorapi.StateEnabled
			}
		}
	}
	if lines.Err() != nil {
		result.Warnings = append(result.Warnings, "Invalid or oversized Codex configuration")
	}
	sortPlugins(result.Plugins)
	return result
}

// declaredPlugin describes a plugin found only in a file. enabled is what the
// file declares, or unverified when the file says nothing.
func declaredPlugin(name, scope, enabled string) doctorapi.Plugin {
	return doctorapi.Plugin{Name: name, Scope: scope, Enabled: enabled, Origin: doctorapi.OriginFile}
}

func pluginScope(scope string) string {
	switch scope {
	case "user", "project", "local", "managed":
		return scope
	}
	return "unknown"
}

func sortPlugins(plugins []doctorapi.Plugin) {
	sort.Slice(plugins, func(i, j int) bool {
		if plugins[i].Name == plugins[j].Name {
			return plugins[i].Scope < plugins[j].Scope
		}
		return plugins[i].Name < plugins[j].Name
	})
}
