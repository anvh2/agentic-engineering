package agent

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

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
	write(filepath.Join(skills, "ui-ux-pro-max", "SKILL.md"), "---\nname: ui-ux-pro-max\n---\n")
	write(filepath.Join(skills, "synced", "account-a", "manifest.json"), `{"skills":[{"name":"pdf"}]}`)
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

func mustLaunch(t *testing.T, kind Kind, lean bool, excluded ...string) LaunchConfig {
	t.Helper()
	config, err := ResolveLaunch(kind, lean, LaunchPreferences{ExcludedSkills: excluded})
	if err != nil {
		t.Fatal(err)
	}
	return config
}

func TestLeanPreservesNativeCapabilitiesOnBothHarnesses(t *testing.T) {
	fakeClaudeHome(t)
	for _, access := range []Access{AccessImplement, AccessReview, AccessNative} {
		native := goldenSpec(Claude)
		native.Access = access
		native.Launch = mustLaunch(t, Claude, false)
		lean := native
		lean.Launch = mustLaunch(t, Claude, true)
		nativeArgs, err := ClaudeArgs(native, "/tmp/mcp.json")
		if err != nil {
			t.Fatal(err)
		}
		leanArgs, err := ClaudeArgs(lean, "/tmp/mcp.json")
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(nativeArgs, leanArgs) {
			t.Fatalf("%s: LEAN must launch Claude exactly as NATIVE:\nnative %q\n  lean %q", access, nativeArgs, leanArgs)
		}
		strict := map[string]bool{"sandbox": access != AccessNative, "autoMemoryEnabled": true, "disableClaudeAiConnectors": true,
			"skillListingMaxDescChars": true, "skillListingBudgetFraction": true}
		settings := settingsOf(t, leanArgs)
		for key, want := range strict {
			if _, ok := settings[key]; ok != want {
				t.Fatalf("%s: setting %s present=%v, want %v: %s", access, key, ok, want, settings)
			}
		}
		expected := 0
		for _, want := range strict {
			if want {
				expected++
			}
		}
		if len(settings) != expected {
			t.Fatalf("%s: settings beyond the strict isolation set: %s", access, settings)
		}
		if i := slices.Index(leanArgs, "--disallowedTools"); i < 0 || leanArgs[i+1] != "Agent,ListAgents,ReportFindings,ScheduleWakeup" {
			t.Fatalf("%s: the strict set must deny exactly its tools: %q", access, leanArgs)
		}
		// The isolation narrows context and tools. It must never drop the
		// Owner's or the project's rules, MCP servers or instructions.
		for _, forbidden := range []string{"--strict-mcp-config", "--setting-sources", "--bare", "--tools", "--disable-slash-commands", "--dangerously-skip-permissions"} {
			if slices.Contains(leanArgs, forbidden) {
				t.Fatalf("a Claude launch must not use %s: it would drop native rules, MCP servers or permissions", forbidden)
			}
		}
	}

	native := goldenSpec(Codex)
	native.NewSessionID = ""
	lean := native
	lean.Launch = mustLaunch(t, Codex, true)
	nativeArgs, err := CodexArgs(native)
	if err != nil {
		t.Fatal(err)
	}
	leanArgs, err := CodexArgs(lean)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(nativeArgs, leanArgs) {
		t.Fatalf("LEAN must launch Codex exactly as NATIVE:\nnative %q\n  lean %q", nativeArgs, leanArgs)
	}
	for _, arg := range leanArgs {
		if strings.HasPrefix(arg, "features.") || strings.Contains(arg, "network_access") {
			t.Fatalf("LEAN must not override native Codex configuration: %s", arg)
		}
	}
}

func TestLeanClaudeLoadsCollaborationSchemasUpFront(t *testing.T) {
	if !mustLaunch(t, Claude, true).Native().AlwaysLoadCollaborationTools {
		t.Fatal("LEAN Claude must load the collaboration tools up front")
	}
	if mustLaunch(t, Claude, false).Native().AlwaysLoadCollaborationTools || mustLaunch(t, Codex, true).Native().AlwaysLoadCollaborationTools {
		t.Fatal("only LEAN Claude sets alwaysLoad")
	}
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

func TestExplicitSkillExclusionsAreEnforcedOrReportedNotApplied(t *testing.T) {
	input := []string{"ui-ux-pro-max", "comfy", "ui-ux-pro-max"}
	backend := mustLaunch(t, Claude, false, input...)
	if !slices.Equal(backend.ExcludedSkills, []string{"comfy", "ui-ux-pro-max"}) || !slices.Equal(input, []string{"ui-ux-pro-max", "comfy", "ui-ux-pro-max"}) {
		t.Fatalf("exclusions must be sorted and deduplicated without touching the input: %v %v", backend.ExcludedSkills, input)
	}
	spec := goldenSpec(Claude)
	spec.Launch = backend
	args, err := ClaudeArgs(spec, "/tmp/mcp.json")
	if err != nil {
		t.Fatal(err)
	}
	settings := settingsOf(t, args)
	if string(settings["skillOverrides"]) != `{"comfy":"off","ui-ux-pro-max":"off"}` {
		t.Fatalf("explicit exclusions must reach Claude: %s", settings["skillOverrides"])
	}
	if string(settings["sandbox"]) != `{"enabled":true,"autoAllowBashIfSandboxed":true,"allowUnsandboxedCommands":false,"filesystem":{"allowWrite":["/tmp/ae-native-cache/ses_1"]}}` {
		t.Fatalf("an override must keep the sandbox: %s", settings["sandbox"])
	}
	frontend := goldenSpec(Claude)
	frontend.Launch = mustLaunch(t, Claude, false)
	if args, _ := ClaudeArgs(frontend, "/tmp/mcp.json"); settingsOf(t, args)["skillOverrides"] != nil {
		t.Fatal("a role without exclusions keeps every native skill")
	}

	// An exclusion Codex cannot enforce is reported as not applied. It does
	// not refuse the turn and it never reaches the Codex arguments.
	unenforced, err := ResolveLaunch(Codex, true, LaunchPreferences{ExcludedSkills: []string{"pdf", "comfy", "pdf"}})
	if err != nil {
		t.Fatalf("an optional exclusion Codex cannot enforce must not refuse the launch: %v", err)
	}
	if len(unenforced.ExcludedSkills) != 0 || !slices.Equal(unenforced.UnenforcedSkills, []string{"comfy", "pdf"}) {
		t.Fatalf("Codex exclusions must be recorded as unenforced: %+v", unenforced)
	}
	if unenforced.Fingerprint() != LaunchLean {
		t.Fatalf("an unenforced exclusion changes nothing in the session, so the fingerprint stays %s: %s", LaunchLean, unenforced.Fingerprint())
	}
	if _, err := CodexArgs(codexSpecWith(unenforced)); err != nil {
		t.Fatalf("Codex must launch with an unenforced exclusion recorded: %v", err)
	}
	codex := goldenSpec(Codex)
	codex.Launch = LaunchConfig{Kind: Codex, Profile: LaunchNative, ExcludedSkills: []string{"comfy"}}
	if _, err := CodexArgs(codex); !errors.Is(err, ErrLaunchOverrideUnsupported) {
		t.Fatalf("Codex must never launch without an exclusion it was given: %v", err)
	}
	for _, bad := range [][]string{{""}, {"../skill"}, {"a b"}, {"*"}, {`x"y`}, make([]string, maxExcludedSkills+1)} {
		if _, err := ResolveLaunch(Claude, false, LaunchPreferences{ExcludedSkills: bad}); !errors.Is(err, ErrInvalidLaunchOverride) {
			t.Fatalf("malformed exclusions %q must be refused: %v", bad[:min(len(bad), 2)], err)
		}
	}
	if _, err := ResolveLaunch(Codex, true, LaunchPreferences{}); err != nil {
		t.Fatalf("native defaults are valid on every harness: %v", err)
	}
}

func TestLaunchFingerprintCoversTheEffectiveConfiguration(t *testing.T) {
	if (LaunchConfig{}).Fingerprint() != LaunchNative || mustLaunch(t, Codex, false).Fingerprint() != LaunchNative ||
		mustLaunch(t, Codex, true).Fingerprint() != LaunchLean {
		t.Fatal("profile-only fingerprints must stay the profile name")
	}
	if mustLaunch(t, Claude, false).Fingerprint() != "NATIVE+isolation:STRICT/1" ||
		mustLaunch(t, Claude, true).Fingerprint() != "LEAN/2+isolation:STRICT/1" {
		t.Fatal("a Claude fingerprint must name its isolation set, so a session started under another set is not resumed")
	}
	a, b := mustLaunch(t, Claude, false, "comfy", "pdf"), mustLaunch(t, Claude, false, "pdf", "comfy")
	if a.Fingerprint() != b.Fingerprint() {
		t.Fatal("the fingerprint must not depend on preference order")
	}
	seen := map[string]LaunchConfig{}
	for _, config := range []LaunchConfig{
		mustLaunch(t, Claude, false), mustLaunch(t, Claude, true), a,
		mustLaunch(t, Claude, true, "comfy", "pdf"), mustLaunch(t, Claude, false, "comfy"),
	} {
		if other, ok := seen[config.Fingerprint()]; ok {
			t.Fatalf("%+v and %+v share fingerprint %s", config, other, config.Fingerprint())
		}
		seen[config.Fingerprint()] = config
	}
}

func codexSpecWith(launch LaunchConfig) TurnSpec {
	spec := goldenSpec(Codex)
	spec.Launch = launch
	return spec
}
