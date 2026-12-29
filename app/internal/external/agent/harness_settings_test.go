package agent

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

func claudeNative(t *testing.T, choice IsolationChoice) (LaunchConfig, NativeLaunch) {
	t.Helper()
	config, err := ResolveLaunch(Claude, false, LaunchPreferences{Isolation: choice})
	if err != nil {
		t.Fatal(err)
	}
	return config, config.Native()
}

func TestDefaultChoiceKeepsTheStrictSetByteForByte(t *testing.T) {
	for _, choice := range []IsolationChoice{{}, {Mode: IsolationOptimized}, {Mode: IsolationCustom, Levers: slices.Clone(allLevers)}} {
		config, native := claudeNative(t, choice)
		if config.Isolation != IsolationStrict || config.Fingerprint() != "NATIVE+isolation:STRICT/1" {
			t.Fatalf("%+v must keep the STRICT/1 name so live sessions still match: %s", choice, config.Fingerprint())
		}
		if !slices.Equal(native.DisallowedTools, []string{"Agent", "ListAgents", "ReportFindings", "ScheduleWakeup"}) {
			t.Fatalf("denied tools = %v", native.DisallowedTools)
		}
		encoded, err := json.Marshal(native.ClaudeSettings())
		if err != nil {
			t.Fatal(err)
		}
		const want = `{"autoMemoryEnabled":false,"disableClaudeAiConnectors":true,"skillListingMaxDescChars":120,"skillListingBudgetFraction":0.0001}`
		if string(encoded) != want {
			t.Fatalf("flag settings changed:\n got %s\nwant %s", encoded, want)
		}
	}
}

func TestNativeDefaultsApplyNoLever(t *testing.T) {
	config, native := claudeNative(t, IsolationChoice{Mode: IsolationNativeDefaults})
	if config.Isolation != "" || config.Fingerprint() != LaunchNative {
		t.Fatalf("native defaults must fingerprint as plain NATIVE: %q", config.Fingerprint())
	}
	if native.Context != nil || len(native.DisallowedTools) != 0 || !native.ClaudeSettings().Empty() {
		t.Fatalf("native defaults must add no setting or denied tool: %+v", native)
	}
	spec := goldenSpec(Claude)
	spec.Launch = config
	args, err := ClaudeArgs(spec, "/tmp/mcp.json")
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(args, "--disallowedTools") {
		t.Fatalf("native defaults must not deny a tool: %v", args)
	}
	settings := settingsOf(t, args)
	for _, key := range []string{"autoMemoryEnabled", "disableClaudeAiConnectors", "skillListingMaxDescChars"} {
		if _, found := settings[key]; found {
			t.Fatalf("native defaults must leave %s to the harness", key)
		}
	}
	if settings["sandbox"] == nil {
		t.Fatal("native defaults must keep the sandbox of an implementing turn")
	}
}

func TestCustomChoiceAppliesOnlyTheSelectedLevers(t *testing.T) {
	config, native := claudeNative(t, IsolationChoice{Mode: IsolationCustom, Levers: []Lever{LeverSubagents, LeverConnectors, LeverSubagents}})
	if config.Fingerprint() != "NATIVE+isolation:CUSTOM/1:claude-ai-connectors,native-subagents" {
		t.Fatalf("fingerprint = %s", config.Fingerprint())
	}
	if !slices.Equal(native.DisallowedTools, []string{"Agent"}) {
		t.Fatalf("only subagents are denied: %v", native.DisallowedTools)
	}
	if native.Context == nil || !native.Context.DisableClaudeAiConnectors || native.Context.AutoMemoryEnabled != nil || native.Context.SkillListingMaxDescChars != 0 {
		t.Fatalf("only connectors are set: %+v", native.Context)
	}
	encoded, _ := json.Marshal(native.ClaudeSettings())
	if string(encoded) != `{"disableClaudeAiConnectors":true}` {
		t.Fatalf("settings = %s", encoded)
	}
	other, _ := claudeNative(t, IsolationChoice{Mode: IsolationCustom, Levers: []Lever{LeverConnectors}})
	if other.Fingerprint() == config.Fingerprint() {
		t.Fatal("different lever sets must not share a session")
	}
	empty, native := claudeNative(t, IsolationChoice{Mode: IsolationCustom})
	if empty.Fingerprint() != LaunchNative || native.Context != nil {
		t.Fatalf("a custom choice with no lever is native defaults: %s", empty.Fingerprint())
	}
}

func TestInvalidChoicesAreRefusedAndCodexIgnoresThem(t *testing.T) {
	for _, choice := range []IsolationChoice{{Mode: "STRICT"}, {Mode: IsolationCustom, Levers: []Lever{"telemetry"}}} {
		if _, err := ResolveLaunch(Claude, false, LaunchPreferences{Isolation: choice}); !errors.Is(err, ErrInvalidLaunchOverride) {
			t.Fatalf("%+v must be refused: %v", choice, err)
		}
	}
	config, err := ResolveLaunch(Codex, false, LaunchPreferences{Isolation: IsolationChoice{Mode: IsolationNativeDefaults}})
	if err != nil || config.Isolation != "" || config.Fingerprint() != LaunchNative {
		t.Fatalf("Codex has no levers: %+v %v", config, err)
	}
}

func TestStoredConfigurationFromBeforeLeversStillMeansTheFullSet(t *testing.T) {
	var stored LaunchConfig
	if err := json.Unmarshal([]byte(`{"kind":"CLAUDE","profile":"NATIVE","isolation":"STRICT/1"}`), &stored); err != nil {
		t.Fatal(err)
	}
	native := stored.Native()
	if native.Context == nil || !native.Context.DisableClaudeAiConnectors || len(native.DisallowedTools) != 4 {
		t.Fatalf("a record written before levers existed must keep its STRICT/1 meaning: %+v", native)
	}
}

func TestCatalogCoversEveryLeverWithAReasonImpactAndLimit(t *testing.T) {
	catalog := LeverCatalog()
	if len(catalog) != len(allLevers) {
		t.Fatalf("catalog has %d levers, want %d", len(catalog), len(allLevers))
	}
	for i, info := range catalog {
		if info.ID != allLevers[i] {
			t.Fatalf("catalog order: %s != %s", info.ID, allLevers[i])
		}
		for name, value := range map[string]string{"label": info.Label, "native": info.Native, "antra": info.Antra, "mechanism": info.Mechanism, "reason": info.Reason, "impact": info.Impact, "limitation": info.Limitation} {
			if strings.TrimSpace(value) == "" {
				t.Fatalf("lever %s has no %s", info.ID, name)
			}
		}
	}
}

func TestDescribeHarnessSaysWhatIsApplied(t *testing.T) {
	view, err := DescribeHarness(Claude, LaunchSettings{Isolation: IsolationChoice{Mode: IsolationCustom, Levers: []Lever{LeverAutoMemory}}})
	if err != nil {
		t.Fatal(err)
	}
	applied := 0
	for _, lever := range view.Levers {
		if lever.Applied {
			applied++
			if lever.ID != LeverAutoMemory {
				t.Fatalf("%s must not be applied", lever.ID)
			}
		}
	}
	if applied != 1 || !view.Selectable || view.Mode != IsolationCustom || len(view.Fixed) == 0 {
		t.Fatalf("view = %+v", view)
	}
	codex, err := DescribeHarness(Codex, LaunchSettings{Isolation: IsolationChoice{Mode: IsolationCustom, Levers: []Lever{LeverAutoMemory}}, RequireExclusions: true})
	if err != nil {
		t.Fatal(err)
	}
	if !codex.RequireExclusions || codex.Selectable || len(codex.Levers) != 0 || codex.Note == "" || len(codex.Fixed) == 0 || codex.Fingerprint != LaunchNative {
		t.Fatalf("Codex has no levers, only fixed changes: %+v", codex)
	}
	if _, err := DescribeHarness("GEMINI", LaunchSettings{}); err == nil {
		t.Fatal("an unknown harness must be refused")
	}
}

func TestFixedChangesNeverClaimToRelaxPermissions(t *testing.T) {
	for _, kind := range []Kind{Claude, Codex} {
		for _, change := range FixedChanges(kind) {
			text := strings.ToLower(change.Label + " " + change.Detail)
			for _, bypass := range []string{"dangerously", "bypasspermissions", "skip-permissions", "no sandbox"} {
				if strings.Contains(text, bypass) {
					t.Fatalf("%s change %q mentions %s", kind, change.Label, bypass)
				}
			}
		}
	}
}

func TestRequiredExclusionsRefuseWhatTheHarnessCannotEnforce(t *testing.T) {
	prefs := LaunchPreferences{ExcludedSkills: []string{"comfy"}, RequireExclusions: true}
	if _, err := ResolveLaunch(Codex, false, prefs); !errors.Is(err, ErrLaunchOverrideUnsupported) {
		t.Fatalf("a required exclusion Codex cannot enforce must refuse the launch: %v", err)
	}
	config, err := ResolveLaunch(Claude, false, prefs)
	if err != nil || !slices.Equal(config.ExcludedSkills, []string{"comfy"}) || len(config.UnenforcedSkills) != 0 {
		t.Fatalf("Claude enforces it, so requiring it changes nothing: %+v %v", config, err)
	}
	if _, err := ResolveLaunch(Codex, false, LaunchPreferences{RequireExclusions: true}); err != nil {
		t.Fatalf("requiring exclusions is harmless when none are saved: %v", err)
	}
}
