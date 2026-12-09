package agent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// fakeClaudeHome builds a Claude configuration directory with personal and
// synced skills, so a test can prove the runtime leaves them alone. HOME
// points at it for the test.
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

// Neither profile changes a native capability: without an explicit owner
// override, LEAN launches Claude and Codex with exactly the NATIVE arguments
// (the MCP configuration file is the only LEAN difference, see below).
func TestLeanPreservesNativeCapabilitiesOnBothHarnesses(t *testing.T) {
	fakeClaudeHome(t)
	for _, access := range []Access{AccessImplement, AccessReview, AccessNative} {
		native := goldenSpec(Claude)
		native.Access = access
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
		for key := range settingsOf(t, leanArgs) {
			if key != "sandbox" {
				t.Fatalf("%s: LEAN set %s without an owner override", access, key)
			}
		}
		for _, forbidden := range []string{"--strict-mcp-config", "--setting-sources", "--bare", "--tools", "--disable-slash-commands"} {
			if slices.Contains(leanArgs, forbidden) {
				t.Fatalf("LEAN must not use %s: it would drop native capabilities or user rules", forbidden)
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
	if !slices.Equal(nativeArgs, leanArgs) || !slices.Equal(codexServerArgs(native), codexServerArgs(lean)) {
		t.Fatalf("LEAN must launch Codex exactly as NATIVE on exec and app-server:\nnative %q\n  lean %q", nativeArgs, leanArgs)
	}
	for _, arg := range leanArgs {
		if strings.HasPrefix(arg, "features.") || strings.Contains(arg, "network_access") {
			t.Fatalf("LEAN must not override native Codex configuration: %s", arg)
		}
	}
}

// LEAN's one launch difference: the app's own MCP server is loaded up front on
// Claude, so the collaboration tools need no ToolSearch round-trip.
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

// An owner's explicit exclusion is the only way a native capability is turned
// off, it applies only to the role it was configured for, and a harness that
// cannot enforce it refuses it instead of launching without it.
func TestExplicitSkillExclusionsAreEnforcedOrRefused(t *testing.T) {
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

	if _, err := ResolveLaunch(Codex, true, LaunchPreferences{ExcludedSkills: []string{"comfy"}}); !errors.Is(err, ErrLaunchOverrideUnsupported) {
		t.Fatalf("Codex has no verified skill exclusion and must refuse it: %v", err)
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

// The fingerprint covers the whole effective configuration: profile and
// overrides. Without overrides it is the profile name sessions already record.
func TestLaunchFingerprintCoversTheEffectiveConfiguration(t *testing.T) {
	if (LaunchConfig{}).Fingerprint() != LaunchNative || mustLaunch(t, Claude, false).Fingerprint() != LaunchNative ||
		mustLaunch(t, Claude, true).Fingerprint() != LaunchLean {
		t.Fatal("profile-only fingerprints must stay the profile name")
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
	spec, other := goldenSpec(Claude), goldenSpec(Claude)
	other.Launch = a
	if sessionFingerprint(spec) == sessionFingerprint(other) {
		t.Fatal("a turn with other overrides must never reuse a process")
	}
}

func TestPersistentClaudeRestartsWhenTheLaunchConfigChanges(t *testing.T) {
	h := newSessionHarness(t, false)
	spec := h.spec("a")
	previous, err := h.pool.Run(context.Background(), spec, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i, launch := range []LaunchConfig{mustLaunch(t, Claude, true), mustLaunch(t, Claude, true, "comfy")} {
		next := spec
		next.Prompt, next.Launch = "b"+strconv.Itoa(i), launch
		next.NativeSessionID, next.NewSessionID = "native-1", ""
		result, err := h.pool.Run(context.Background(), next, nil)
		if err != nil || pidOf(t, result) == pidOf(t, previous) || result.ProcessReused {
			t.Fatalf("launch %s needs a new process: %+v %v", launch.Fingerprint(), result, err)
		}
		previous, spec = result, next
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
