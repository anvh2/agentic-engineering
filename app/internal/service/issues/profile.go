package issues

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	model "github.com/anvh2/agentic-engineering/app/internal/models/team"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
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
// is never silently dropped. An exclusion the harness cannot enforce is a
// PreflightError naming the agent, so the Director sees what to change.
func (s *Service) launchConfig(ctx context.Context, p *participant, kind agent.Kind, profile string) (agent.LaunchConfig, error) {
	var preferences agent.LaunchPreferences
	if s.preferences != nil {
		excluded, err := s.preferences(ctx, p.profile.Role, string(kind))
		if err != nil {
			return agent.LaunchConfig{}, fmt.Errorf("read role launch preferences: %w", err)
		}
		preferences.ExcludedSkills = excluded
	}
	launch, err := agent.ResolveLaunch(kind, profile == profileLean, preferences)
	if errors.Is(err, agent.ErrLaunchOverrideUnsupported) {
		return agent.LaunchConfig{}, unenforceableExclusions(p, len(preferences.ExcludedSkills), err)
	}
	return launch, err
}

// unenforceableExclusions reports saved skill exclusions the participant's
// harness cannot enforce. Only the count is reported, never the skill names.
func unenforceableExclusions(p *participant, count int, cause error) *PreflightError {
	exclusions := fmt.Sprintf("%d skill exclusions", count)
	if count == 1 {
		exclusions = "1 skill exclusion"
	}
	failure := newPreflightError(nil, codeSkillExclusion, "agent.skills",
		"skill exclusions the "+p.profile.Harness+" harness can enforce", "",
		fmt.Sprintf("the %s role has %s saved for %s, which cannot enforce them (%v)", p.profile.Role, exclusions, p.profile.Harness, cause),
		"Remove the role's "+p.profile.Harness+" skill exclusions in Team, or run the role on a harness that enforces them, then retry.")
	failure.Agent = sanitizeDiagnostic(fmt.Sprintf("%s (%s, %s)", p.profile.Name, p.profile.Role, p.profile.Harness))
	return failure
}

// LaunchPreview is the effective launch configuration a role's next Working
// turn resolves for a set of exclusions, rendered for its harness, or the
// reason the harness refuses it. Direct Chat applies the same skill overrides.
type LaunchPreview struct {
	Profile     string             `json:"profile"`
	Fingerprint string             `json:"fingerprint,omitempty"`
	Native      agent.NativeLaunch `json:"native"`
	Refusal     string             `json:"refusal,omitempty"`
}

// PreviewLaunch resolves exclusions exactly as a turn does: the same profile
// rule and the same agent.ResolveLaunch, so a preview cannot drift from what
// execution launches. harness is CLAUDE or CODEX.
func (s *Service) PreviewLaunch(ctx context.Context, harness string, excluded []string) (LaunchPreview, error) {
	kind := agent.Kind(harness)
	if kind != agent.Claude && kind != agent.Codex {
		return LaunchPreview{}, erp.IssueInvalid
	}
	profile := s.nativeProfile(ctx, harness)
	launch, err := agent.ResolveLaunch(kind, profile == profileLean, agent.LaunchPreferences{ExcludedSkills: excluded})
	switch {
	case errors.Is(err, agent.ErrLaunchOverrideUnsupported):
		return LaunchPreview{Profile: agent.LaunchProfileFor(profile == profileLean),
			Refusal: "This harness cannot enforce skill exclusions. Working and Chat turns of this role are refused while any are saved."}, nil
	case err != nil:
		return LaunchPreview{}, erp.IssueInvalid
	}
	return LaunchPreview{Profile: launch.Profile, Fingerprint: launch.Fingerprint(), Native: launch.Native()}, nil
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
