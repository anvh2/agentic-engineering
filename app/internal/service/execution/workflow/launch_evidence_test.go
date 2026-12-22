package workflow

import (
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
)

// telemetryValueCharset is the identifier alphabet the telemetry store admits
// for attribute values (internal/store/duckdb safeAttributes).
const telemetryValueCharset = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._:/,-"

func TestLaunchEvidenceIsTelemetrySafeForEveryLaunchShape(t *testing.T) {
	cases := map[string]struct {
		kind        agent.Kind
		lean        bool
		preferences agent.LaunchPreferences
		unenforced  int
	}{
		"claude optimized":        {kind: agent.Claude},
		"claude lean":             {kind: agent.Claude, lean: true},
		"claude with exclusions":  {kind: agent.Claude, preferences: agent.LaunchPreferences{ExcludedSkills: []string{"alpha", "beta:gamma"}}},
		"codex native":            {kind: agent.Codex},
		"codex unenforced skills": {kind: agent.Codex, preferences: agent.LaunchPreferences{ExcludedSkills: []string{"alpha", "beta"}}, unenforced: 2},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			launch, err := agent.ResolveLaunch(tc.kind, tc.lean, tc.preferences)
			if err != nil {
				t.Fatal(err)
			}
			evidence := launchEvidence(launch)
			for key, value := range evidence {
				if value == "" || len(value) > 128 || strings.Trim(value, telemetryValueCharset) != "" {
					t.Errorf("%s=%q is not a telemetry identifier", key, value)
				}
			}
			if got := evidence["launch_fingerprint"]; strings.ReplaceAll(got, ",", "+") != launch.Fingerprint() {
				t.Errorf("launch_fingerprint %q does not map back to %q", got, launch.Fingerprint())
			}
			if _, ok := evidence["unenforced_skill_exclusions"]; ok != (tc.unenforced > 0) {
				t.Errorf("unenforced_skill_exclusions present=%v, want %v", ok, tc.unenforced > 0)
			}
		})
	}
}

func TestLaunchEvidenceNamesTheIsolationOnlyClaudeCarries(t *testing.T) {
	claude, err := agent.ResolveLaunch(agent.Claude, false, agent.LaunchPreferences{})
	if err != nil {
		t.Fatal(err)
	}
	if got := launchEvidence(claude)["isolation"]; got != agent.IsolationStrict {
		t.Errorf("claude isolation = %q, want %q", got, agent.IsolationStrict)
	}
	codex, err := agent.ResolveLaunch(agent.Codex, false, agent.LaunchPreferences{})
	if err != nil {
		t.Fatal(err)
	}
	if got := launchEvidence(codex)["isolation"]; got != "NATIVE_DEFAULTS" {
		t.Errorf("codex isolation = %q, want NATIVE_DEFAULTS", got)
	}
}
