package issues

import (
	"context"
	"fmt"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	model "github.com/anvh2/agentic-engineering/app/internal/models/team"
	"github.com/anvh2/agentic-engineering/app/internal/service/team"
)

// profileLean is the profile that reduces Agentic Engineering's own overhead;
// it changes no native capability (see agent.LaunchLean).
const profileLean = model.NativeProfileLean

// nativeProfile resolves the profile a turn will really run with. The Director's
// choice applies where the harness can honour it, which is Claude and Codex
// (see agent.LaunchLean); any other harness is reported as NATIVE instead of
// pretending to be lean. An unreadable setting is NATIVE, the unchanged default.
func (s *Service) nativeProfile(ctx context.Context, harness string) (applied string) {
	if s.settings == nil {
		return model.NativeProfileNative
	}
	settings, err := s.settings(ctx)
	if err != nil || settings.Profile() != model.NativeProfileLean ||
		(!strings.EqualFold(harness, team.HarnessClaude) && !strings.EqualFold(harness, team.HarnessCodex)) {
		return model.NativeProfileNative
	}
	return model.NativeProfileLean
}

// launchConfig resolves the effective launch configuration of the
// participant's next turn: native defaults, the owner's explicit preferences
// for its role and harness, and the runtime optimization profile. A preference
// that cannot be read or enforced fails the turn: a role's explicit exclusion
// is never silently dropped.
func (s *Service) launchConfig(ctx context.Context, p *participant, kind agent.Kind, profile string) (agent.LaunchConfig, error) {
	var preferences agent.LaunchPreferences
	if s.preferences != nil {
		excluded, err := s.preferences(ctx, p.profile.Role, string(kind))
		if err != nil {
			return agent.LaunchConfig{}, fmt.Errorf("read role launch preferences: %w", err)
		}
		preferences.ExcludedSkills = excluded
	}
	return agent.ResolveLaunch(kind, profile == profileLean, preferences)
}

// Reasons a turn ran per-turn although the Director asked for persistent
// sessions. They are recorded on the run, never silently absorbed.
const (
	persistentDeclinedBudgetCap = "budget_cap"
	persistentDeclinedHarness   = "harness_unsupported"
	persistentDeclinedSettings  = "settings_unavailable"
)

// persistentTurn reports whether a turn should ask for a process that outlives
// it. It is the Director's opt-in, honoured only where the harness can and where
// its guarantees hold: a HARD budget caps each invocation natively and bounds
// spend from per-turn usage, neither of which a process that outlives its turn
// can promise, so a turn under a hard budget cap always runs per-turn. When the
// opt-in is not honoured the second result names why; it is empty when the
// Director did not opt in. An unreadable setting is OFF, and is reported as such
// because the Director's choice cannot be known.
func (s *Service) persistentTurn(ctx context.Context, harness string, budgetCap float64) (bool, string) {
	if s.settings == nil {
		return false, ""
	}
	settings, err := s.settings(ctx)
	switch {
	case err != nil:
		return false, persistentDeclinedSettings
	case settings.Persistent() != model.PersistentSessionsOn:
		return false, ""
	case !strings.EqualFold(harness, team.HarnessClaude) && !strings.EqualFold(harness, team.HarnessCodex):
		return false, persistentDeclinedHarness
	case budgetCap > 0:
		return false, persistentDeclinedBudgetCap
	}
	return true, ""
}
