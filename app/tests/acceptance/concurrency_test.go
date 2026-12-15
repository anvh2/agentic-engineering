package acceptance_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

func TestE2E11ConcurrentExecutions(t *testing.T) {
	const issueCount = 4
	f := execfixture.New(t, execfixture.Options{
		Description: "Both files are updated.\nThe test command passes.",
		MCP:         true,
	})
	ctx := context.Background()
	ids := []int64{f.IssueID}
	for i := 1; i < issueCount; i++ {
		ids = append(ids, f.AddIssue(t, f.Project, "Concurrent"+string(rune('A'+i))))
	}
	change := map[string]string{"0/hello.txt": "after\n", "1/lib.txt": "v2\n"}
	report := execfixture.Passed("", "go test ./...")
	for range ids {
		f.AssigneeAdapter().Queue(f.Implement(change))
		f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, report, agentmock.CommandEvents(agent.Codex, 1, "go test ./...", true)))
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	started := map[int64]int{}
	attempts := append(slices.Clone(ids), ids[0])
	for _, id := range attempts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := f.Service.Start(ctx, executionapi.StartRequest{IssueID: id})
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				started[id]++
			case errors.Is(err, erp.IssueRunning) || errors.Is(err, erp.Conflict):
			default:
				t.Errorf("start %d: %v", id, err)
			}
		}()
	}
	wg.Wait()
	for _, id := range ids {
		if started[id] != 1 {
			t.Fatalf("issue %d accepted %d starts, want exactly 1", id, started[id])
		}
	}

	views := map[int64]executionapi.Execution{}
	deadline := time.Now().Add(90 * time.Second)
	for len(views) < len(ids) {
		for _, id := range ids {
			if _, done := views[id]; done {
				continue
			}
			view, err := f.Service.Get(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if !view.Active {
				views[id] = view
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("only %d of %d executions finished", len(views), len(ids))
		}
		time.Sleep(20 * time.Millisecond)
	}

	executions := map[int64]bool{}
	worktrees := map[string]bool{}
	turns := map[int64]bool{}
	for _, id := range ids {
		view := views[id]
		if view.Phase != models.ExecutionPhaseInReview || view.Metadata.Error != "" {
			t.Fatalf("issue %d ended in %s: %q", id, view.Phase, view.Metadata.Error)
		}
		purposes := make([]string, 0, len(view.Runs))
		for _, run := range view.Runs {
			purposes = append(purposes, string(run.Participant.Duty))
			if turns[run.ID] {
				t.Fatalf("turn %d belongs to two executions", run.ID)
			}
			turns[run.ID] = true
		}
		if !slices.Equal(purposes, []string{string(models.DutyAssignee), string(models.DutyReviewer)}) {
			t.Fatalf("issue %d runs = %v (a duplicate or missing run)", id, purposes)
		}
		if executions[view.ID] {
			t.Fatalf("execution %d is shared", view.ID)
		}
		executions[view.ID] = true
		for _, r := range view.Repositories {
			if worktrees[r.AssigneeDir] {
				t.Fatalf("worktree %s is shared by two executions", r.AssigneeDir)
			}
			worktrees[r.AssigneeDir] = true
			if r.Patch == "" || r.Checkout.SnapshotCommit == "" {
				t.Fatalf("issue %d lacks delivery evidence for %s", id, r.Name)
			}
		}
		reviews := f.Reviews(t, id)
		if len(reviews) != 1 || reviews[0].Verdict != models.ReviewVerdictApproved {
			t.Fatalf("issue %d reviews = %+v", id, reviews)
		}
		status, err := f.DB.Issue(ctx, id)
		if err != nil || status.Status != models.IssueStatusInReview {
			t.Fatalf("issue %d board status = %v %v", id, status.Status, err)
		}
	}
	if len(executions) != len(ids) || len(worktrees) != len(ids)*2 {
		t.Fatalf("executions=%d worktrees=%d", len(executions), len(worktrees))
	}

	f.Restart(t)
	for _, id := range ids {
		view, err := f.Service.Get(ctx, id)
		if err != nil || view.Phase != models.ExecutionPhaseInReview || len(view.Runs) != 2 || view.ID != views[id].ID {
			t.Fatalf("issue %d after restart: %v %+v", id, err, view)
		}
	}
}
