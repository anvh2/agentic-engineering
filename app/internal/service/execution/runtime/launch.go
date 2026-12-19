package runtime

import (
	"context"
	"errors"
	"fmt"
	"sync"

	teamapi "github.com/anvh2/agentic-engineering/app/api/team"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	exemodels "github.com/anvh2/agentic-engineering/app/internal/service/execution/models"
)

type Launcher struct {
	settings    func(context.Context) (models.Settings, error)
	preferences exemodels.RolePreferences

	mu   sync.Mutex
	last *agent.LaunchSettings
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

// Settings returns the Owner's choices that shape a launch: how far Antra
// narrows a Claude session, and whether saved skill exclusions are required.
// Unset settings mean Optimized and preferences, what every session ran under
// before the choices existed. When the store cannot be read it returns the
// choices it last read, so a run in progress keeps the Owner's choice instead
// of failing or reverting. Before any read has succeeded the store is down for
// the budget gate too, which refuses to start a turn then; the defaults it
// returns are never the basis of a turn that started.
func (l *Launcher) Settings(ctx context.Context) (agent.LaunchSettings, error) {
	if l.settings == nil {
		return agent.LaunchSettings{}, nil
	}
	settings, err := l.settings(ctx)
	l.mu.Lock()
	defer l.mu.Unlock()
	if err != nil {
		if l.last != nil {
			return *l.last, nil
		}
		return agent.LaunchSettings{}, nil
	}
	read := agent.SettingsOf(settings.Metadata.Desktop)
	l.last = &read
	return read, nil
}

func (l *Launcher) Config(ctx context.Context, member teamapi.Agent, kind agent.Kind, profile models.NativeProfile) (agent.LaunchConfig, error) {
	preferences := agent.LaunchPreferences{}
	if l.preferences != nil {
		excluded, err := l.preferences(ctx, member.Role.Name, member.Harness)
		if err != nil {
			return agent.LaunchConfig{}, fmt.Errorf("read role launch preferences: %w", err)
		}
		preferences.ExcludedSkills = excluded
	}
	settings, err := l.Settings(ctx)
	if err != nil {
		return agent.LaunchConfig{}, err
	}
	preferences.Isolation, preferences.RequireExclusions = settings.Isolation, settings.RequireExclusions
	launch, err := agent.ResolveLaunch(kind, profile == models.NativeProfileLean, preferences)
	if errors.Is(err, agent.ErrLaunchOverrideUnsupported) {
		return agent.LaunchConfig{}, unenforceableExclusions(member, len(preferences.ExcludedSkills), err)
	}
	return launch, err
}

// unenforceableExclusions is the refusal the Owner asked for by requiring
// saved exclusions: the harness cannot enforce them, so the turn does not run.
func unenforceableExclusions(member teamapi.Agent, count int, cause error) *exemodels.PreflightError {
	product := agent.Kind(member.Harness).Label()
	exclusions := fmt.Sprintf("%d skill exclusions", count)
	if count == 1 {
		exclusions = "1 skill exclusion"
	}
	failure := exemodels.NewPreflightError(nil, exemodels.CodeSkillExclusion, "agent.skills",
		"skill exclusions the "+product+" harness can enforce", "",
		fmt.Sprintf("the %s role has %s saved for %s, which cannot enforce them, and Settings requires saved exclusions (%v)", member.Role.Name, exclusions, product, cause),
		"Remove the role's "+product+" skill exclusions in Team, run the role on a harness that enforces them, or in Settings treat saved exclusions as preferences, then retry.")
	failure.Agent = exemodels.Sanitize(fmt.Sprintf("%s (%s, %s)", member.Name, member.Role.Name, product))
	return failure
}

func (l *Launcher) Preview(ctx context.Context, harness models.Harness, excluded []string) (exemodels.LaunchPreview, error) {
	kind := agent.Kind(harness)
	if kind != agent.Claude && kind != agent.Codex {
		return exemodels.LaunchPreview{}, erp.IssueInvalid
	}
	settings, err := l.Settings(ctx)
	if err != nil {
		return exemodels.LaunchPreview{}, err
	}
	lean := l.Profile(ctx, harness) == models.NativeProfileLean
	launch, err := agent.ResolveLaunch(kind, lean, agent.LaunchPreferences{ExcludedSkills: excluded, Isolation: settings.Isolation, RequireExclusions: settings.RequireExclusions})
	if errors.Is(err, agent.ErrLaunchOverrideUnsupported) {
		return exemodels.LaunchPreview{
			Profile: agent.LaunchProfileFor(lean),
			Refusal: "This harness cannot enforce skill exclusions and Settings requires saved exclusions, so Working and Chat turns of this role are refused while any are saved.",
		}, nil
	}
	if err != nil {
		return exemodels.LaunchPreview{}, erp.IssueInvalid
	}
	return exemodels.LaunchPreview{
		Profile:     launch.Profile,
		Fingerprint: launch.Fingerprint(),
		Native:      launch.Native(),
		Unenforced:  launch.UnenforcedSkills,
	}, nil
}

// HarnessSettings describes what Antra changes in a harness's native launch
// under the stored choice, for the Settings page.
func (l *Launcher) HarnessSettings(ctx context.Context, harness models.Harness) (exemodels.HarnessSettings, error) {
	settings, err := l.Settings(ctx)
	if err != nil {
		return exemodels.HarnessSettings{}, err
	}
	view, err := agent.DescribeHarness(agent.Kind(harness), settings)
	if err != nil {
		return exemodels.HarnessSettings{}, erp.IssueInvalid
	}
	return view, nil
}
