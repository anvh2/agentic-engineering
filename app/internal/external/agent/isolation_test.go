package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// fakeClaudeHome builds a Claude configuration directory with two personal
// skills, an entry that is not a skill, a trash folder and two synced accounts,
// one of which repeats a skill. HOME points at it for the test.
func fakeClaudeHome(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	skills := filepath.Join(home, ".claude", "skills")
	write := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(skills, "render-video", "SKILL.md"), "---\nname: render-video\n---\n")
	write(filepath.Join(skills, "notes", "SKILL.md"), "---\nname: notes\n---\n")
	write(filepath.Join(skills, "not-a-skill", "README.md"), "no SKILL.md")
	write(filepath.Join(skills, ".trash", "old", "SKILL.md"), "---\nname: old\n---\n")
	write(filepath.Join(skills, "synced", "account-a", "manifest.json"), `{"skills":[{"name":"pdf"},{"name":"bad name"},{"name":"xlsx"}]}`)
	write(filepath.Join(skills, "synced", "account-b", "manifest.json"), `{"skills":[{"name":"pdf"}]}`)
}

func settingsOf(t *testing.T, args []string) map[string]json.RawMessage {
	t.Helper()
	i := slices.Index(args, "--settings")
	if i < 0 {
		return nil
	}
	var settings map[string]json.RawMessage
	if err := json.Unmarshal([]byte(args[i+1]), &settings); err != nil {
		t.Fatal(err)
	}
	return settings
}

func TestLeanClaudeLeavesOutPersonalConfiguration(t *testing.T) {
	fakeClaudeHome(t)
	native := goldenSpec(Claude)
	lean := native
	lean.Lean = true
	nativeArgs, err := ClaudeArgs(native, "/tmp/mcp.json")
	if err != nil {
		t.Fatal(err)
	}
	leanArgs, err := ClaudeArgs(lean, "/tmp/mcp.json")
	if err != nil {
		t.Fatal(err)
	}
	settings := settingsOf(t, leanArgs)
	if string(settings["autoMemoryEnabled"]) != "false" || string(settings["disableClaudeAiConnectors"]) != "true" {
		t.Fatalf("LEAN must turn off auto-memory and claude.ai connectors: %s", leanArgs[slices.Index(leanArgs, "--settings")+1])
	}
	var overrides map[string]string
	if err := json.Unmarshal(settings["skillOverrides"], &overrides); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"notes": "name-only", "render-video": "name-only",
		"anthropic-skills:pdf": "name-only", "anthropic-skills:xlsx": "name-only"}
	if len(overrides) != len(want) {
		t.Fatalf("discovered overrides %v, want %v", overrides, want)
	}
	for name, value := range want {
		if overrides[name] != value {
			t.Fatalf("discovered overrides %v, want %v", overrides, want)
		}
	}
	// The sandbox, permission mode, tool grant and everything else are unchanged.
	if string(settings["sandbox"]) != `{"enabled":true,"autoAllowBashIfSandboxed":true,"allowUnsandboxedCommands":false,"filesystem":{"allowWrite":["/tmp/ae-native-cache/ses_1"]}}` {
		t.Fatalf("LEAN must keep the sandbox: %s", settings["sandbox"])
	}
	strip := func(args []string) []string {
		i := slices.Index(args, "--settings")
		return slices.Delete(slices.Clone(args), i, i+2)
	}
	if !slices.Equal(strip(nativeArgs), strip(leanArgs)) {
		t.Fatalf("LEAN may change only the settings:\nnative %q\n  lean %q", nativeArgs, leanArgs)
	}
	for _, forbidden := range []string{"--strict-mcp-config", "--setting-sources", "--bare", "--tools", "--disable-slash-commands"} {
		if slices.Contains(leanArgs, forbidden) {
			t.Fatalf("LEAN must not use %s: it would drop native capabilities or user rules", forbidden)
		}
	}
}

func TestLeanClaudeWithoutSandboxOrPersonalSkills(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	spec := goldenSpec(Claude)
	spec.Access, spec.Lean = AccessNative, true
	args, err := ClaudeArgs(spec, "/tmp/mcp.json")
	if err != nil {
		t.Fatal(err)
	}
	if got := args[slices.Index(args, "--settings")+1]; got != `{"autoMemoryEnabled":false,"disableClaudeAiConnectors":true}` {
		t.Fatalf("a native-access LEAN turn carries only the LEAN settings: %s", got)
	}
	if slices.Contains(args, "--permission-mode") {
		t.Fatal("LEAN must not change the permission mode")
	}
}

func TestLeanClaudeLoadsCollaborationSchemasUpFront(t *testing.T) {
	dir := t.TempDir()
	path, err := writeClaudeMCPConfig(dir, "http://127.0.0.1:4100/mcp", true)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"mcpServers":{"agentic_engineering":{"alwaysLoad":true,"headers":{"Authorization":"Bearer ${AE_TOKEN}"},"type":"http","url":"http://127.0.0.1:4100/mcp"}}}`
	if string(data) != want {
		t.Fatalf("LEAN MCP configuration:\n got %s\nwant %s", data, want)
	}
}

func TestSkillOverridesAreBounded(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for i := range maxSkillOverrides + 10 {
		path := filepath.Join(home, ".claude", "skills", "skill-"+strconv.Itoa(i), "SKILL.md")
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got := len(userSkillOverrides(claudeConfigDirectory())); got != maxSkillOverrides {
		t.Fatalf("overrides must be bounded to %d, got %d", maxSkillOverrides, got)
	}
	if userSkillOverrides("") != nil || userSkillOverrides(filepath.Join(home, "missing")) != nil {
		t.Fatal("a missing configuration directory yields no overrides")
	}
}

func TestLeanCodexDisablesAppsAndPluginsOnBothTransports(t *testing.T) {
	spec := goldenSpec(Codex)
	spec.NewSessionID, spec.Lean = "", true
	args, err := CodexArgs(spec)
	if err != nil {
		t.Fatal(err)
	}
	native := goldenSpec(Codex)
	native.NewSessionID = ""
	nativeArgs, _ := CodexArgs(native)
	lean := codexLeanArgs()
	if !slices.Equal(args, slices.Insert(slices.Clone(nativeArgs), 12, lean...)) {
		t.Fatalf("LEAN Codex must add only its overrides after the MCP grant:\n got %q\nnative %q", args, nativeArgs)
	}
	for _, want := range []string{"features.apps=false", "features.plugins=false", "sandbox_workspace_write.network_access=false"} {
		if !slices.Contains(args, want) || !slices.Contains(codexServerArgs(spec), want) {
			t.Fatalf("LEAN Codex must set %s on exec and app-server", want)
		}
	}
	for _, forbidden := range []string{"--ignore-user-config", "--ignore-rules", "--ephemeral", "--dangerously-bypass-approvals-and-sandbox"} {
		if slices.Contains(args, forbidden) {
			t.Fatalf("LEAN must not use %s", forbidden)
		}
	}
}

func TestLaunchProfileSeparatesPersistentProcesses(t *testing.T) {
	spec := goldenSpec(Claude)
	lean := spec
	lean.Lean = true
	if spec.LaunchProfile() != LaunchNative || lean.LaunchProfile() != LaunchLean {
		t.Fatalf("profiles: %s %s", spec.LaunchProfile(), lean.LaunchProfile())
	}
	if sessionFingerprint(spec) == sessionFingerprint(lean) {
		t.Fatal("a LEAN turn must never reuse a NATIVE process")
	}
}

func TestPersistentClaudeRestartsWhenTheProfileChanges(t *testing.T) {
	h := newSessionHarness(t, false)
	spec := h.spec("a")
	first, err := h.pool.Run(context.Background(), spec, nil)
	if err != nil {
		t.Fatal(err)
	}
	lean := spec
	lean.Prompt, lean.Lean = "b", true
	lean.NativeSessionID, lean.NewSessionID = "native-1", ""
	second, err := h.pool.Run(context.Background(), lean, nil)
	if err != nil || pidOf(t, second) == pidOf(t, first) || second.ProcessReused {
		t.Fatalf("a profile change needs a new process: %+v %v", second, err)
	}
}

// G6: the persistent path reports a rejected telemetry configuration exactly as
// the per-turn path does, on every turn of the process.
func TestPersistentClaudeReportsInvalidTelemetry(t *testing.T) {
	h := newSessionHarness(t, false)
	spec := h.spec("a")
	spec.Telemetry = &ClaudeTelemetry{Endpoint: "http://203.0.113.9:4318", Token: strings.Repeat("ab", 32)}
	for _, prompt := range []string{"a", "b"} {
		spec.Prompt = prompt
		result, err := h.pool.Run(context.Background(), spec, nil)
		if err != nil || result.Transport != TransportPersistent {
			t.Fatalf("turn %s: %+v %v", prompt, result, err)
		}
		if result.TelemetryDegraded != TelemetryInvalidConfiguration {
			t.Fatalf("turn %s must report the skipped telemetry: %q", prompt, result.TelemetryDegraded)
		}
	}
}
