package acceptance_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"
	"github.com/google/uuid"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"

	workmodel "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// E2E-11 Concurrent engineering execution.
// Goal: several issues run at once with independent identity, workspaces,
// messages and usage; a duplicate Start does not add a run.
// Data: four issues on one project and one Developer/Reviewer pair, the real
// MCP endpoint, two repositories each.
func TestE2E11ConcurrentExecutions(t *testing.T) {
	const issueCount = 4
	f := execfixture.New(t, execfixture.Options{
		Description: "Both files are updated.\nThe test command passes.",
		MCP:         true,
	})
	ctx := context.Background()
	original, err := f.DB.WorkingIssue(ctx, f.IssueID)
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{f.IssueID}
	for i := 1; i < issueCount; i++ {
		extra := original
		extra.ID, extra.Revision = uuid.NewString(), 0
		extra.IssueKey = original.IssueKey + string(rune('A'+i))
		extra.Title = "Concurrent issue " + extra.IssueKey
		if err := f.DB.SaveWorkingIssue(ctx, extra); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, extra.ID)
	}
	change := map[string]string{"0/hello.txt": "after\n", "1/lib.txt": "v2\n"}
	report := execfixture.Passed("", "go test ./...")
	for range ids {
		f.AssigneeAdapter().Queue(f.Implement(change))
		f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, report, agentmock.CommandEvents(agent.Codex, 1, "go test ./...", true)))
	}

	// Every issue starts concurrently; the first issue is started twice at the
	// same moment. Exactly one Start per issue may win, and the duplicate must
	// be refused rather than launch a second run.
	var wg sync.WaitGroup
	var mu sync.Mutex
	started := map[string]int{}
	attempts := append(slices.Clone(ids), ids[0])
	for _, id := range attempts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := f.Service.Start(ctx, workflowapi.StartRequest{IssueID: id})
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				started[id]++
			case errors.Is(err, erp.IssueRunning) || errors.Is(err, erp.Conflict):
			default:
				t.Errorf("start %s: %v", id, err)
			}
		}()
	}
	wg.Wait()
	for _, id := range ids {
		if started[id] != 1 {
			t.Fatalf("issue %s accepted %d starts, want exactly 1", id, started[id])
		}
	}

	views := map[string]workflowapi.Execution{}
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

	objectives := map[string]bool{}
	worktrees := map[string]bool{}
	turns := map[string]bool{}
	for _, id := range ids {
		view := views[id]
		if view.Phase != workflowapi.PhaseInReview || view.Error != "" {
			t.Fatalf("issue %s ended in %s: %q", id, view.Phase, view.Error)
		}
		purposes := make([]string, 0, len(view.Runs))
		for _, run := range view.Runs {
			purposes = append(purposes, run.Purpose)
			if turns[run.TurnID] {
				t.Fatalf("turn %s belongs to two executions", run.TurnID)
			}
			turns[run.TurnID] = true
		}
		if !slices.Equal(purposes, []string{"implement", "review"}) {
			t.Fatalf("issue %s runs = %v (a duplicate or missing run)", id, purposes)
		}
		if objectives[view.ObjectiveID] {
			t.Fatalf("objective %s is shared", view.ObjectiveID)
		}
		objectives[view.ObjectiveID] = true
		for _, r := range view.Repositories {
			if worktrees[r.AssigneeDir] {
				t.Fatalf("worktree %s is shared by two executions", r.AssigneeDir)
			}
			worktrees[r.AssigneeDir] = true
			if r.Patch == "" || r.SnapshotCommit == "" {
				t.Fatalf("issue %s lacks delivery evidence for %s", id, r.Name)
			}
		}
		if len(view.Reviews) != 1 || view.Reviews[0].Verdict != collmodel.VerdictApproved {
			t.Fatalf("issue %s reviews = %+v", id, view.Reviews)
		}
		status, err := f.DB.WorkingIssue(ctx, id)
		if err != nil || status.Status != workmodel.InReview {
			t.Fatalf("issue %s board status = %v %v", id, status.Status, err)
		}
	}
	if len(objectives) != len(ids) || len(worktrees) != len(ids)*2 {
		t.Fatalf("objectives=%d worktrees=%d", len(objectives), len(worktrees))
	}

	// Independent results survive a restart without mixing.
	f.Restart(t)
	for _, id := range ids {
		view, err := f.Service.Get(ctx, id)
		if err != nil || view.Phase != workflowapi.PhaseInReview || len(view.Runs) != 2 || view.ObjectiveID != views[id].ObjectiveID {
			t.Fatalf("issue %s after restart: %v %+v", id, err, view)
		}
	}
}
