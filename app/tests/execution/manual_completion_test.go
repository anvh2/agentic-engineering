package execution_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models/working"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/issues"
	"github.com/anvh2/agentic-engineering/app/internal/store"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

const completionReason = "Verified by hand; the reviewer could not run in this environment."

// failedReview leaves a failed execution that has an implementation, usage and
// messages: the reviewer ends its turn without recording a verdict.
func failedReview(t *testing.T) *execfixture.Fixture {
	t.Helper()
	f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})
	f.AssigneeAdapter().Queue(f.Implement(change, cumulativeUsage(agent.Claude, 100, 10, ptr(0.02))))
	f.ReviewerAdapter().Queue(f.Idle())
	f.Start(t)
	f.Wait(t, issues.PhaseFailed)
	return f
}

func boardIssue(t *testing.T, f *execfixture.Fixture) working.Issue {
	t.Helper()
	issue, err := f.DB.WorkingIssue(context.Background(), f.IssueID)
	if err != nil {
		t.Fatal(err)
	}
	return issue
}

// recorded is everything the failed execution left: its durable checkpoint and
// the view with runs, usage, messages, activity and delivery.
func recorded(t *testing.T, f *execfixture.Fixture) (store.ExecutionCheckpoint, string) {
	t.Helper()
	checkpoints, err := f.DB.LoadExecutions(context.Background())
	if err != nil || len(checkpoints) != 1 {
		t.Fatalf("checkpoints = %d, %v", len(checkpoints), err)
	}
	view, err := json.Marshal(f.View(t))
	if err != nil {
		t.Fatal(err)
	}
	return checkpoints[0], string(view)
}

func TestDirectorCompletesAFailedIssueWithoutChangingItsExecution(t *testing.T) {
	f := failedReview(t)
	ctx := context.Background()
	issue := boardIssue(t, f)
	if issue.Status != working.InProgress {
		t.Fatalf("failed issue status = %s", issue.Status)
	}
	checkpoint, view := recorded(t, f)
	unchanged := func(stage string) {
		t.Helper()
		gotCheckpoint, gotView := recorded(t, f)
		if gotCheckpoint.Phase != "FAILED" || gotCheckpoint.Version != checkpoint.Version || string(gotCheckpoint.Data) != string(checkpoint.Data) {
			t.Fatalf("%s changed the execution record: phase %s, version %d -> %d", stage, gotCheckpoint.Phase, checkpoint.Version, gotCheckpoint.Version)
		}
		if gotView != view {
			t.Fatalf("%s changed the execution view:\n%s\n%s", stage, view, gotView)
		}
	}

	done, err := f.Service.CompleteManually(ctx, f.IssueID, "  "+completionReason+"  ", issue.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if done.Status != working.Done || len(done.Completions) != 1 || done.Completions[0].Reason != completionReason || done.Completions[0].At == "" {
		t.Fatalf("completed issue = %s %+v", done.Status, done.Completions)
	}
	unchanged("manual completion")

	f.Restart(t)
	restored := boardIssue(t, f)
	if restored.Status != working.Done || len(restored.Completions) != 1 || restored.Completions[0] != done.Completions[0] {
		t.Fatalf("after restart = %s %+v", restored.Status, restored.Completions)
	}
	unchanged("restart")

	// Nothing runs or rewrites a Done issue until the Director reopens it.
	if _, err := f.Service.Start(ctx, issues.StartRequest{IssueID: f.IssueID}); err == nil {
		t.Fatal("started a manually completed issue")
	}
	if _, err := f.Service.Stop(f.IssueID); !errors.Is(err, erp.IssueInvalid) {
		t.Fatalf("stop on a Done issue: %v", err)
	}
	unchanged("refused actions")

	restored.Status = working.Todo
	reopened, err := f.Service.SaveIssue(ctx, restored)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if reopened.Status != working.Todo || len(reopened.Completions) != 1 {
		t.Fatalf("reopened = %s %+v", reopened.Status, reopened.Completions)
	}
}

func TestManualCompletionIsRefusedWithoutAReasonOrARecordedFailure(t *testing.T) {
	f := failedReview(t)
	ctx := context.Background()
	issue := boardIssue(t, f)
	for name, reason := range map[string]string{"empty": "", "blank": " \n\t ", "oversized": strings.Repeat("a", 2001)} {
		if _, err := f.Service.CompleteManually(ctx, f.IssueID, reason, issue.Revision); !errors.Is(err, erp.IssueCompletionReason) {
			t.Fatalf("%s reason: %v", name, err)
		}
	}
	if _, err := f.Service.CompleteManually(ctx, f.IssueID, completionReason, issue.Revision-1); !errors.Is(err, erp.Conflict) {
		t.Fatalf("stale revision: %v", err)
	}
	// The ordinary routes to Done keep their gates.
	forced := issue
	forced.Status = working.Done
	if _, err := f.Service.SaveIssue(ctx, forced); err == nil {
		t.Fatal("a board save moved a failed issue to Done")
	}
	if _, err := f.Service.Accept(ctx, f.IssueID, ""); !errors.Is(err, erp.IssueNotInReview) {
		t.Fatalf("accept a failed execution: %v", err)
	}
	if got := boardIssue(t, f); got.Status != working.InProgress || len(got.Completions) != 0 {
		t.Fatalf("refusals changed the issue: %s %+v", got.Status, got.Completions)
	}
	other := f.AddIssue(t, issue.Project, "OTHER")
	if _, err := f.Service.CompleteManually(ctx, other, completionReason, 1); !errors.Is(err, erp.IssueCompletionNotFailed) {
		t.Fatalf("never executed issue: %v", err)
	}
}

func TestManualCompletionIsRefusedWhileExecutionIsActiveOrNotFailed(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})
	ctx := context.Background()
	refused := func(stage string, want error) {
		t.Helper()
		before := boardIssue(t, f)
		if _, err := f.Service.CompleteManually(ctx, f.IssueID, completionReason, before.Revision); !errors.Is(err, want) {
			t.Fatalf("%s: %v", stage, err)
		}
		if got := boardIssue(t, f); got.Status != before.Status || len(got.Completions) != 0 {
			t.Fatalf("%s changed the issue: %s", stage, got.Status)
		}
	}

	started := make(chan agent.TurnSpec, 1)
	f.AssigneeAdapter().Queue(f.Hang(change, started))
	f.Start(t)
	<-started
	refused("active execution", erp.IssueRunning)
	if _, err := f.Service.Stop(f.IssueID); err != nil {
		t.Fatal(err)
	}
	f.Wait(t, issues.PhaseStopped)
	refused("stopped execution", erp.IssueCompletionNotFailed)

	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review("APPROVED", verification(), passingTests(agent.Codex)))
	f.Start(t)
	f.Wait(t, issues.PhaseInReview)
	refused("result in review", erp.IssueCompletionNotFailed)
}
