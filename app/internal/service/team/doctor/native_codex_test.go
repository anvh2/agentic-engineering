package doctor

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	doctorapi "github.com/anvh2/agentic-engineering/app/api/team"
)

const codexListFixture = `[
 {"name":"codex_app","enabled":false,"disabled_reason":null,"transport":{"type":"stdio","command":"/plugins/launch","args":["./server.mjs"],"env":{"TOKEN":"secret-env"},"env_vars":["SECRET_VAR"],"cwd":null},"auth_status":"unsupported"},
 {"name":"cua_repl","enabled":true,"disabled_reason":null,"transport":{"type":"stdio","command":"/app/node_repl","args":[],"env":{"KEY":"secret-key"}},"auth_status":"unsupported"},
 {"name":"node_repl","enabled":true,"transport":{"type":"streamable_http","url":"https://private.example","http_headers":{"Authorization":"Bearer secret-token"}}}
]`

func TestParseCodexMCPKeepsOnlySafeFields(t *testing.T) {
	servers, err := parseCodexMCP([]byte(codexListFixture))
	if err != nil {
		t.Fatal(err)
	}
	if len(servers) != 3 {
		t.Fatalf("servers: %+v", servers)
	}
	if s := servers[0]; s.Enabled != "disabled" || s.Connection != "disabled" {
		t.Errorf("disabled server: %+v", s)
	}
	if s := servers[1]; s.Enabled != "enabled" || s.Connection != "unverified" {
		t.Errorf("Codex does not health-check, so connection stays unverified: %+v", s)
	}
	data, _ := json.Marshal(servers)
	for _, secret := range []string{"secret-env", "SECRET_VAR", "secret-key", "private.example", "secret-token", "/plugins/launch"} {
		if strings.Contains(string(data), secret) {
			t.Errorf("transport value %q leaked", secret)
		}
	}
	if missing, err := parseCodexMCP([]byte(`[{"name":"x"}]`)); err != nil || missing[0].Enabled != "unverified" {
		t.Errorf("a missing enabled flag must not read as disabled: %+v %v", missing, err)
	}
	if _, err := parseCodexMCP([]byte("Error: nope")); !errors.Is(err, errUnrecognized) {
		t.Errorf("invalid JSON: %v", err)
	}
}

func TestCodexMCPIncludesPluginProvidedServers(t *testing.T) {
	codexHome := t.TempDir()
	writeInventoryFixture(t, filepath.Join(codexHome, "config.toml"), "[mcp_servers.node_repl]\ncommand = \"private\"\n")
	cli := &fakeCLI{responses: map[string]fakeResponse{"codex mcp list --json": {out: codexListFixture}}}
	result := newTestDiscoverer(cli).MCP(context.Background(), Request{Harness: "CODEX", CodexHome: codexHome})
	got := map[string]doctorapi.MCPServer{}
	for _, server := range result.Servers {
		got[server.Name] = server
	}
	if s := got["node_repl"]; s.Source != "User" || s.Origin != "native" {
		t.Errorf("declared server: %+v", s)
	}
	if s := got["cua_repl"]; s.Source != "Plugin or managed" || s.Enabled != "enabled" {
		t.Errorf("plugin-provided server: %+v", s)
	}
	if s := got["codex_app"]; s.Enabled != "disabled" {
		t.Errorf("disabled plugin server: %+v", s)
	}
}

func codexPluginConfig(t *testing.T) string {
	t.Helper()
	codexHome := t.TempDir()
	writeInventoryFixture(t, filepath.Join(codexHome, "config.toml"), `[plugins."browser@openai-bundled"]
enabled = true

[plugins."documents@openai-primary-runtime"]
enabled = false
`)
	return codexHome
}

func TestCodexPluginsAreListedPerMarketplaceNeverUnscoped(t *testing.T) {
	cli := &fakeCLI{responses: map[string]fakeResponse{
		"codex plugin list --json -m openai-bundled":         {out: `{"installed":[{"pluginId":"browser@openai-bundled","version":"1.0","installed":true,"enabled":true}],"available":[]}`},
		"codex plugin list --json -m openai-primary-runtime": {out: `{"installed":[{"pluginId":"documents@openai-primary-runtime","version":"2.0","enabled":false}],"available":[{"pluginId":"extra@openai-primary-runtime"}]}`},
	}}
	result := newTestDiscoverer(cli).Plugins(context.Background(), Request{Harness: "CODEX", Home: t.TempDir(), CodexHome: codexPluginConfig(t)})
	for _, call := range cli.calls {
		if !strings.Contains(call, " -m ") {
			t.Errorf("an unscoped plugin list queries remote marketplaces and can hang: %q", call)
		}
	}
	if len(result.Plugins) != 2 {
		t.Fatalf("available-but-uninstalled plugins must not be listed: %+v", result.Plugins)
	}
	if p := result.Plugins[0]; p.Name != "browser@openai-bundled" || p.Enabled != "enabled" || p.Origin != "native" || p.Version != "1.0" {
		t.Errorf("enabled plugin: %+v", p)
	}
	if p := result.Plugins[1]; p.Enabled != "disabled" || p.Origin != "native" {
		t.Errorf("disabled plugin: %+v", p)
	}
}

func TestCodexPluginsMarketplaceFailureKeepsConfigDeclarations(t *testing.T) {
	cli := &fakeCLI{responses: map[string]fakeResponse{
		"codex plugin list --json -m openai-bundled":         {out: `{"installed":[{"pluginId":"browser@openai-bundled","enabled":true}]}`},
		"codex plugin list --json -m openai-primary-runtime": {block: true},
	}}
	d := newTestDiscoverer(cli)
	d.Timeout = 50 * time.Millisecond
	result := d.Plugins(context.Background(), Request{Harness: "CODEX", Home: t.TempDir(), CodexHome: codexPluginConfig(t)})
	got := map[string]doctorapi.Plugin{}
	for _, plugin := range result.Plugins {
		got[plugin.Name] = plugin
	}
	if p := got["browser@openai-bundled"]; p.Origin != "native" || p.Enabled != "enabled" {
		t.Errorf("answered marketplace: %+v", p)
	}
	if p := got["documents@openai-primary-runtime"]; p.Origin != "file" || p.Enabled != "disabled" {
		t.Errorf("timed-out marketplace keeps the config-declared flag as file evidence: %+v", p)
	}
	if !strings.Contains(strings.Join(result.Warnings, "|"), "openai-primary-runtime unavailable (timed out") {
		t.Errorf("warning must name the marketplace and reason: %v", result.Warnings)
	}
}

func TestCodexPluginsConfiguredButNotInstalledStayUnverified(t *testing.T) {
	cli := &fakeCLI{responses: map[string]fakeResponse{
		"codex plugin list --json -m openai-bundled":         {out: `{"installed":[]}`},
		"codex plugin list --json -m openai-primary-runtime": {out: `{"installed":[]}`},
	}}
	result := newTestDiscoverer(cli).Plugins(context.Background(), Request{Harness: "CODEX", Home: t.TempDir(), CodexHome: codexPluginConfig(t)})
	if len(result.Plugins) != 2 {
		t.Fatalf("plugins: %+v", result.Plugins)
	}
	for _, plugin := range result.Plugins {
		if plugin.Origin != "file" || plugin.Enabled != "unverified" {
			t.Errorf("a plugin the CLI does not list must not claim an enabled state: %+v", plugin)
		}
	}
}

func TestCodexPluginsCLIUnavailableUsesConfig(t *testing.T) {
	d := newTestDiscoverer(&fakeCLI{})
	d.Locate = func(string) (string, error) { return "", errors.New("not found") }
	result := d.Plugins(context.Background(), Request{Harness: "CODEX", Home: t.TempDir(), CodexHome: codexPluginConfig(t)})
	if len(result.Plugins) != 2 || result.Plugins[0].Origin != "file" || result.Plugins[0].Enabled != "enabled" || result.Plugins[1].Enabled != "disabled" {
		t.Fatalf("config fallback: %+v", result.Plugins)
	}
	if !strings.Contains(strings.Join(result.Warnings, "|"), "executable not found") {
		t.Errorf("missing reason: %v", result.Warnings)
	}
}

func TestCodexPluginsWithoutDeclarations(t *testing.T) {
	cli := &fakeCLI{}
	result := newTestDiscoverer(cli).Plugins(context.Background(), Request{Harness: "CODEX", Home: t.TempDir(), CodexHome: t.TempDir()})
	if len(result.Plugins) != 0 || cli.callCount() != 0 || len(result.Warnings) == 0 {
		t.Fatalf("nothing declared means nothing to ask the CLI: %+v", result)
	}
}

func TestCodexMarketplacesRejectFlagLikeNamesAndBoundCount(t *testing.T) {
	plugins := []doctorapi.Plugin{{Name: "x@--help"}, {Name: "y@-m"}, {Name: "plain-no-marketplace"}, {Name: "ok@good.market_1"}}
	if got := codexMarketplaces(plugins); len(got) != 1 || got[0] != "good.market_1" {
		t.Errorf("marketplaces: %v", got)
	}
	var many []doctorapi.Plugin
	for _, name := range "abcdefghijkl" {
		many = append(many, doctorapi.Plugin{Name: "p@m" + string(name)})
	}
	if got := codexMarketplaces(many); len(got) != maxCodexMarketplaces {
		t.Errorf("marketplace count %d, want %d", len(got), maxCodexMarketplaces)
	}
}
