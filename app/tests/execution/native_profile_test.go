package execution_test

import (
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"

	configuration "github.com/anvh2/agentic-engineering/app/internal/service/configuration/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// The lean profile reaches both harnesses, it is recorded per run, and the
// default leaves every turn exactly as before.
func TestLeanProfileAppliesToBothHarnessesAndIsRecordedPerRun(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{AssigneeHarness: "Claude", ReviewerHarness: "Codex", Description: testCriteria})
	f.SetNativeProfile(t, configuration.NativeProfileLean)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	view := f.Wait(t, workflowapi.PhaseInReview)

	if !f.AssigneeAdapter().LastSpec().Launch.Lean() || !f.ReviewerAdapter().LastSpec().Launch.Lean() {
		t.Fatalf("lean must reach Claude and Codex: claude=%v codex=%v", f.AssigneeAdapter().LastSpec().Launch.Lean(), f.ReviewerAdapter().LastSpec().Launch.Lean())
	}
	if view.Runs[0].NativeProfile != configuration.NativeProfileLean || view.Runs[1].NativeProfile != configuration.NativeProfileLean {
		t.Fatalf("each run must record the profile it really ran with: %q %q", view.Runs[0].NativeProfile, view.Runs[1].NativeProfile)
	}
}

func TestDefaultProfileLeavesEveryTurnNative(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{AssigneeHarness: "Claude", ReviewerHarness: "Codex", Description: testCriteria})
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	view := f.Wait(t, workflowapi.PhaseInReview)
	if f.AssigneeAdapter().LastSpec().Launch.Lean() || f.ReviewerAdapter().LastSpec().Launch.Lean() ||
		view.Runs[0].NativeProfile != configuration.NativeProfileNative || view.Runs[1].NativeProfile != configuration.NativeProfileNative {
		t.Fatalf("an unset profile must be NATIVE: %+v", view.Runs[0])
	}
}
