package execution_test

import (
	"context"
	"errors"
	"os"
	"reflect"
	"testing"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/store"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

func TestReassignmentKeepsTheFirstAgentsHistoryAndSpend(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	ctx := context.Background()
	first := f.Assignee

	f.AssigneeAdapter().Queue(f.Implement(change, cumulativeUsage(agent.Claude, 100, 10, ptr(0.02))))
	f.ReviewerAdapter().QueueNativeError("provider unavailable")
	f.Start(t)
	failed := f.Wait(t, models.ExecutionPhaseFailed)
	if len(failed.Runs) != 2 || failed.Runs[0].Participant.AgentID != first.ID {
		t.Fatalf("first attempt runs = %+v", failed.Runs)
	}
	for _, run := range failed.Runs {
		if _, err := os.Stat(run.Metadata.LogPath); err != nil {
			t.Fatalf("evidence of turn %d: %v", run.ID, err)
		}
	}

	second := first
	second.ID, second.Name, second.Username = 0, "Second Dev", "dev2"
	secondID, err := f.DB.SaveAgent(ctx, second)
	second.ID = secondID
	if err != nil {
		t.Fatal(err)
	}
	issue, err := f.DB.Issue(ctx, f.IssueID)
	if err != nil {
		t.Fatal(err)
	}
	issue.AssigneeID = &second.ID
	if _, err := f.Work.Save(ctx, issue.Issue); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Service.Start(ctx, executionapi.StartRequest{IssueID: f.IssueID}); !errors.Is(err, erp.IssueRetryChanged) {
		t.Fatalf("retry with another agent: %v", err)
	}

	f.AssigneeAdapter().Queue(f.Implement(change, cumulativeUsage(agent.Claude, 200, 20, ptr(0.03))))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
	if _, err := f.Service.Start(ctx, executionapi.StartRequest{IssueID: f.IssueID, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	view := f.Wait(t, models.ExecutionPhaseInReview)
	if view.ID == failed.ID || len(view.Runs) != 4 {
		t.Fatalf("execution %d, runs %+v", view.ID, view.Runs)
	}
	if got := runIdentity(view.Runs[:2]); !reflect.DeepEqual(got, runIdentity(failed.Runs)) {
		t.Fatalf("the first attempt's runs changed:\n%v\n%v", runIdentity(failed.Runs), got)
	}
	if view.Runs[2].Participant.AgentID != second.ID || view.Runs[2].Participant.Metadata.AgentName != second.Name || view.Runs[3].Participant.AgentID != f.Reviewer.ID {
		t.Fatalf("second attempt runs = %+v", view.Runs[2:])
	}

	for _, stage := range []string{"in review", "after restart"} {
		if stage == "after restart" {
			f.Restart(t)
		}
		cost := map[int64]int64{}
		for _, run := range f.View(t).Runs {
			for _, u := range run.Usage {
				if u.CostMicroUSD != nil {
					cost[run.Participant.AgentID] += *u.CostMicroUSD
				}
			}
		}
		if cost[first.ID] != 20_000 || cost[second.ID] != 30_000 {
			t.Fatalf("%s: spend by agent = %v", stage, cost)
		}
		var total int64
		for _, executionID := range []int64{failed.ID, view.ID} {
			spend, err := f.DB.ExecutionSpend(ctx, executionID)
			if err != nil {
				t.Fatal(err)
			}
			total += spend.CostMicroUSD
		}
		if total != 50_000 {
			t.Fatalf("%s: issue spend = %d micro-USD", stage, total)
		}
		activity, err := f.DB.AgentActivity(ctx)
		if err != nil {
			t.Fatal(err)
		}
		turns := map[int64]int{}
		for _, a := range activity {
			turns[a.AgentID] = a.Runs
		}
		if want := map[int64]int{first.ID: 1, second.ID: 1, f.Reviewer.ID: 2}; !reflect.DeepEqual(turns, want) {
			t.Fatalf("%s: turns by agent = %v, want %v", stage, turns, want)
		}
	}
	for _, id := range []int64{first.ID, second.ID} {
		if err := f.DB.DeleteAgent(ctx, id); !errors.Is(err, store.ErrAgentReferenced) {
			t.Fatalf("delete %d: %v", id, err)
		}
	}
	if _, err := f.Service.Accept(ctx, f.IssueID, "verified"); err != nil {
		t.Fatal(err)
	}
}
