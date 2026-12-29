package models

import (
	"encoding/json"
	"strings"
	"testing"
)

// A row saved by the build before the native harness choices existed has none
// of their keys. It must decode to the unset values the launch code reads as
// Optimized and preferences, and saving it again must not invent keys.
func TestSettingsSavedBeforeTheNativeHarnessChoicesKeepTheirMeaning(t *testing.T) {
	const old = `{"desktop":{"budget_cents":250,"currency":"USD","budget_enforcement":"HARD","native_profile":"LEAN","knowledge_loading":"MANIFEST_FIRST"},"harness_paths":{"CLAUDE":"/opt/claude"}}`
	var metadata SettingsMetadata
	if err := json.Unmarshal([]byte(old), &metadata); err != nil {
		t.Fatal(err)
	}
	desktop := metadata.Desktop
	if desktop.ClaudeIsolation != "" || len(desktop.ClaudeIsolationLevers) != 0 || desktop.RequireSkillExclusions {
		t.Fatalf("an old row must decode to the unset choices: %+v", desktop)
	}
	if desktop.BudgetCents != 250 || desktop.BudgetEnforcement != BudgetEnforcementHard || desktop.NativeProfile != NativeProfileLean {
		t.Fatalf("existing settings changed: %+v", desktop)
	}
	again, err := json.Marshal(metadata)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"claude_isolation", "claude_isolation_levers", "require_skill_exclusions"} {
		if strings.Contains(string(again), key) {
			t.Fatalf("saving an unchanged row must not add %s: %s", key, again)
		}
	}
	// The row from this build reads back unchanged, and an unknown key from a
	// newer build is ignored rather than refused.
	chosen := SettingsMetadata{Desktop: DesktopSettings{ClaudeIsolation: ClaudeIsolationCustom, ClaudeIsolationLevers: []string{"auto-memory"}, RequireSkillExclusions: true}}
	encoded, err := json.Marshal(chosen)
	if err != nil {
		t.Fatal(err)
	}
	var round SettingsMetadata
	if err := json.Unmarshal([]byte(strings.Replace(string(encoded), `{"desktop"`, `{"future_key":1,"desktop"`, 1)), &round); err != nil {
		t.Fatal(err)
	}
	if round.Desktop.ClaudeIsolation != ClaudeIsolationCustom || round.Desktop.ClaudeIsolationLevers[0] != "auto-memory" || !round.Desktop.RequireSkillExclusions {
		t.Fatalf("round trip = %+v", round.Desktop)
	}
}
