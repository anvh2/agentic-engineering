package doctor

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeInventoryFixture(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestClaudeMCPInventoryRedactsConfiguration(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	writeInventoryFixture(t, filepath.Join(home, ".claude.json"), `{"mcpServers":{"global":{"env":{"TOKEN":"secret-value"},"url":"https://private.example"}}}`)
	writeInventoryFixture(t, filepath.Join(project, ".mcp.json"), `{"mcpServers":{"local":{"command":"private-command","args":["secret-argument"]}}}`)
	result := DiscoverClaudeMCP(home, project)
	if len(result.Servers) != 2 || result.Servers[0].Scope != "Global" || result.Servers[1].Scope != "Local" {
		t.Fatalf("unexpected inventory: %+v", result)
	}
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"secret-value", "private.example", "private-command", "secret-argument"} {
		if strings.Contains(string(data), secret) {
			t.Fatal("configuration value leaked")
		}
	}
}

func TestClaudePluginInventoryDeduplicatesScopes(t *testing.T) {
	home := t.TempDir()
	writeInventoryFixture(t, filepath.Join(home, ".claude", "plugins", "installed_plugins.json"), `{"version":2,"plugins":{"sample@market":[{"scope":"user","installPath":"/private/path"},{"scope":"user"},{"scope":"project"}]}}`)
	result := DiscoverClaudePlugins(home)
	if len(result.Plugins) != 2 || result.Plugins[0].Scope != "project" || result.Plugins[1].Scope != "user" {
		t.Fatalf("unexpected inventory: %+v", result)
	}
}

func TestClaudePluginUnsupportedRegistry(t *testing.T) {
	home := t.TempDir()
	writeInventoryFixture(t, filepath.Join(home, ".claude", "plugins", "installed_plugins.json"), `{"version":99,"plugins":{}}`)
	result := DiscoverClaudePlugins(home)
	if len(result.Plugins) != 0 || len(result.Warnings) == 0 {
		t.Fatalf("unsupported registry must report a warning: %+v", result)
	}
}

func TestClaudeMCPWorkspaceIsolation(t *testing.T) {
	home, project, other := t.TempDir(), t.TempDir(), t.TempDir()
	data, err := json.Marshal(map[string]any{"projects": map[string]any{
		project: map[string]any{"mcpServers": map[string]any{"selected": map[string]string{"command": "private"}}},
		other:   map[string]any{"mcpServers": map[string]any{"unrelated": map[string]string{"command": "private"}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	writeInventoryFixture(t, filepath.Join(home, ".claude.json"), string(data))
	result := DiscoverClaudeMCP(home, project)
	if len(result.Servers) != 1 || result.Servers[0].Name != "selected" || result.Servers[0].Scope != "Local" {
		t.Fatalf("unexpected workspace inventory: %+v", result)
	}
}

// Codex declarations are inventoried by name from both table forms, globally
// and for the selected workspace, and no configuration value is returned.
func TestCodexMCPInventoryRedactsConfiguration(t *testing.T) {
	codexHome, project := t.TempDir(), t.TempDir()
	writeInventoryFixture(t, filepath.Join(codexHome, "config.toml"), `model = "gpt-5"
# [mcp_servers.commented]
[mcp_servers.github]
command = "private-command"
args = ["secret-argument"]
[mcp_servers.github.env]
TOKEN = "secret-value"

[mcp_servers."docs server"]
url = "https://private.example"
http_headers = { Authorization = "Bearer secret-token" }

[mcp_servers]
inline = { command = "private-inline" }

[profiles.work]
mcp_servers = "not-a-server"
`)
	writeInventoryFixture(t, filepath.Join(project, ".codex", "config.toml"), "[mcp_servers.local]\ncommand = \"private-local\"\n")
	result := DiscoverCodexMCP(codexHome, project)
	var names []string
	for _, server := range result.Servers {
		names = append(names, server.Name+"/"+server.Scope)
	}
	if strings.Join(names, ",") != "docs server/Global,github/Global,inline/Global,local/Local" {
		t.Fatalf("inventory %v", names)
	}
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"secret-value", "secret-token", "private.example", "private-command", "secret-argument", "private-inline", "private-local", "gpt-5"} {
		if strings.Contains(string(data), secret) {
			t.Fatalf("configuration value %q leaked", secret)
		}
	}
	if empty := DiscoverCodexMCP(t.TempDir(), ""); len(empty.Servers) != 0 {
		t.Fatalf("missing configuration: %+v", empty)
	}
}
