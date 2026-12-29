package doctor

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"

	doctorapi "github.com/anvh2/agentic-engineering/app/api/team"
)

// maxCodexMarketplaces bounds the CLI processes one plugin discovery starts.
const maxCodexMarketplaces = 8

// marketplaceName is what may be passed to `-m`; it cannot start with a dash,
// so a configuration value is never read as a flag.
var marketplaceName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

var codexMCPProvider = mcpProvider{
	binary:          "codex",
	args:            []string{"mcp", "list", "--json"},
	declaredWarning: codexDeclaredWarning,
	nativeWarning:   "Servers come from `codex mcp list`, including plugin-provided ones; connection is not health-checked by Codex",
	declared:        func(req Request) doctorapi.MCPInventory { return DiscoverCodexMCP(req.CodexHome, req.Project) },
	parse:           parseCodexMCP,
	unmatched:       func(string) (string, string) { return "Plugin or managed", "Global" },
}

// parseCodexMCP reads `codex mcp list --json`. The rows also carry transport
// env and headers, so the struct below deliberately declares only the fields
// that are safe to keep.
func parseCodexMCP(out []byte) ([]doctorapi.MCPServer, error) {
	var rows []struct {
		Name           string  `json:"name"`
		Enabled        *bool   `json:"enabled"`
		DisabledReason *string `json:"disabled_reason"`
	}
	if err := json.Unmarshal(out, &rows); err != nil {
		return nil, fmt.Errorf("%w: codex mcp list", errUnrecognized)
	}
	servers := make([]doctorapi.MCPServer, 0, len(rows))
	for _, row := range rows {
		if row.Name == "" || len(row.Name) > 128 {
			continue
		}
		enabled := enabledState(row.Enabled)
		connection := doctorapi.ConnectionUnverified
		if enabled == doctorapi.StateDisabled {
			connection = doctorapi.ConnectionDisabled
		}
		servers = append(servers, doctorapi.MCPServer{
			Name: row.Name, Enabled: enabled, Connection: connection, Origin: doctorapi.OriginNative,
		})
	}
	return servers, nil
}

// codexPlugins asks `codex plugin list --json` once per marketplace named by
// the configured plugin ids. An unscoped `codex plugin list` also queries
// remote marketplaces and did not return within minutes on a real install, so
// the scoped form is used. A marketplace whose call fails keeps its file
// declarations, and the warning names the reason.
func (d *Discoverer) codexPlugins(ctx context.Context, req Request) doctorapi.PluginInventory {
	declared := DiscoverCodexPluginConfig(req.CodexHome)
	marketplaces := codexMarketplaces(declared.Plugins)
	if len(marketplaces) == 0 {
		declared.Warnings = append(declared.Warnings, "No [plugins.*] declarations found in the Codex configuration")
		return declared
	}
	type listed struct {
		plugins []doctorapi.Plugin
		err     error
	}
	results := make([]listed, len(marketplaces))
	var wg sync.WaitGroup
	for i, marketplace := range marketplaces {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out, err := d.output(ctx, req.Home, "codex", "plugin", "list", "--json", "-m", marketplace)
			if err == nil {
				results[i].plugins, err = parseCodexPlugins(out)
			}
			results[i].err = err
		}()
	}
	wg.Wait()

	result := doctorapi.PluginInventory{Plugins: []doctorapi.Plugin{}, Warnings: []string{}}
	nativeIDs := map[string]bool{}
	failed := map[string]bool{}
	for i, marketplace := range marketplaces {
		if results[i].err != nil {
			failed[marketplace] = true
			result.Warnings = append(result.Warnings, "Native `codex plugin list` for "+marketplace+" unavailable ("+d.reason(results[i].err)+"); showing config.toml declarations")
			continue
		}
		for _, plugin := range results[i].plugins {
			nativeIDs[plugin.Name] = true
			result.Plugins = append(result.Plugins, plugin)
		}
	}
	for _, plugin := range declared.Plugins {
		if !nativeIDs[plugin.Name] {
			if !failed[pluginMarketplace(plugin.Name)] {
				// The CLI answered and did not list it: configured, not installed.
				plugin.Enabled = doctorapi.StateUnverified
			}
			result.Plugins = append(result.Plugins, plugin)
		}
	}
	sortPlugins(result.Plugins)
	result.Warnings = append(result.Warnings, declared.Warnings...)
	if len(failed) < len(marketplaces) {
		result.Warnings = append(result.Warnings, "Enabled state comes from `codex plugin list`; plugin-provided MCP servers are listed under MCP servers")
	}
	return result
}

func parseCodexPlugins(out []byte) ([]doctorapi.Plugin, error) {
	var listing struct {
		Installed []struct {
			PluginID string `json:"pluginId"`
			Version  string `json:"version"`
			Enabled  *bool  `json:"enabled"`
		} `json:"installed"`
	}
	if err := json.Unmarshal(out, &listing); err != nil {
		return nil, fmt.Errorf("%w: codex plugin list", errUnrecognized)
	}
	plugins := make([]doctorapi.Plugin, 0, len(listing.Installed))
	for _, row := range listing.Installed {
		if row.PluginID == "" || len(row.PluginID) > 256 {
			continue
		}
		plugins = append(plugins, doctorapi.Plugin{
			Name: row.PluginID, Scope: "user", Version: row.Version,
			Enabled: enabledState(row.Enabled), Origin: doctorapi.OriginNative,
		})
	}
	return plugins, nil
}

// codexMarketplaces returns the distinct marketplace suffixes of plugin ids
// such as "browser@openai-bundled".
func codexMarketplaces(plugins []doctorapi.Plugin) []string {
	var names []string
	for _, plugin := range plugins {
		if name := pluginMarketplace(plugin.Name); marketplaceName.MatchString(name) && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names[:min(len(names), maxCodexMarketplaces)]
}

func pluginMarketplace(id string) string {
	if at := strings.LastIndex(id, "@"); at >= 0 && at+1 < len(id) {
		return id[at+1:]
	}
	return ""
}
