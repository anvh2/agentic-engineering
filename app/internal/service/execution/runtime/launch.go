package runtime

import (
	"context"
	"errors"
	"fmt"

	teamapi "github.com/anvh2/agentic-engineering/app/api/team"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	exemodels "github.com/anvh2/agentic-engineering/app/internal/service/execution/models"
)

type Launcher struct {
	settings    func(context.Context) (models.Settings, error)
	preferences exemodels.RolePreferences
}

func NewLauncher(settings func(context.Context) (models.Settings, error), preferences exemodels.RolePreferences) *Launcher {
	return &Launcher{settings: settings, preferences: preferences}
}

func (l *Launcher) Profile(ctx context.Context, harness models.Harness) models.NativeProfile {
	if l.settings == nil {
		return models.NativeProfileNative
	}
	settings, err := l.settings(ctx)
	if err != nil || settings.Metadata.Desktop.NativeProfile != models.NativeProfileLean ||
		(harness != models.HarnessClaude && harness != models.HarnessCodex) {
		return models.NativeProfileNative
	}
	return models.NativeProfileLean
}

func (l *Launcher) Config(ctx context.Context, member teamapi.Agent, kind agent.Kind, profile models.NativeProfile) (agent.LaunchConfig, error) {
	var preferences agent.LaunchPreferences
	if l.preferences != nil {
		excluded, err := l.preferences(ctx, member.Role.Name, member.Harness)
		if err != nil {
			return agent.LaunchConfig{}, fmt.Errorf("read role launch preferences: %w", err)
		}
		preferences.ExcludedSkills = excluded
	}
	launch, err := agent.ResolveLaunch(kind, profile == models.NativeProfileLean, preferences)
	if errors.Is(err, agent.ErrLaunchOverrideUnsupported) {
		return agent.LaunchConfig{}, unenforceableExclusions(member, len(preferences.ExcludedSkills), err)
	}
	return launch, err
}

func unenforceableExclusions(member teamapi.Agent, count int, cause error) *exemodels.PreflightError {
	product := agent.Kind(member.Harness).Label()
	exclusions := fmt.Sprintf("%d skill exclusions", count)
	if count == 1 {
		exclusions = "1 skill exclusion"
	}
	failure := exemodels.NewPreflightError(nil, exemodels.CodeSkillExclusion, "agent.skills",
		"skill exclusions the "+product+" harness can enforce", "",
		fmt.Sprintf("the %s role has %s saved for %s, which cannot enforce them (%v)", member.Role.Name, exclusions, product, cause),
		"Remove the role's "+product+" skill exclusions in Team, or run the role on a harness that enforces them, then retry.")
	failure.Agent = exemodels.Sanitize(fmt.Sprintf("%s (%s, %s)", member.Name, member.Role.Name, product))
	return failure
}

func (l *Launcher) Preview(ctx context.Context, harness models.Harness, excluded []string) (exemodels.LaunchPreview, error) {
	kind := agent.Kind(harness)
	if kind != agent.Claude && kind != agent.Codex {
		return exemodels.LaunchPreview{}, erp.IssueInvalid
	}
	lean := l.Profile(ctx, harness) == models.NativeProfileLean
	launch, err := agent.ResolveLaunch(kind, lean, agent.LaunchPreferences{ExcludedSkills: excluded})
	if errors.Is(err, agent.ErrLaunchOverrideUnsupported) {
		return exemodels.LaunchPreview{
			Profile: agent.LaunchProfileFor(lean),
			Refusal: "This harness cannot enforce skill exclusions. Working and Chat turns of this role are refused while any are saved.",
		}, nil
	}
	if err != nil {
		return exemodels.LaunchPreview{}, erp.IssueInvalid
	}
	return exemodels.LaunchPreview{
		Profile:     launch.Profile,
		Fingerprint: launch.Fingerprint(),
		Native:      launch.Native(),
	}, nil
}
