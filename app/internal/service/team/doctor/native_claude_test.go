package doctor

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	doctorapi "github.com/anvh2/agentic-engineering/app/api/team"
)

func TestParseClaudeMCPStates(t *testing.T) {
	out := "Checking MCP server health…\n\n" +
		"claude.ai Claude Docs: https://api.anthropic.com/v1/pages/mcp - ✔ Connected\n" +
		"files: npx -y server --token=secret-argument - ✗ Failed to connect\n" +
		"remote: https://private.example/mcp?key=secret-key - ⚠ Needs authentication\n" +
		"project-tool: ./tool - ⏸ Pending approval\n" +
		"flaky: ./flaky - ✗ Not connected\n" +
		"odd: ./odd - something new\n"
	servers, err := parseClaudeMCP([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][2]string{
		"claude.ai Claude Docs": {"enabled", "connected"},
		"files":                 {"enabled", "failed"},
		"remote":                {"enabled", "needs authentication"},
		"project-tool":          {"unverified", "pending approval"},
		"flaky":                 {"unverified", "unverified"},
		"odd":                   {"unverified", "unverified"},
	}
	if len(servers) != len(want) {
		t.Fatalf("servers: %+v", servers)
	}
	for _, server := range servers {
		if got := [2]string{server.Enabled, server.Connection}; got != want[server.Name] || server.Origin != "native" {
			t.Errorf("%s: enabled/connection %v, want %v", server.Name, got, want[server.Name])
		}
	}
	data, _ := json.Marshal(servers)
	for _, secret := range []string{"secret-argument", "secret-key", "private.example", "api.anthropic.com"} {
		if strings.Contains(string(data), secret) {
			t.Errorf("command or URL value %q leaked", secret)
		}
	}
}

func TestParseClaudeMCPEmptyAndUnrecognized(t *testing.T) {
	for _, out := range []string{"", "No MCP servers configured. Use `claude mcp add` to add a server.\n", "Checking MCP server health…\n"} {
		servers, err := parseClaudeMCP([]byte(out))
		if err != nil || len(servers) != 0 {
			t.Errorf("%q: servers=%v err=%v", out, servers, err)
		}
	}
	for _, out := range []string{"Error: unknown option\n", "login required\n"} {
		if _, err := parseClaudeMCP([]byte(out)); !errors.Is(err, errUnrecognized) {
			t.Errorf("%q must not read as an empty list, err=%v", out, err)
		}
	}
}

func TestClaudeMCPMergesNativeConnectorsAndDeclaredFiles(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	writeInventoryFixture(t, filepath.Join(home, ".claude.json"), `{"mcpServers":{"files":{"command":"x"}}}`)
	writeInventoryFixture(t, filepath.Join(project, ".mcp.json"), `{"mcpServers":{"orphan":{"command":"y"}}}`)
	cli := &fakeCLI{responses: map[string]fakeResponse{"claude mcp list": {out: "Checking MCP server health…\n\n" +
		"claude.ai Claude Docs: https://example.invalid - ✔ Connected\n" +
		"files: npx server - ✔ Connected\n"}}}
	result := newTestDiscoverer(cli).MCP(context.Background(), Request{Harness: "CLAUDE", Home: home, Project: project})
	got := map[string]doctorapi.MCPServer{}
	for _, server := range result.Servers {
		got[server.Name] = server
	}
	if s := got["claude.ai Claude Docs"]; s.Source != "Account connector" || s.Connection != "connected" || s.Origin != "native" {
		t.Errorf("account connector: %+v", s)
	}
	if s := got["files"]; s.Source != "User" || s.Scope != "Global" || s.Connection != "connected" {
		t.Errorf("declared server keeps its file origin and gains native state: %+v", s)
	}
	if s := got["orphan"]; s.Origin != "file" || s.Connection != "unverified" || s.Enabled != "unverified" {
		t.Errorf("file-only server must stay unverified: %+v", s)
	}
	if strings.Contains(strings.Join(result.Warnings, "|"), "Declared servers only") {
		t.Errorf("declared-only warning must not remain next to native state: %v", result.Warnings)
	}
}

func TestParseClaudePlugins(t *testing.T) {
	plugins, err := parseClaudePlugins([]byte(`[
		{"id":"cc-plugin-agents-md@builtin","version":"unknown","scope":"user","enabled":true,"hasUserConfig":true},
		{"id":"cc-plugin-you-should-know@builtin","version":"unknown","scope":"user","enabled":false},
		{"id":"market@acme","version":"1.2.3","scope":"project"},
		{"id":"","scope":"user"}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	if len(plugins) != 3 {
		t.Fatalf("plugins: %+v", plugins)
	}
	wantEnabled := []string{"enabled", "disabled", "unverified"}
	for i, plugin := range plugins {
		if plugin.Enabled != wantEnabled[i] || plugin.Origin != "native" {
			t.Errorf("%s: %+v", plugin.Name, plugin)
		}
	}
	if plugins[2].Scope != "project" || plugins[2].Version != "1.2.3" {
		t.Errorf("scope/version: %+v", plugins[2])
	}
	if _, err := parseClaudePlugins([]byte("not json")); !errors.Is(err, errUnrecognized) {
		t.Errorf("invalid JSON: %v", err)
	}
	if empty, err := parseClaudePlugins([]byte("[]")); err != nil || len(empty) != 0 {
		t.Errorf("empty list: %v %v", empty, err)
	}
}

func TestClaudePluginsUseNativeListIncludingBuiltinAndDisabled(t *testing.T) {
	cli := &fakeCLI{responses: map[string]fakeResponse{"claude plugin list --json": {out: `[
		{"id":"cc-plugin-privacy@builtin","version":"unknown","scope":"user","enabled":true},
		{"id":"cc-plugin-you-should-know@builtin","version":"unknown","scope":"user","enabled":false}]`}}}
	result := newTestDiscoverer(cli).Plugins(context.Background(), Request{Harness: "CLAUDE", Home: t.TempDir()})
	if len(result.Plugins) != 2 || result.Plugins[0].Enabled != "enabled" || result.Plugins[1].Enabled != "disabled" {
		t.Fatalf("builtin and disabled plugins: %+v", result.Plugins)
	}
}

func TestClaudePluginsInvalidNativeOutputFallsBack(t *testing.T) {
	cli := &fakeCLI{responses: map[string]fakeResponse{"claude plugin list --json": {out: "Error: not json"}}}
	result := newTestDiscoverer(cli).Plugins(context.Background(), Request{Harness: "CLAUDE", Home: t.TempDir()})
	if len(result.Plugins) != 0 || !strings.Contains(strings.Join(result.Warnings, "|"), "not recognized") {
		t.Fatalf("invalid output must fall back with a reason: %+v", result)
	}
}
