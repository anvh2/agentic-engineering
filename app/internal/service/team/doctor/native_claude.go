package doctor

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	doctorapi "github.com/anvh2/agentic-engineering/app/api/team"
)

var claudeMCPProvider = mcpProvider{
	binary:          "claude",
	args:            []string{"mcp", "list"},
	declaredWarning: claudeDeclaredWarning,
	nativeWarning:   "Connection state comes from `claude mcp list`, which health-checks approved servers when it runs",
	declared:        func(req Request) doctorapi.MCPInventory { return DiscoverClaudeMCP(req.Home, req.Project) },
	parse:           parseClaudeMCP,
	unmatched: func(name string) (string, string) {
		if strings.HasPrefix(name, "claude.ai ") {
			return "Account connector", "Account"
		}
		return "Native CLI", "Unknown"
	},
}

// parseClaudeMCP reads `claude mcp list`, which has no structured output:
//
//	Checking MCP server health…
//	<name>: <command or URL> - <glyph> <status>
//
// Only the name and status are kept; the command or URL can carry arguments or
// tokens. Output that matches neither shape is rejected rather than read as an
// empty list.
func parseClaudeMCP(out []byte) ([]doctorapi.MCPServer, error) {
	servers := []doctorapi.MCPServer{}
	lines := bufio.NewScanner(bytes.NewReader(out))
	lines.Buffer(make([]byte, 0, 64<<10), maxNativeOutput)
	for lines.Scan() {
		line := strings.TrimSpace(lines.Text())
		lower := strings.ToLower(line)
		if line == "" || strings.HasPrefix(lower, "checking mcp server health") || strings.HasPrefix(lower, "no mcp servers") {
			continue
		}
		nameEnd, statusStart := strings.Index(line, ": "), strings.LastIndex(line, " - ")
		if nameEnd <= 0 || statusStart < nameEnd {
			return nil, fmt.Errorf("%w: unexpected line in claude mcp list", errUnrecognized)
		}
		name := strings.TrimSpace(line[:nameEnd])
		if name == "" || len(name) > 128 {
			return nil, fmt.Errorf("%w: invalid server name in claude mcp list", errUnrecognized)
		}
		enabled, connection := claudeMCPState(line[statusStart+3:])
		servers = append(servers, doctorapi.MCPServer{
			Name: name, Enabled: enabled, Connection: connection, Origin: doctorapi.OriginNative,
		})
	}
	if err := lines.Err(); err != nil {
		return nil, fmt.Errorf("%w: %v", errUnrecognized, err)
	}
	return servers, nil
}

// claudeMCPState maps the status text after the glyph. Text it does not know
// stays unverified instead of guessing.
func claudeMCPState(status string) (enabled, connection string) {
	text := strings.ToLower(status)
	switch {
	case strings.Contains(text, "failed"):
		return doctorapi.StateEnabled, doctorapi.ConnectionFailed
	case strings.Contains(text, "authentication"):
		return doctorapi.StateEnabled, doctorapi.ConnectionNeedsAuth
	case strings.Contains(text, "pending"):
		return doctorapi.StateUnverified, doctorapi.ConnectionPending
	case strings.Contains(text, "disabled"):
		return doctorapi.StateDisabled, doctorapi.ConnectionDisabled
	case strings.Contains(text, "not connected"), strings.Contains(text, "disconnected"):
		return doctorapi.StateUnverified, doctorapi.ConnectionUnverified
	case strings.Contains(text, "connected"):
		return doctorapi.StateEnabled, doctorapi.ConnectionConnected
	}
	return doctorapi.StateUnverified, doctorapi.ConnectionUnverified
}

// claudePlugins prefers `claude plugin list --json`, which includes built-in
// plugins; the registry file is the fallback.
func (d *Discoverer) claudePlugins(ctx context.Context, req Request) doctorapi.PluginInventory {
	out, err := d.output(ctx, req.Home, "claude", "plugin", "list", "--json")
	var plugins []doctorapi.Plugin
	if err == nil {
		plugins, err = parseClaudePlugins(out)
	}
	if err != nil {
		fallback := DiscoverClaudePlugins(req.Home)
		fallback.Warnings = append(fallback.Warnings, "Native `claude plugin list` unavailable ("+d.reason(err)+"); showing the installed plugin registry only")
		return fallback
	}
	sortPlugins(plugins)
	return doctorapi.PluginInventory{
		Plugins:  plugins,
		Warnings: []string{"Enabled state comes from `claude plugin list`; workspace applicability is not verified"},
	}
}

func parseClaudePlugins(out []byte) ([]doctorapi.Plugin, error) {
	var rows []struct {
		ID      string `json:"id"`
		Version string `json:"version"`
		Scope   string `json:"scope"`
		Enabled *bool  `json:"enabled"`
	}
	if err := json.Unmarshal(out, &rows); err != nil {
		return nil, fmt.Errorf("%w: claude plugin list", errUnrecognized)
	}
	plugins := make([]doctorapi.Plugin, 0, len(rows))
	for _, row := range rows {
		if row.ID == "" || len(row.ID) > 256 {
			continue
		}
		plugins = append(plugins, doctorapi.Plugin{
			Name: row.ID, Scope: pluginScope(row.Scope), Version: row.Version,
			Enabled: enabledState(row.Enabled), Origin: doctorapi.OriginNative,
		})
	}
	return plugins, nil
}

// enabledState reports unverified when the CLI omitted the flag, so a missing
// field is never read as disabled.
func enabledState(enabled *bool) string {
	switch {
	case enabled == nil:
		return doctorapi.StateUnverified
	case *enabled:
		return doctorapi.StateEnabled
	}
	return doctorapi.StateDisabled
}
