package execution_test

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
	"github.com/google/uuid"
)

func gitDir(t *testing.T, worktree string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", worktree, "rev-parse", "--absolute-git-dir").Output()
	if err != nil {
		t.Fatalf("resolve git dir of %s: %v", worktree, err)
	}
	return strings.TrimSpace(string(out))
}

func failedContinuation(t *testing.T) (f *execfixture.Fixture, reviewed, failed executionapi.Execution) {
	t.Helper()
	f = execfixture.New(t, execfixture.Options{
		AssigneeHarness: models.HarnessClaude,
		ReviewerHarness: models.HarnessClaude,
		Description:     testCriteria,
	})
	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "one\n"}))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, ac1Failed, passingTests(agent.Claude)))
	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "two\n"}))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Claude)))
	f.Start(t)
	reviewed = f.Wait(t, models.ExecutionPhaseInReview)
	f.Restart(t)
	survivor, err := agent.OpenLease(filepath.Join(gitDir(t, reviewed.Repositories[0].AssigneeDir), "agentic-engineering.lock"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = survivor.Close() })
	if _, err := f.Service.Comment(context.Background(), f.IssueID, uuid.NewString(), "@dev publish the change"); err != nil {
		t.Fatal(err)
	}
	return f, reviewed, f.Wait(t, models.ExecutionPhaseFailed)
}

func TestContinuationFailureBeforeAnyTurnKeepsReviewRounds(t *testing.T) {
	f, reviewed, failed := failedContinuation(t)
	if reviewed.Metadata.ReviewRounds != 2 {
		t.Fatalf("setup: review rounds = %d", reviewed.Metadata.ReviewRounds)
	}
	if failed.Metadata.ReviewRounds != reviewed.Metadata.ReviewRounds || len(failed.Runs) != len(reviewed.Runs) {
		t.Fatalf("rounds %d -> %d, runs %d -> %d", reviewed.Metadata.ReviewRounds, failed.Metadata.ReviewRounds, len(reviewed.Runs), len(failed.Runs))
	}
	last := summaries(t, f, failed.IssueID)
	if len(last) == 0 || !strings.Contains(last[len(last)-1], "Review rounds: 2 of 3") {
		t.Fatalf("the failure summary must keep the round count: %q", last)
	}
}

func TestFailureSummaryDoesNotPresentSupersededFindingsAsCurrent(t *testing.T) {
	f, reviewed, failed := failedContinuation(t)
	last := summaries(t, f, failed.IssueID)
	text := last[len(last)-1]
	if strings.Contains(text, "Unresolved findings") || strings.Contains(text, "lib.txt still holds the old version") {
		t.Fatalf("a superseded finding was presented as current: %q", text)
	}
	if !strings.Contains(text, reviewed.Metadata.ApprovedReview) || len(f.Reviews(t, failed.IssueID)) == 0 {
		t.Fatalf("the approval or the review history is missing: %q (%d reviews)", text, len(f.Reviews(t, failed.IssueID)))
	}
}

func TestAnExecutionInReviewHoldsNoWorktreeLease(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: models.HarnessClaude,
		ReviewerHarness: models.HarnessClaude,
		Description:     testCriteria,
	})
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Claude)))
	f.Start(t)
	reviewed := f.Wait(t, models.ExecutionPhaseInReview)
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
	if view := f.Wait(t, models.ExecutionPhaseInReview); view.Metadata.Error != "" || len(view.Runs) != len(reviewed.Runs)+1 {
		t.Fatalf("continuation: error=%q runs=%d", view.Metadata.Error, len(view.Runs))
	}
}
