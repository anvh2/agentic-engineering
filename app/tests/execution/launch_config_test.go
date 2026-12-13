package execution_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"

	configuration "github.com/anvh2/agentic-engineering/app/internal/service/configuration/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// rolePreferences is a stand-in for the Environment Doctor's role preference
// store (PR #152): explicit exclusions by role and harness, changeable between
// turns, and a record of what the runtime asked for.
type rolePreferences struct {
	mu       sync.Mutex
	excluded map[string][]string // "role/HARNESS" -> skills
	asked    []string
}

func (r *rolePreferences) set(role, harness string, skills ...string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.excluded[role+"/"+harness] = skills
}

func (r *rolePreferences) read(_ context.Context, role, harness string) ([]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.asked = append(r.asked, role+"/"+harness)
	return slices.Clone(r.excluded[role+"/"+harness]), nil
}

func rejectAndApprove(f *execfixture.Fixture) {
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictChangesRequested, `[{"id":"AC-1","status":"FAILED","evidence":"lib.txt unchanged"}]`, nil))
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(kindOf(f.Harnesses.ReviewerHarness))))
}

// Without an explicit owner override, NATIVE and LEAN both launch every turn
// with native defaults: no skill, plugin, app, memory or connector is turned
// off by the runtime.
func TestBothProfilesKeepNativeDefaultsWithoutOwnerOverrides(t *testing.T) {
	for _, profile := range []configuration.NativeProfile{configuration.NativeProfileNative, configuration.NativeProfileLean} {
		t.Run(string(profile), func(t *testing.T) {
			preferences := &rolePreferences{excluded: map[string][]string{}}
			f := execfixture.New(t, execfixture.Options{
				AssigneeHarness: "CLAUDE",
				ReviewerHarness: "CODEX",
				Description:     testCriteria,
				RolePreferences: preferences.read,
			})
			f.SetNativeProfile(t, profile)
			f.AssigneeAdapter().Queue(f.Implement(change))
			f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(agent.Codex)))
			f.Start(t)
			f.Wait(t, workflowapi.PhaseInReview)
			for _, spec := range append(f.AssigneeAdapter().Specs(), f.ReviewerAdapter().Specs()...) {
				if len(spec.Launch.ExcludedSkills) != 0 || spec.Launch.Lean() != (profile == configuration.NativeProfileLean) {
					t.Fatalf("launch %+v under %s", spec.Launch, profile)
				}
				if native := spec.Launch.Native(); len(native.SkillOverrides) != 0 || len(native.CodexConfig) != 0 {
					t.Fatalf("%s overrode native configuration without an owner override: %+v", profile, native)
				}
			}
		})
	}
}

// An explicit exclusion applies to the role it was configured for and no other,
// and a session keeps being resumed while the effective configuration holds.
func TestRolePreferencesApplyOnlyToTheirRole(t *testing.T) {
	preferences := &rolePreferences{excluded: map[string][]string{}}
	preferences.set("Developer", "CLAUDE", "ui-ux-pro-max")
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: "CLAUDE",
		ReviewerHarness: "CLAUDE",
		Description:     testCriteria,
		RolePreferences: preferences.read,
	})
	rejectAndApprove(f)
	f.Start(t)
	f.Wait(t, workflowapi.PhaseInReview)

	assignee, reviewer := specsWith(f, agent.AccessImplement), specsWith(f, agent.AccessReview)
	if len(assignee) != 2 || len(reviewer) != 2 {
		t.Fatalf("turns: %d assignee, %d reviewer", len(assignee), len(reviewer))
	}
	for _, spec := range assignee {
		if !slices.Equal(spec.Launch.ExcludedSkills, []string{"ui-ux-pro-max"}) {
			t.Fatalf("the Developer's exclusion did not reach its turn: %+v", spec.Launch)
		}
	}
	for _, spec := range reviewer {
		if len(spec.Launch.ExcludedSkills) != 0 {
			t.Fatalf("the Reviewer inherited another role's exclusion: %+v", spec.Launch)
		}
	}
	if assignee[1].NativeSessionID == "" || reviewer[1].NativeSessionID == "" {
		t.Fatal("an unchanged effective configuration must keep resuming its session")
	}
	preferences.mu.Lock()
	defer preferences.mu.Unlock()
	if !slices.Contains(preferences.asked, "Developer/CLAUDE") || !slices.Contains(preferences.asked, "Reviewer/CLAUDE") {
		t.Fatalf("preferences were not read by role and harness: %v", preferences.asked)
	}
}

// specsWith are the turns of one duty on the shared Claude mock.
func specsWith(f *execfixture.Fixture, access agent.Access) []agent.TurnSpec {
	var out []agent.TurnSpec
	for _, spec := range f.AssigneeAdapter().Specs() {
		if spec.Access == access {
			out = append(out, spec)
		}
	}
	return out
}

// Changing a role's overrides changes its effective configuration: the next
// turn starts a new native session instead of resuming one created with other
// skills listed. The other role's session is unaffected.
func TestRolePreferenceChangeStartsANewSession(t *testing.T) {
	preferences := &rolePreferences{excluded: map[string][]string{}}
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: "CLAUDE",
		ReviewerHarness: "CODEX",
		Description:     testCriteria,
		RolePreferences: preferences.read,
	})
	f.AssigneeAdapter().Queue(f.Implement(change))
	rejected := f.Review(collmodel.VerdictChangesRequested, `[{"id":"AC-1","status":"FAILED","evidence":"lib.txt unchanged"}]`, nil)
	review := rejected.Do
	rejected.Do = func(ctx context.Context, spec agent.TurnSpec) error {
		preferences.set("Developer", "CLAUDE", "ui-ux-pro-max")
		return review(ctx, spec)
	}
	f.ReviewerAdapter().Queue(rejected)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	f.Wait(t, workflowapi.PhaseInReview)

	first, second := f.AssigneeAdapter().Specs()[0], f.AssigneeAdapter().Specs()[1]
	if len(first.Launch.ExcludedSkills) != 0 || !slices.Equal(second.Launch.ExcludedSkills, []string{"ui-ux-pro-max"}) {
		t.Fatalf("launches %+v then %+v", first.Launch, second.Launch)
	}
	if second.NativeSessionID != "" || second.Instructions == "" {
		t.Fatalf("a changed configuration resumed session %q", second.NativeSessionID)
	}
	if f.ReviewerAdapter().Specs()[1].NativeSessionID == "" {
		t.Fatal("the reviewer's unchanged configuration must keep its session")
	}
}

// Codex has no verified per-launch skill exclusion: a Codex role with one is
// refused before the harness starts, never launched without the exclusion.
func TestUnenforceableOverrideIsRefusedNotDropped(t *testing.T) {
	preferences := &rolePreferences{excluded: map[string][]string{}}
	preferences.set("Developer", "CODEX", "comfy")
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: "CODEX",
		ReviewerHarness: "CLAUDE",
		Description:     testCriteria,
		RolePreferences: preferences.read,
	})
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.Start(t)
	f.Wait(t, workflowapi.PhaseFailed)
	if specs := f.AssigneeAdapter().Specs(); len(specs) != 0 {
		t.Fatalf("Codex was launched without the owner's exclusion: %+v", specs[0].Launch)
	}
}

// The configuration preview is the launch execution uses: for each profile
// the preview of a role's exclusions has the fingerprint and native settings
// of the turn that role then runs, and a Codex exclusion previews as refused.
func TestLaunchPreviewMatchesExecution(t *testing.T) {
	for _, profile := range []configuration.NativeProfile{configuration.NativeProfileNative, configuration.NativeProfileLean} {
		t.Run(string(profile), func(t *testing.T) {
			preferences := &rolePreferences{excluded: map[string][]string{}}
			preferences.set("Developer", "CLAUDE", "ui-ux-pro-max")
			f := execfixture.New(t, execfixture.Options{
				AssigneeHarness: "CLAUDE",
				ReviewerHarness: "CODEX",
				Description:     testCriteria,
				RolePreferences: preferences.read,
			})
			f.SetNativeProfile(t, profile)
			preview, err := f.Launcher.Preview(context.Background(), "CLAUDE", []string{"ui-ux-pro-max"})
			if err != nil || preview.Refusal != "" {
				t.Fatalf("preview %+v, %v", preview, err)
			}
			f.AssigneeAdapter().Queue(f.Implement(change))
			f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(agent.Codex)))
			f.Start(t)
			f.Wait(t, workflowapi.PhaseInReview)
			launch := f.AssigneeAdapter().Specs()[0].Launch
			native := launch.Native()
			if preview.Fingerprint != launch.Fingerprint() || preview.Profile != launch.Profile ||
				preview.Native.AlwaysLoadCollaborationTools != native.AlwaysLoadCollaborationTools ||
				len(preview.Native.SkillOverrides) != 1 || preview.Native.SkillOverrides["ui-ux-pro-max"] != native.SkillOverrides["ui-ux-pro-max"] {
				t.Fatalf("preview %+v differs from executed launch %+v (%+v)", preview, launch, native)
			}
			refused, err := f.Launcher.Preview(context.Background(), "CODEX", []string{"comfy"})
			if err != nil || refused.Refusal == "" || refused.Fingerprint != "" {
				t.Fatalf("a Codex exclusion must preview as refused: %+v, %v", refused, err)
			}
			if inherited, err := f.Launcher.Preview(context.Background(), "CODEX", nil); err != nil || inherited.Refusal != "" || len(inherited.Native.CodexConfig) != 0 {
				t.Fatalf("Codex without exclusions keeps native defaults: %+v, %v", inherited, err)
			}
		})
	}
}

// AEP-10 attempt 1: the Reviewer's role had skill exclusions saved for Codex,
// which cannot enforce them. The refusal is found before any native turn, at
// preflight, with a report naming the agent and what to change, instead of
// after the Developer's whole turn as a generic execution failure.
func TestUnenforceableReviewerOverrideFailsPreflightBeforeDispatch(t *testing.T) {
	preferences := &rolePreferences{excluded: map[string][]string{}}
	preferences.set("Reviewer", "CODEX", "comfy", "find-skills")
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: "CLAUDE",
		ReviewerHarness: "CODEX",
		Description:     testCriteria,
		RolePreferences: preferences.read,
	})
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.Start(t)
	failed := f.Wait(t, workflowapi.PhaseFailed)
	if len(failed.Runs) != 0 || len(f.AssigneeAdapter().Specs()) != 0 {
		t.Fatalf("a native turn was dispatched before the refusal: %d runs", len(failed.Runs))
	}
	if failed.Error != erp.IssuePreflightFailed.Error() {
		t.Fatalf("error %q is not actionable", failed.Error)
	}
	report := activityText(failed, "preflight")
	for _, want := range []string{"PREFLIGHT_SKILL_EXCLUSION_UNSUPPORTED", "(Reviewer, Codex)", "2 skill exclusions", "Remove"} {
		if !strings.Contains(report, want) {
			t.Errorf("report lacks %q:\n%s", want, report)
		}
	}
}

// An exclusion saved while the execution runs is refused at the next turn
// with the same actionable report, not as a generic failure.
func TestUnenforceableOverrideSavedMidRunIsReported(t *testing.T) {
	preferences := &rolePreferences{excluded: map[string][]string{}}
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: "CLAUDE",
		ReviewerHarness: "CODEX",
		Description:     testCriteria,
		RolePreferences: preferences.read,
	})
	implement := f.Implement(change)
	do := implement.Do
	implement.Do = func(ctx context.Context, spec agent.TurnSpec) error {
		preferences.set("Reviewer", "CODEX", "comfy")
		return do(ctx, spec)
	}
	f.AssigneeAdapter().Queue(implement)
	f.Start(t)
	failed := f.Wait(t, workflowapi.PhaseFailed)
	if len(f.ReviewerAdapter().Specs()) != 0 {
		t.Fatal("Codex was launched without the owner's exclusion")
	}
	if failed.Error != erp.IssuePreflightFailed.Error() || !strings.Contains(activityText(failed, "preflight"), "PREFLIGHT_SKILL_EXCLUSION_UNSUPPORTED") {
		t.Fatalf("error %q, report:\n%s", failed.Error, activityText(failed, "preflight"))
	}
}
