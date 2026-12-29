package doctor

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiscoverCodexPluginConfig(t *testing.T) {
	codexHome := t.TempDir()
	writeInventoryFixture(t, filepath.Join(codexHome, "config.toml"), `model = "gpt-5"
[plugins."browser@openai-bundled"]
enabled = true # shown in the app
token = "secret-token"

[plugins.'quoted@market']
enabled = false

[plugins."no-flag@market"]

[plugins."browser@openai-bundled"]
enabled = false

[marketplaces.openai-bundled]
source = "/private/path"

[mcp_servers.node_repl]
enabled = true
`)
	result := DiscoverCodexPluginConfig(codexHome)
	got := map[string]string{}
	for _, plugin := range result.Plugins {
		got[plugin.Name] = plugin.Enabled + "/" + plugin.Origin + "/" + plugin.Scope
	}
	want := map[string]string{
		"browser@openai-bundled": "enabled/file/user",
		"quoted@market":          "disabled/file/user",
		"no-flag@market":         "unverified/file/user",
	}
	if len(got) != len(want) {
		t.Fatalf("plugins: %v", got)
	}
	for name, state := range want {
		if got[name] != state {
			t.Errorf("%s: %q, want %q", name, got[name], state)
		}
	}
	data, _ := json.Marshal(result)
	for _, secret := range []string{"secret-token", "/private/path", "gpt-5"} {
		if strings.Contains(string(data), secret) {
			t.Errorf("configuration value %q leaked", secret)
		}
	}
}

func TestDiscoverCodexPluginConfigMissingOrUnavailable(t *testing.T) {
	if result := DiscoverCodexPluginConfig(t.TempDir()); len(result.Plugins) != 0 || len(result.Warnings) != 0 {
		t.Errorf("a missing config.toml declares nothing: %+v", result)
	}
	if result := DiscoverCodexPluginConfig(""); len(result.Plugins) != 0 || len(result.Warnings) == 0 {
		t.Errorf("an unknown Codex home must warn: %+v", result)
	}
}
