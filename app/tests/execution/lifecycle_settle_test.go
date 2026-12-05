package execution_test

import (
	"context"
	"errors"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
	"github.com/anvh2/agentic-engineering/app/internal/service/issues"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

func approvedRun(t *testing.T, f *execfixture.Fixture) issues.Execution {
	t.Helper()
	f.AssigneeAdapter().Queue(f.Implement(change, cumulativeUsage(agent.Claude, 100, 10, ptr(0.02))))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	return f.Wait(t, issues.PhaseInReview)
}

// A resumable execution keeps its objective and native sessions: a stopped,
// failed or approved-and-waiting execution continues them on a retry or a
// Director comment. Only an accepted objective or a fresh start ends them.
func TestResumableExecutionsKeepTheirSessions(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})
	view := approvedRun(t, f)
	waiting := f.ObjectiveLifecycle(t, view.ObjectiveID)
	if waiting.Status != "ACTIVE" || waiting.Sessions["ACTIVE"] != 2 || waiting.Sessions["CLOSED"] != 0 {
		t.Fatalf("an execution waiting for the Director: %+v", waiting)
	}
	f.Restart(t)
	if got := f.ObjectiveLifecycle(t, view.ObjectiveID); got.Status != "ACTIVE" || got.Sessions["ACTIVE"] != 2 {
		t.Fatalf("recovery must not settle a resumable execution: %+v", got)
	}
}

func TestAcceptSettlesTheObjectiveAndKeepsItsEvidence(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})
	view := approvedRun(t, f)
	before := f.ObjectiveLifecycle(t, view.ObjectiveID)
	if _, err := f.Service.Accept(context.Background(), f.IssueID, ""); err != nil {
		t.Fatal(err)
	}
	after := f.ObjectiveLifecycle(t, view.ObjectiveID)
	if after.Status != "DONE" || after.Sessions["ACTIVE"] != 0 || after.Sessions["CLOSED"] != 2 || after.Turns != before.Turns {
		t.Fatalf("after Accept: %+v, was %+v", after, before)
	}
	// Settling again, by a repeated Accept or by recovery, changes nothing.
	if _, err := f.Service.Accept(context.Background(), f.IssueID, ""); err != nil {
		t.Fatal(err)
	}
	f.Restart(t)
	if again := f.ObjectiveLifecycle(t, view.ObjectiveID); again.Status != "DONE" || again.Sessions["CLOSED"] != 2 {
		t.Fatalf("after restart: %+v", again)
	}
	if listed := f.View(t); len(listed.Runs) != len(view.Runs) || listed.Phase != issues.PhaseAccepted {
		t.Fatalf("history changed: %d runs, phase %s", len(listed.Runs), listed.Phase)
	}
}

// An objective an earlier version left ACTIVE after Accept is settled by recovery.
func TestRecoverySettlesAnAcceptedObjectiveLeftActive(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})
	view := approvedRun(t, f)
	if _, err := f.Service.Accept(context.Background(), f.IssueID, ""); err != nil {
		t.Fatal(err)
	}
	f.ReopenObjective(t, view.ObjectiveID)
	if got := f.ObjectiveLifecycle(t, view.ObjectiveID); got.Status != "ACTIVE" || got.Sessions["ACTIVE"] != 2 {
		t.Fatalf("setup: %+v", got)
	}
	f.Restart(t)
	if got := f.ObjectiveLifecycle(t, view.ObjectiveID); got.Status != "DONE" || got.Sessions["ACTIVE"] != 0 {
		t.Fatalf("recovery left the accepted objective open: %+v", got)
	}
}

func TestFreshStartCancelsTheAbandonedObjective(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})
	exhaustRetries(t, f)
	before := f.View(t)
	stopped := f.ObjectiveLifecycle(t, before.ObjectiveID)
	if stopped.Status != "ACTIVE" || stopped.Sessions["CLOSED"] != 0 {
		t.Fatalf("a failed execution keeps its objective until it is replaced: %+v", stopped)
	}
	f.AssigneeAdapter().Queue(f.Implement(change, cumulativeUsage(agent.Claude, 100, 10, ptr(0.02))))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, verification(), passingTests(agent.Codex)))
	if _, err := f.Service.Start(context.Background(), issues.StartRequest{IssueID: f.IssueID, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	view := f.Wait(t, issues.PhaseInReview)
	old := f.ObjectiveLifecycle(t, before.ObjectiveID)
	if old.Status != "CANCELLED" || old.Sessions["ACTIVE"] != 0 || old.Turns != stopped.Turns {
		t.Fatalf("abandoned objective: %+v, was %+v", old, stopped)
	}
	if current := f.ObjectiveLifecycle(t, view.ObjectiveID); current.Status != "ACTIVE" || current.Sessions["ACTIVE"] != 2 {
		t.Fatalf("new objective: %+v", current)
	}
}

// An objective with a running turn is not settled: its process still holds the session.
func TestSettleRefusesARunningTurn(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})
	started := make(chan agent.TurnSpec, 1)
	f.AssigneeAdapter().Queue(f.Hang(map[string]string{"0/hello.txt": "partial\n"}, started))
	f.Start(t)
	<-started
	view := f.View(t)
	if err := f.Core.SettleObjective(context.Background(), view.ObjectiveID, core.ObjectiveDone); !errors.Is(err, erp.Conflict) {
		t.Fatalf("settle while running = %v, want a conflict", err)
	}
	if got := f.ObjectiveLifecycle(t, view.ObjectiveID); got.Status != "ACTIVE" {
		t.Fatalf("status = %+v", got)
	}
	if err := f.Core.SettleObjective(context.Background(), view.ObjectiveID, "ACTIVE"); !errors.Is(err, erp.InvalidArgument) {
		t.Fatalf("an invalid status = %v", err)
	}
	if _, err := f.Service.Stop(f.IssueID); err != nil {
		t.Fatal(err)
	}
	f.Wait(t, issues.PhaseStopped)
}
