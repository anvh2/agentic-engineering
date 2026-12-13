package execution_test

import (
	"context"
	"errors"
	"os"
	"reflect"
	"testing"

	teamapi "github.com/anvh2/agentic-engineering/app/internal/service/team/api"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"
	"github.com/google/uuid"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"

	"github.com/anvh2/agentic-engineering/app/internal/store"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// Reassigning a failed issue to another agent keeps what the first agent did:
// its runs, their attribution and evidence, and their spend in the issue's
// total. A retry refuses the new agent, since it would continue the old native
// session; a fresh start gives the new agent its own session and worktree.
func TestReassignmentKeepsTheFirstAgentsHistoryAndSpend(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	ctx := context.Background()
	first := f.Assignee

	// The first agent implements and spends; the review fails natively.
	f.AssigneeAdapter().Queue(f.Implement(change, cumulativeUsage(agent.Claude, 100, 10, ptr(0.02))))
	f.ReviewerAdapter().QueueNativeError("provider unavailable")
	f.Start(t)
	failed := f.Wait(t, workflowapi.PhaseFailed)
	if len(failed.Runs) != 2 || failed.Runs[0].AgentID != first.ID {
		t.Fatalf("first attempt runs = %+v", failed.Runs)
	}
	for _, run := range failed.Runs {
		if _, err := os.Stat(run.EvidencePath); err != nil {
			t.Fatalf("evidence of %s: %v", run.TurnID, err)
		}
	}

	// The Director reassigns the issue to a second agent on the same harness.
	second := first
	second.ID, second.Name, second.Username = uuid.NewString(), "Second Dev", "dev2"
	if err := f.DB.SaveTeamAgents(ctx, []teamapi.Profile{second}); err != nil {
		t.Fatal(err)
	}
	issue, err := f.DB.WorkingIssue(ctx, f.IssueID)
	if err != nil {
		t.Fatal(err)
	}
	issue.Assignee = second.ID
	if _, err := f.Work.Save(ctx, issue); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Service.Start(ctx, workflowapi.StartRequest{IssueID: f.IssueID}); !errors.Is(err, erp.IssueRetryChanged) {
		t.Fatalf("retry with another agent: %v", err)
	}

	f.AssigneeAdapter().Queue(f.Implement(change, cumulativeUsage(agent.Claude, 200, 20, ptr(0.03))))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(agent.Codex)))
	if _, err := f.Service.Start(ctx, workflowapi.StartRequest{IssueID: f.IssueID, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	view := f.Wait(t, workflowapi.PhaseInReview)
	if view.ObjectiveID == failed.ObjectiveID || len(view.Runs) != 4 {
		t.Fatalf("objective %q, runs %+v", view.ObjectiveID, view.Runs)
	}
	if got := runIdentity(view.Runs[:2]); !reflect.DeepEqual(got, runIdentity(failed.Runs)) {
		t.Fatalf("the first attempt's runs changed:\n%v\n%v", runIdentity(failed.Runs), got)
	}
	if view.Runs[2].AgentID != second.ID || view.Runs[2].AgentName != second.Name || view.Runs[3].AgentID != f.Reviewer.ID {
		t.Fatalf("second attempt runs = %+v", view.Runs[2:])
	}

	for _, stage := range []string{"in review", "after restart"} {
		if stage == "after restart" {
			f.Restart(t)
		}
		// Each attempt's spend stays on its own agent, and the issue's total
		// counts the abandoned attempt.
		cost := map[string]float64{}
		for _, run := range f.View(t).Runs {
			for _, u := range run.Usage {
				if u.CostUSD != nil {
					cost[run.AgentID] += *u.CostUSD
				}
			}
		}
		if !near(cost[first.ID], 0.02) || !near(cost[second.ID], 0.03) {
			t.Fatalf("%s: spend by agent = %v", stage, cost)
		}
		var total int64
		for _, objective := range []string{failed.ObjectiveID, view.ObjectiveID} {
			spend, err := f.DB.ObjectiveSpend(ctx, objective)
			if err != nil {
				t.Fatal(err)
			}
			total += spend.CostMicroUSD
		}
		if total != 50_000 {
			t.Fatalf("%s: issue spend = %d micro-USD", stage, total)
		}
		activity, err := f.DB.TeamAgentActivity(ctx)
		if err != nil {
			t.Fatal(err)
		}
		turns := map[string]int{}
		for _, a := range activity {
			turns[a.AgentID] = a.Runs
		}
		if want := map[string]int{first.ID: 1, second.ID: 1, f.Reviewer.ID: 2}; !reflect.DeepEqual(turns, want) {
			t.Fatalf("%s: turns by agent = %v, want %v", stage, turns, want)
		}
	}
	// Both developers have history, so neither can be deleted.
	for _, id := range []string{first.ID, second.ID} {
		if err := f.DB.DeleteTeamAgent(ctx, id); err != store.ErrAgentReferenced {
			t.Fatalf("delete %s: %v", id, err)
		}
	}
	if _, err := f.Service.Accept(ctx, f.IssueID, "verified"); err != nil {
		t.Fatal(err)
	}
}

func near(a, b float64) bool { return a-b < 1e-9 && b-a < 1e-9 }
