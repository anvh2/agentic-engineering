package execution_test

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	teammodel "github.com/anvh2/agentic-engineering/app/internal/models/team"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
	"github.com/anvh2/agentic-engineering/app/internal/service/issues"
	"github.com/anvh2/agentic-engineering/app/internal/service/team"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// retainingFixture runs Claude for both roles through a persistent transport
// whose processes keep the worktree leases they inherited, as AEP-07 attempt 16
// did, and releases whatever is still held when the test ends.
func retainingFixture(t *testing.T) (*execfixture.Fixture, *survivingSpy) {
	t.Helper()
	spy := &survivingSpy{}
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: team.HarnessClaude, ReviewerHarness: team.HarnessClaude, Description: testCriteria,
		Persistent: func(inner collaboration.Adapter) collaboration.Adapter { spy.inner = inner; return spy },
	})
	f.SetSettings(t, teammodel.DesktopSettings{Currency: teammodel.CurrencyUSD, PersistentSessions: teammodel.PersistentSessionsOn})
	t.Cleanup(func() {
		spy.mu2.Lock()
		ids := make([]string, 0, len(spy.held))
		for id := range spy.held {
			ids = append(ids, id)
		}
		spy.mu2.Unlock()
		for _, id := range ids {
			spy.Evict(id)
		}
	})
	return f, spy
}

func gitDir(t *testing.T, worktree string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", worktree, "rev-parse", "--absolute-git-dir").Output()
	if err != nil {
		t.Fatalf("resolve git dir of %s: %v", worktree, err)
	}
	return strings.TrimSpace(string(out))
}

// #128: after IN_REVIEW the idle persistent processes of the execution still
// hold the worktree leases. Two Director continuations in a row must reuse
// them: neither fails as a foreign owner, and no process is evicted for it.
func TestRepeatedDirectorContinuationsReuseRetainedPersistentProcesses(t *testing.T) {
	ctx := context.Background()
	f, spy := retainingFixture(t)
	approve(f)
	f.Start(t)
	reviewed := f.Wait(t, issues.PhaseInReview)
	if spy.holding() == 0 {
		t.Fatal("the fixture must leave persistent processes holding the worktree leases")
	}
	held := spy.holding()

	for i, body := range []string{"@dev explain the change", "@dev explain it once more"} {
		f.AssigneeAdapter().Queue(f.Reply("answer " + body))
		if _, err := f.Service.Comment(ctx, f.IssueID, uuid.NewString(), body); err != nil {
			t.Fatalf("continuation %d: %v", i+1, err)
		}
		view := f.Wait(t, issues.PhaseInReview)
		if view.Error != "" || view.ApprovedReview != reviewed.ApprovedReview || len(view.Runs) != len(reviewed.Runs)+i+1 {
			t.Fatalf("continuation %d: error=%q runs=%d approved=%q", i+1, view.Error, len(view.Runs), view.ApprovedReview)
		}
	}
	if len(spy.evicted) != 0 || spy.holding() != held {
		t.Fatalf("a continuation must not trade away process reuse: evicted %v, holding %d of %d", spy.evicted, spy.holding(), held)
	}
}

// #128: reusing the execution's own leases never opens the workspace to anyone
// else. While it waits for the Director, a foreign owner is still refused;
// once the Director stops it, the processes and the leases are gone.
func TestRetainedLeasesStillRefuseAForeignOwnerAndEndWithTheExecution(t *testing.T) {
	f, spy := retainingFixture(t)
	approve(f)
	f.Start(t)
	view := f.Wait(t, issues.PhaseInReview)
	lock := filepath.Join(gitDir(t, view.Repositories[0].AssigneeDir), "agentic-engineering.lock")

	if foreign, err := agent.OpenLease(lock); err == nil {
		_ = foreign.Close()
		t.Fatal("a foreign owner acquired the workspace of an execution that is in review")
	}
	if _, err := f.Service.Stop(f.IssueID); err != nil {
		t.Fatal(err)
	}
	if spy.holding() != 0 {
		t.Fatalf("stop left %d processes holding the worktrees", spy.holding())
	}
	lease, err := agent.OpenLease(lock)
	if err != nil {
		t.Fatalf("the stopped execution still holds its lease: %v", err)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
}

// failedContinuation reaches IN_REVIEW after one requested change, restarts the
// application while the native processes survive, and lets a Director comment
// fail before any turn starts: the surviving processes belong to the previous
// application instance, so the workspace is genuinely busy.
func failedContinuation(t *testing.T) (reviewed, failed issues.Execution) {
	t.Helper()
	f, _ := retainingFixture(t)
	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "one\n"}))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictChangesRequested, ac1Failed, passingTests(agent.Claude)))
	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "two\n"}))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, verification(), passingTests(agent.Claude)))
	f.Start(t)
	reviewed = f.Wait(t, issues.PhaseInReview)
	f.Restart(t)
	if _, err := f.Service.Comment(context.Background(), f.IssueID, uuid.NewString(), "@dev publish the change"); err != nil {
		t.Fatal(err)
	}
	return reviewed, f.Wait(t, issues.PhaseFailed)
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
