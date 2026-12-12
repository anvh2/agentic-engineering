package execution_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

type settlementFailureStore struct {
	workflow.Runtime
	fail *atomic.Bool
}

func (s settlementFailureStore) SettleObjective(ctx context.Context, id string) error {
	if s.fail.Load() {
		return errors.New("injected settlement failure")
	}
	return s.Runtime.SettleObjective(ctx, id)
}

func approvedRun(t *testing.T, f *execfixture.Fixture) workflowapi.Execution {
	t.Helper()
	f.AssigneeAdapter().Queue(f.Implement(change, cumulativeUsage(agent.Claude, 100, 10, ptr(0.02))))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	return f.Wait(t, workflowapi.PhaseInReview)
}

// A resumable execution keeps its objective and native sessions: a stopped,
// failed or approved-and-waiting execution continues them on a retry or a
// Director comment. Only an accepted objective or a fresh start ends them.
func TestResumableExecutionsKeepTheirSessions(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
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
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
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
	if listed := f.View(t); len(listed.Runs) != len(view.Runs) || listed.Phase != workflowapi.PhaseAccepted {
		t.Fatalf("history changed: %d runs, phase %s", len(listed.Runs), listed.Phase)
	}
}

// An objective an earlier version left ACTIVE after Accept is settled by recovery.
func TestRecoverySettlesAnAcceptedObjectiveLeftActive(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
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
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	exhaustRetries(t, f)
	before := f.View(t)
	stopped := f.ObjectiveLifecycle(t, before.ObjectiveID)
	if stopped.Status != "ACTIVE" || stopped.Sessions["CLOSED"] != 0 {
		t.Fatalf("a failed execution keeps its objective until it is replaced: %+v", stopped)
	}
	f.AssigneeAdapter().Queue(f.Implement(change, cumulativeUsage(agent.Claude, 100, 10, ptr(0.02))))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(agent.Codex)))
	if _, err := f.Service.Start(context.Background(), workflowapi.StartRequest{IssueID: f.IssueID, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	view := f.Wait(t, workflowapi.PhaseInReview)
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
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	started := make(chan agent.TurnSpec, 1)
	f.AssigneeAdapter().Queue(f.Hang(map[string]string{"0/hello.txt": "partial\n"}, started))
	f.Start(t)
	<-started
	view := f.View(t)
	if err := f.Core.SettleObjective(context.Background(), view.ObjectiveID); !errors.Is(err, erp.Conflict) {
		t.Fatalf("settle while running = %v, want a conflict", err)
	}
	if got := f.ObjectiveLifecycle(t, view.ObjectiveID); got.Status != "ACTIVE" {
		t.Fatalf("status = %+v", got)
	}
	if _, err := f.Service.Stop(f.IssueID); err != nil {
		t.Fatal(err)
	}
	f.Wait(t, workflowapi.PhaseStopped)
}

// Acceptance and settlement are one transaction: a separate settle path that
// fails cannot leave an accepted objective open.
func TestAcceptSettlesTheObjectiveInTheSameTransaction(t *testing.T) {
	var fail atomic.Bool
	f := execfixture.New(t, execfixture.Options{
		Description: testCriteria,
		Runtime: func(s workflow.Runtime) workflow.Runtime {
			return settlementFailureStore{Runtime: s, fail: &fail}
		},
	})
	view := approvedRun(t, f)
	fail.Store(true)
	accepted, err := f.Service.Accept(context.Background(), f.IssueID, "")
	if err != nil || accepted.Phase != workflowapi.PhaseAccepted || accepted.SettlementPending {
		t.Fatalf("accept: phase=%s pending=%v err=%v", accepted.Phase, accepted.SettlementPending, err)
	}
	if got := f.ObjectiveLifecycle(t, view.ObjectiveID); got.Status != "DONE" || got.Sessions["CLOSED"] != 2 || got.Sessions["ACTIVE"] != 0 {
		t.Fatalf("accepted objective: %+v", got)
	}
	f.Restart(t)
	if recovered := f.View(t); recovered.SettlementPending || recovered.Phase != workflowapi.PhaseAccepted {
		t.Fatalf("after a restart: %+v", recovered)
	}
}

func TestFreshStartRefusesUnsettledOldObjective(t *testing.T) {
	var fail atomic.Bool
	f := execfixture.New(t, execfixture.Options{
		Description: testCriteria,
		Runtime: func(s workflow.Runtime) workflow.Runtime {
			return settlementFailureStore{Runtime: s, fail: &fail}
		},
	})
	exhaustRetries(t, f)
	before := f.View(t)
	fail.Store(true)
	if _, err := f.Service.Start(context.Background(), workflowapi.StartRequest{IssueID: f.IssueID, Fresh: true}); err == nil {
		t.Fatal("fresh start succeeded without closing the old objective")
	}
	if got := f.View(t); got.Attempt != before.Attempt || got.ObjectiveID != before.ObjectiveID {
		t.Fatalf("fresh start changed execution despite failed settlement: %+v", got)
	}
	if got := f.ObjectiveLifecycle(t, before.ObjectiveID); got.Status != "ACTIVE" {
		t.Fatalf("old objective after refused fresh start: %+v", got)
	}
	fail.Store(false)
	f.AssigneeAdapter().Queue(f.Implement(change, cumulativeUsage(agent.Claude, 100, 10, ptr(0.02))))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(agent.Codex)))
	if _, err := f.Service.Start(context.Background(), workflowapi.StartRequest{IssueID: f.IssueID, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	f.Wait(t, workflowapi.PhaseInReview)
	if got := f.ObjectiveLifecycle(t, before.ObjectiveID); got.Status != "CANCELLED" {
		t.Fatalf("old objective was not cancelled: %+v", got)
	}
}

func TestAcceptedRecoveryKeepsHistoricalSettlementPendingUntilReplayed(t *testing.T) {
	var fail atomic.Bool
	f := execfixture.New(t, execfixture.Options{
		Description: testCriteria,
		Runtime: func(s workflow.Runtime) workflow.Runtime {
			return settlementFailureStore{Runtime: s, fail: &fail}
		},
	})
	exhaustRetries(t, f)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(agent.Codex)))
	if _, err := f.Service.Start(context.Background(), workflowapi.StartRequest{IssueID: f.IssueID, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	f.Wait(t, workflowapi.PhaseInReview)
	if _, err := f.Service.Accept(context.Background(), f.IssueID, ""); err != nil {
		t.Fatal(err)
	}
	fail.Store(true)
	f.Restart(t)
	if view := f.View(t); !view.SettlementPending || view.Phase != workflowapi.PhaseAccepted {
		t.Fatalf("historical reconciliation failure was hidden: %+v", view)
	}
	if _, err := f.Service.Accept(context.Background(), f.IssueID, ""); !errors.Is(err, erp.IssueSettlementPending) {
		t.Fatalf("repeated Accept cleared an unsettled historical obligation: %v", err)
	}
	fail.Store(false)
	if view, err := f.Service.Accept(context.Background(), f.IssueID, ""); err != nil || view.SettlementPending {
		t.Fatalf("repeated Accept did not reconcile the full history: pending=%v err=%v", view.SettlementPending, err)
	}
}
