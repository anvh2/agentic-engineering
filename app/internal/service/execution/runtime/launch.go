package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	configuration "github.com/anvh2/agentic-engineering/app/internal/service/configuration/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/environment"
	teammodel "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
)

// RolePreferences reads explicit owner overrides; it never discovers or stores
// them (see agent.LaunchPreferences). harness is "CLAUDE" or "CODEX".
type RolePreferences func(ctx context.Context, role, harness string) ([]string, error)

// Launcher resolves how a native turn is launched: the runtime optimization
// profile and the owner's preferences for the role. A nil setting or
// preference reader inherits every native default.
type Launcher struct {
	settings    func(context.Context) (configuration.DesktopSettings, error)
	preferences RolePreferences
}

// NewLauncher returns a Launcher over the Director's settings and role
// preferences.
func NewLauncher(settings func(context.Context) (configuration.DesktopSettings, error), preferences RolePreferences) *Launcher {
	return &Launcher{settings: settings, preferences: preferences}
}

// Profile resolves the profile a turn will really run with. The Director's
// choice applies where the harness can honour it, which is Claude and Codex
// (see agent.LaunchLean); any other harness is reported as NATIVE instead of
// pretending to be lean. An unreadable setting is NATIVE, the unchanged default.
func (l *Launcher) Profile(ctx context.Context, harness string) string {
	if l.settings == nil {
		return configuration.NativeProfileNative
	}
	settings, err := l.settings(ctx)
	if err != nil || settings.Profile() != configuration.NativeProfileLean ||
		(!strings.EqualFold(harness, teammodel.HarnessClaude) && !strings.EqualFold(harness, teammodel.HarnessCodex)) {
		return configuration.NativeProfileNative
	}
	return configuration.NativeProfileLean
}

// Config resolves the effective launch configuration of an agent's next turn:
// native defaults, the owner's explicit preferences for its role and harness,
// and the runtime optimization profile. A preference that cannot be read or
// enforced fails the turn: a role's explicit exclusion is never silently
// dropped. An exclusion the harness cannot enforce is a PreflightError naming
// the agent, so the Director sees what to change.
func (l *Launcher) Config(ctx context.Context, p teammodel.Profile, kind agent.Kind, profile string) (agent.LaunchConfig, error) {
	var preferences agent.LaunchPreferences
	if l.preferences != nil {
		excluded, err := l.preferences(ctx, p.Role, string(kind))
		if err != nil {
			return agent.LaunchConfig{}, fmt.Errorf("read role launch preferences: %w", err)
		}
		preferences.ExcludedSkills = excluded
	}
	launch, err := agent.ResolveLaunch(kind, profile == configuration.NativeProfileLean, preferences)
	if errors.Is(err, agent.ErrLaunchOverrideUnsupported) {
		return agent.LaunchConfig{}, unenforceableExclusions(p, len(preferences.ExcludedSkills), err)
	}
	return launch, err
}

// unenforceableExclusions reports saved skill exclusions the agent's harness
// cannot enforce. Only the count is reported, never the skill names.
func unenforceableExclusions(p teammodel.Profile, count int, cause error) *environment.PreflightError {
	exclusions := fmt.Sprintf("%d skill exclusions", count)
	if count == 1 {
		exclusions = "1 skill exclusion"
	}
	failure := environment.NewPreflightError(nil, environment.CodeSkillExclusion, "agent.skills",
		"skill exclusions the "+p.Harness+" harness can enforce", "",
		fmt.Sprintf("the %s role has %s saved for %s, which cannot enforce them (%v)", p.Role, exclusions, p.Harness, cause),
		"Remove the role's "+p.Harness+" skill exclusions in Team, or run the role on a harness that enforces them, then retry.")
	failure.Agent = environment.Sanitize(fmt.Sprintf("%s (%s, %s)", p.Name, p.Role, p.Harness))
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

// Preview resolves exclusions exactly as a turn does: the same profile rule and
// the same agent.ResolveLaunch, so a preview cannot drift from what execution
// launches. harness is CLAUDE or CODEX.
func (l *Launcher) Preview(ctx context.Context, harness string, excluded []string) (LaunchPreview, error) {
	kind := agent.Kind(harness)
	if kind != agent.Claude && kind != agent.Codex {
		return LaunchPreview{}, erp.IssueInvalid
	}
	lean := l.Profile(ctx, harness) == configuration.NativeProfileLean
	launch, err := agent.ResolveLaunch(kind, lean, agent.LaunchPreferences{ExcludedSkills: excluded})
	if errors.Is(err, agent.ErrLaunchOverrideUnsupported) {
		return LaunchPreview{Profile: agent.LaunchProfileFor(lean),
			Refusal: "This harness cannot enforce skill exclusions. Working and Chat turns of this role are refused while any are saved."}, nil
	}
	if err != nil {
		return LaunchPreview{}, erp.IssueInvalid
	}
	return LaunchPreview{Profile: launch.Profile, Fingerprint: launch.Fingerprint(), Native: launch.Native()}, nil
}
