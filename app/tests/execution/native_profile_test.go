package execution_test

import (
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

func TestLeanProfileAppliesToBothHarnessesAndIsRecordedPerRun(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{AssigneeHarness: "CLAUDE", ReviewerHarness: "CODEX", Description: testCriteria})
	f.SetNativeProfile(t, models.NativeProfileLean)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseInReview)

	if !f.AssigneeAdapter().LastSpec().Launch.Lean() || !f.ReviewerAdapter().LastSpec().Launch.Lean() {
		t.Fatalf("lean must reach Claude and Codex: claude=%v codex=%v", f.AssigneeAdapter().LastSpec().Launch.Lean(), f.ReviewerAdapter().LastSpec().Launch.Lean())
	}
	if view.Runs[0].Metadata.Launch.LaunchProfile != agent.LaunchLean+"+isolation:"+agent.IsolationStrict ||
		view.Runs[1].Metadata.Launch.LaunchProfile != agent.LaunchLean {
		t.Fatalf("each run must record the profile it really ran with: %q %q", view.Runs[0].Metadata.Launch.LaunchProfile, view.Runs[1].Metadata.Launch.LaunchProfile)
	}
}

func TestDefaultProfileLeavesEveryTurnNative(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{AssigneeHarness: "CLAUDE", ReviewerHarness: "CODEX", Description: testCriteria})
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseInReview)
	if f.AssigneeAdapter().LastSpec().Launch.Lean() || f.ReviewerAdapter().LastSpec().Launch.Lean() ||
		view.Runs[0].Metadata.Launch.LaunchProfile != agent.LaunchNative+"+isolation:"+agent.IsolationStrict ||
		view.Runs[1].Metadata.Launch.LaunchProfile != agent.LaunchNative {
		t.Fatalf("an unset profile must be NATIVE: %+v", view.Runs[0])
	}
}
