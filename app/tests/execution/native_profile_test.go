package execution_test

import (
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
	issues "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow"
	team "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// The lean profile reaches both harnesses, it is recorded per run, and the
// default leaves every turn exactly as before.
func TestLeanProfileAppliesToBothHarnessesAndIsRecordedPerRun(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{AssigneeHarness: "Claude", ReviewerHarness: "Codex", Description: testCriteria})
	f.SetNativeProfile(t, team.NativeProfileLean)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	view := f.Wait(t, issues.PhaseInReview)

	if !f.AssigneeAdapter().LastSpec().Launch.Lean() || !f.ReviewerAdapter().LastSpec().Launch.Lean() {
		t.Fatalf("lean must reach Claude and Codex: claude=%v codex=%v", f.AssigneeAdapter().LastSpec().Launch.Lean(), f.ReviewerAdapter().LastSpec().Launch.Lean())
	}
	if view.Runs[0].NativeProfile != team.NativeProfileLean || view.Runs[1].NativeProfile != team.NativeProfileLean {
		t.Fatalf("each run must record the profile it really ran with: %q %q", view.Runs[0].NativeProfile, view.Runs[1].NativeProfile)
	}
}

func TestDefaultProfileLeavesEveryTurnNative(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{AssigneeHarness: "Claude", ReviewerHarness: "Codex", Description: testCriteria})
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	view := f.Wait(t, issues.PhaseInReview)
	if f.AssigneeAdapter().LastSpec().Launch.Lean() || f.ReviewerAdapter().LastSpec().Launch.Lean() ||
		view.Runs[0].NativeProfile != team.NativeProfileNative || view.Runs[1].NativeProfile != team.NativeProfileNative {
		t.Fatalf("an unset profile must be NATIVE: %+v", view.Runs[0])
	}
}
