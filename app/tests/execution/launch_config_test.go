package execution_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

type rolePreferences struct {
	mu       sync.Mutex
	excluded map[string][]string
	asked    []string
}

func (r *rolePreferences) set(role, harness string, skills ...string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.excluded[role+"/"+harness] = skills
}

func (r *rolePreferences) read(_ context.Context, role string, harness models.Harness) ([]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.asked = append(r.asked, role+"/"+string(harness))
	return slices.Clone(r.excluded[role+"/"+string(harness)]), nil
}

func rejectAndApprove(f *execfixture.Fixture) {
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, `[{"id":"AC-1","status":"FAILED","evidence":"lib.txt unchanged"}]`, nil))
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(execfixture.KindOf(f.Harnesses.ReviewerHarness))))
}

func TestBothProfilesKeepNativeDefaultsWithoutOwnerOverrides(t *testing.T) {
	for _, profile := range []models.NativeProfile{models.NativeProfileNative, models.NativeProfileLean} {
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
			f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
			f.Start(t)
			f.Wait(t, models.ExecutionPhaseInReview)
			for _, spec := range append(f.AssigneeAdapter().Specs(), f.ReviewerAdapter().Specs()...) {
				if len(spec.Launch.ExcludedSkills) != 0 || spec.Launch.Lean() != (profile == models.NativeProfileLean) {
					t.Fatalf("launch %+v under %s", spec.Launch, profile)
				}
				if native := spec.Launch.Native(); len(native.SkillOverrides) != 0 || len(native.CodexConfig) != 0 {
					t.Fatalf("%s overrode native configuration without an owner override: %+v", profile, native)
				}
			}
		})
	}
}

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
	f.Wait(t, models.ExecutionPhaseInReview)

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

func specsWith(f *execfixture.Fixture, access agent.Access) []agent.TurnSpec {
	var out []agent.TurnSpec
	for _, spec := range f.AssigneeAdapter().Specs() {
		if spec.Access == access {
			out = append(out, spec)
		}
	}
	return out
}

func TestRolePreferenceChangeStartsANewSession(t *testing.T) {
	preferences := &rolePreferences{excluded: map[string][]string{}}
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: "CLAUDE",
		ReviewerHarness: "CODEX",
		Description:     testCriteria,
		RolePreferences: preferences.read,
	})
	f.AssigneeAdapter().Queue(f.Implement(change))
	rejected := f.Review(models.ReviewVerdictChangesRequested, `[{"id":"AC-1","status":"FAILED","evidence":"lib.txt unchanged"}]`, nil)
	review := rejected.Do
	rejected.Do = func(ctx context.Context, spec agent.TurnSpec) error {
		preferences.set("Developer", "CLAUDE", "ui-ux-pro-max")
		return review(ctx, spec)
	}
	f.ReviewerAdapter().Queue(rejected)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseInReview)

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

func TestUnenforceableOverrideIsReportedNotRefused(t *testing.T) {
	preferences := &rolePreferences{excluded: map[string][]string{}}
	preferences.set("Developer", "CODEX", "comfy")
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: "CODEX",
		ReviewerHarness: "CLAUDE",
		Description:     testCriteria,
		RolePreferences: preferences.read,
	})
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Claude)))
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseInReview)
	specs := f.AssigneeAdapter().Specs()
	if len(specs) == 0 {
		t.Fatal("an exclusion Codex cannot enforce must not stop the turn")
	}
	launch := specs[0].Launch
	if len(launch.ExcludedSkills) != 0 || !slices.Equal(launch.UnenforcedSkills, []string{"comfy"}) {
		t.Fatalf("Codex must run without the exclusion and say it was not applied: %+v", launch)
	}
	if launch.Fingerprint() != agent.LaunchNative {
		t.Fatalf("an exclusion that changes nothing must not change the session identity: %s", launch.Fingerprint())
	}
}

func TestLaunchPreviewMatchesExecution(t *testing.T) {
	for _, profile := range []models.NativeProfile{models.NativeProfileNative, models.NativeProfileLean} {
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
			if err != nil || len(preview.Unenforced) != 0 {
				t.Fatalf("preview %+v, %v", preview, err)
			}
			f.AssigneeAdapter().Queue(f.Implement(change))
			f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
			f.Start(t)
			f.Wait(t, models.ExecutionPhaseInReview)
			launch := f.AssigneeAdapter().Specs()[0].Launch
			native := launch.Native()
			if preview.Fingerprint != launch.Fingerprint() || preview.Profile != launch.Profile ||
				preview.Native.AlwaysLoadCollaborationTools != native.AlwaysLoadCollaborationTools ||
				len(preview.Native.SkillOverrides) != 1 || preview.Native.SkillOverrides["ui-ux-pro-max"] != native.SkillOverrides["ui-ux-pro-max"] {
				t.Fatalf("preview %+v differs from executed launch %+v (%+v)", preview, launch, native)
			}
			unenforced, err := f.Launcher.Preview(context.Background(), "CODEX", []string{"comfy"})
			if err != nil || !slices.Equal(unenforced.Unenforced, []string{"comfy"}) || len(unenforced.Native.SkillOverrides) != 0 {
				t.Fatalf("a Codex exclusion must preview as not applied: %+v, %v", unenforced, err)
			}
			if inherited, err := f.Launcher.Preview(context.Background(), "CODEX", nil); err != nil || len(inherited.Unenforced) != 0 || len(inherited.Native.CodexConfig) != 0 {
				t.Fatalf("Codex without exclusions keeps native defaults: %+v, %v", inherited, err)
			}
		})
	}
}

func TestUnenforceableOverrideIsAnnouncedOnTheIssueBeforeAnyTurn(t *testing.T) {
	preferences := &rolePreferences{excluded: map[string][]string{}}
	preferences.set("Reviewer", "CODEX", "comfy", "find-skills")
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: "CLAUDE",
		ReviewerHarness: "CODEX",
		Description:     testCriteria,
		RolePreferences: preferences.read,
	})
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseInReview)
	report := activityText(t, f, f.IssueID, "preflight")
	for _, want := range []string{"(Reviewer, Codex)", "2 saved skill exclusion(s) are not applied", "comfy, find-skills", "required"} {
		if !strings.Contains(report, want) {
			t.Errorf("the issue's preflight notice lacks %q:\n%s", want, report)
		}
	}
}

func TestRequiredExclusionsRefuseBeforeDispatchWhenTheHarnessCannotEnforceThem(t *testing.T) {
	preferences := &rolePreferences{excluded: map[string][]string{}}
	preferences.set("Reviewer", "CODEX", "comfy", "find-skills")
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: "CLAUDE",
		ReviewerHarness: "CODEX",
		Description:     testCriteria,
		RolePreferences: preferences.read,
	})
	f.SetLaunchPolicy(t, true, false)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.Start(t)
	failed := f.Wait(t, models.ExecutionPhaseFailed)
	if len(failed.Runs) != 0 || len(f.AssigneeAdapter().Specs()) != 0 {
		t.Fatalf("a native turn was dispatched before the refusal: %d runs", len(failed.Runs))
	}
	report := activityText(t, f, f.IssueID, "preflight")
	for _, want := range []string{"PREFLIGHT_SKILL_EXCLUSION_UNSUPPORTED", "(Reviewer, Codex)", "2 skill exclusions", "treat saved exclusions as preferences"} {
		if !strings.Contains(report, want) {
			t.Errorf("report lacks %q:\n%s", want, report)
		}
	}
	preview, err := f.Launcher.Preview(context.Background(), "CODEX", []string{"comfy"})
	if err != nil || preview.Refusal == "" || preview.Fingerprint != "" {
		t.Fatalf("a required Codex exclusion must preview as refused: %+v, %v", preview, err)
	}
}

func TestUnenforceableReviewerOverrideDoesNotBlockTheReview(t *testing.T) {
	preferences := &rolePreferences{excluded: map[string][]string{}}
	preferences.set("Reviewer", "CODEX", "comfy", "find-skills")
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: "CLAUDE",
		ReviewerHarness: "CODEX",
		Description:     testCriteria,
		RolePreferences: preferences.read,
	})
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseInReview)
	specs := f.ReviewerAdapter().Specs()
	if len(specs) == 0 || !slices.Equal(specs[0].Launch.UnenforcedSkills, []string{"comfy", "find-skills"}) || len(specs[0].Launch.ExcludedSkills) != 0 {
		t.Fatalf("the reviewer must run, reporting both exclusions as not applied: %+v", specs)
	}
}

func TestUnenforceableOverrideSavedMidRunDoesNotFailTheRun(t *testing.T) {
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
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseInReview)
	specs := f.ReviewerAdapter().Specs()
	if len(specs) == 0 || !slices.Equal(specs[0].Launch.UnenforcedSkills, []string{"comfy"}) {
		t.Fatalf("an exclusion saved mid-run must reach the reviewer's launch record as not applied: %+v", specs)
	}
}

func TestOwnerIsolationChoiceDecidesTheClaudeLaunch(t *testing.T) {
	cases := []struct {
		name        string
		mode        models.ClaudeIsolation
		levers      []string
		fingerprint string
		denied      []string
	}{
		{"unset keeps the strict set", "", nil, "NATIVE+isolation:STRICT/1", []string{"Agent", "ListAgents", "ReportFindings", "ScheduleWakeup"}},
		{"native defaults", models.ClaudeIsolationNativeDefaults, nil, agent.LaunchNative, nil},
		{"custom subset", models.ClaudeIsolationCustom, []string{"native-subagents"}, "NATIVE+isolation:CUSTOM/1:native-subagents", []string{"Agent"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := execfixture.New(t, execfixture.Options{
				AssigneeHarness: "CLAUDE",
				ReviewerHarness: "CODEX",
				Description:     testCriteria,
			})
			if tc.mode != "" {
				f.SetClaudeIsolation(t, tc.mode, tc.levers...)
			}
			preview, err := f.Launcher.Preview(context.Background(), "CLAUDE", nil)
			if err != nil {
				t.Fatal(err)
			}
			f.AssigneeAdapter().Queue(f.Implement(change))
			f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
			f.Start(t)
			f.Wait(t, models.ExecutionPhaseInReview)
			launch := f.AssigneeAdapter().Specs()[0].Launch
			native := launch.Native()
			if launch.Fingerprint() != tc.fingerprint || !slices.Equal(native.DisallowedTools, tc.denied) {
				t.Fatalf("launch %s denied %v, want %s denied %v", launch.Fingerprint(), native.DisallowedTools, tc.fingerprint, tc.denied)
			}
			if preview.Fingerprint != launch.Fingerprint() || !slices.Equal(preview.Native.DisallowedTools, native.DisallowedTools) {
				t.Fatalf("preview %+v differs from the executed launch %+v", preview, launch)
			}
			if reviewer := f.ReviewerAdapter().Specs()[0].Launch; reviewer.Isolation != "" || reviewer.Fingerprint() != agent.LaunchNative {
				t.Fatalf("Codex has no isolation levers: %+v", reviewer)
			}
		})
	}
}
