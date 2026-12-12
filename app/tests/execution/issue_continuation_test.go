package execution_test

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"
	"github.com/google/uuid"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"

	teammodel "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

func gitDir(t *testing.T, worktree string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", worktree, "rev-parse", "--absolute-git-dir").Output()
	if err != nil {
		t.Fatalf("resolve git dir of %s: %v", worktree, err)
	}
	return strings.TrimSpace(string(out))
}

// failedContinuation reaches IN_REVIEW after one requested change, restarts the
// application, and lets a Director comment fail before any turn starts: a
// process that survived the previous application instance still holds the
// assignee worktree, so the workspace is genuinely busy.
func failedContinuation(t *testing.T) (reviewed, failed workflowapi.Execution) {
	t.Helper()
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: teammodel.HarnessClaude,
		ReviewerHarness: teammodel.HarnessClaude,
		Description:     testCriteria,
	})
	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "one\n"}))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictChangesRequested, ac1Failed, passingTests(agent.Claude)))
	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "two\n"}))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(agent.Claude)))
	f.Start(t)
	reviewed = f.Wait(t, workflowapi.PhaseInReview)
	f.Restart(t)
	survivor, err := agent.OpenLease(filepath.Join(gitDir(t, reviewed.Repositories[0].AssigneeDir), "agentic-engineering.lock"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = survivor.Close() })
	if _, err := f.Service.Comment(context.Background(), f.IssueID, uuid.NewString(), "@dev publish the change"); err != nil {
		t.Fatal(err)
	}
	return reviewed, f.Wait(t, workflowapi.PhaseFailed)
}

// #129: a continuation that fails before starting a turn keeps the rounds the
// execution already used, and the runs it already recorded.
func TestContinuationFailureBeforeAnyTurnKeepsReviewRounds(t *testing.T) {
	reviewed, failed := failedContinuation(t)
	if reviewed.ReviewRounds != 2 {
		t.Fatalf("setup: review rounds = %d", reviewed.ReviewRounds)
	}
	if failed.ReviewRounds != reviewed.ReviewRounds || len(failed.Runs) != len(reviewed.Runs) {
		t.Fatalf("rounds %d -> %d, runs %d -> %d", reviewed.ReviewRounds, failed.ReviewRounds, len(reviewed.Runs), len(failed.Runs))
	}
	last := summaries(failed)
	if len(last) == 0 || !strings.Contains(last[len(last)-1], "Review rounds: 2 of 3") {
		t.Fatalf("the failure summary must keep the round count: %q", last)
	}
}

// #130: the failure summary names the approval, not the earlier request for
// changes that the approval superseded. The history stays in the reviews.
func TestFailureSummaryDoesNotPresentSupersededFindingsAsCurrent(t *testing.T) {
	reviewed, failed := failedContinuation(t)
	last := summaries(failed)
	text := last[len(last)-1]
	if strings.Contains(text, "Unresolved findings") || strings.Contains(text, "lib.txt still holds the old version") {
		t.Fatalf("a superseded finding was presented as current: %q", text)
	}
	if !strings.Contains(text, reviewed.ApprovedReview) || len(failed.Reviews) != len(reviewed.Reviews) {
		t.Fatalf("the approval or the review history is missing: %q (%d reviews)", text, len(failed.Reviews))
	}
}

// A run does not keep its worktree leases: while the execution waits for the
// Director nothing holds them, and a continuation takes them again.
func TestAnExecutionInReviewHoldsNoWorktreeLease(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: teammodel.HarnessClaude,
		ReviewerHarness: teammodel.HarnessClaude,
		Description:     testCriteria,
	})
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(agent.Claude)))
	f.Start(t)
	reviewed := f.Wait(t, workflowapi.PhaseInReview)
	lease, err := agent.OpenLease(filepath.Join(gitDir(t, reviewed.Repositories[0].AssigneeDir), "agentic-engineering.lock"))
	if err != nil {
		t.Fatalf("an execution in review still holds its worktree: %v", err)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	f.AssigneeAdapter().Queue(f.Reply("answer"))
	if _, err := f.Service.Comment(context.Background(), f.IssueID, uuid.NewString(), "@dev explain the change"); err != nil {
		t.Fatal(err)
	}
	if view := f.Wait(t, workflowapi.PhaseInReview); view.Error != "" || len(view.Runs) != len(reviewed.Runs)+1 {
		t.Fatalf("continuation: error=%q runs=%d", view.Error, len(view.Runs))
	}
}
