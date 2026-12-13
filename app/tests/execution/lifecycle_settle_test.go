package execution_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow"
	"github.com/anvh2/agentic-engineering/app/internal/store"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

type settlementFailureStore struct {
	workflow.Store
	fail *atomic.Bool
}

func (s settlementFailureStore) CloseSessions(ctx context.Context, executionID int64) error {
	if s.fail.Load() {
		return errors.New("injected settlement failure")
	}
	return s.Store.CloseSessions(ctx, executionID)
}

func approvedRun(t *testing.T, f *execfixture.Fixture) executionapi.Execution {
	t.Helper()
	f.AssigneeAdapter().Queue(f.Implement(change, cumulativeUsage(agent.Claude, 100, 10, ptr(0.02))))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	return f.Wait(t, models.ExecutionPhaseInReview)
}

func TestResumableExecutionsKeepTheirSessions(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	view := approvedRun(t, f)
	waiting := f.Lifecycle(t, view.ID)
	if waiting.Status != "ACTIVE" || waiting.Sessions["ACTIVE"] != 2 || waiting.Sessions["CLOSED"] != 0 {
		t.Fatalf("an execution waiting for the Director: %+v", waiting)
	}
	f.Restart(t)
	if got := f.Lifecycle(t, view.ID); got.Status != "ACTIVE" || got.Sessions["ACTIVE"] != 2 {
		t.Fatalf("recovery must not settle a resumable execution: %+v", got)
	}
}

func TestAcceptSettlesTheObjectiveAndKeepsItsEvidence(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	view := approvedRun(t, f)
	before := f.Lifecycle(t, view.ID)
	if _, err := f.Service.Accept(context.Background(), f.IssueID, ""); err != nil {
		t.Fatal(err)
	}
	after := f.Lifecycle(t, view.ID)
	if after.Status != "DONE" || after.Sessions["ACTIVE"] != 0 || after.Sessions["CLOSED"] != 2 || after.Turns != before.Turns {
		t.Fatalf("after Accept: %+v, was %+v", after, before)
	}
	if _, err := f.Service.Accept(context.Background(), f.IssueID, ""); err != nil {
		t.Fatal(err)
	}
	f.Restart(t)
	if again := f.Lifecycle(t, view.ID); again.Status != "DONE" || again.Sessions["CLOSED"] != 2 {
		t.Fatalf("after restart: %+v", again)
	}
	if listed := f.View(t); len(listed.Runs) != len(view.Runs) || listed.Phase != models.ExecutionPhaseAccepted {
		t.Fatalf("history changed: %d runs, phase %s", len(listed.Runs), listed.Phase)
	}
}

func TestRecoverySettlesAnAcceptedObjectiveLeftActive(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	view := approvedRun(t, f)
	if _, err := f.Service.Accept(context.Background(), f.IssueID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := f.SQL(t).Exec(`UPDATE execution_sessions SET status = 'ACTIVE', closed_at = NULL
		WHERE participant_id IN (SELECT id FROM execution_participants WHERE execution_id = ?)`, view.ID); err != nil {
		t.Fatal(err)
	}
	if got := f.Lifecycle(t, view.ID); got.Status != "DONE" || got.Sessions["ACTIVE"] != 2 {
		t.Fatalf("setup: %+v", got)
	}
	f.Restart(t)
	if got := f.Lifecycle(t, view.ID); got.Status != "DONE" || got.Sessions["ACTIVE"] != 0 {
		t.Fatalf("recovery left the accepted objective open: %+v", got)
	}
}

func TestFreshStartCancelsTheAbandonedObjective(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	exhaustRetries(t, f)
	before := f.View(t)
	stopped := f.Lifecycle(t, before.ID)
	if stopped.Status != "ACTIVE" || stopped.Sessions["CLOSED"] != 0 {
		t.Fatalf("a failed execution keeps its objective until it is replaced: %+v", stopped)
	}
	f.AssigneeAdapter().Queue(f.Implement(change, cumulativeUsage(agent.Claude, 100, 10, ptr(0.02))))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
	if _, err := f.Service.Start(context.Background(), executionapi.StartRequest{IssueID: f.IssueID, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	view := f.Wait(t, models.ExecutionPhaseInReview)
	old := f.Lifecycle(t, before.ID)
	if old.Status != "CANCELLED" || old.Sessions["ACTIVE"] != 0 || old.Turns != stopped.Turns {
		t.Fatalf("abandoned objective: %+v, was %+v", old, stopped)
	}
	if current := f.Lifecycle(t, view.ID); current.Status != "ACTIVE" || current.Sessions["ACTIVE"] != 2 {
		t.Fatalf("new objective: %+v", current)
	}
}

func TestSettleRefusesARunningTurn(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	started := make(chan agent.TurnSpec, 1)
	f.AssigneeAdapter().Queue(f.Hang(map[string]string{"0/hello.txt": "partial\n"}, started))
	f.Start(t)
	<-started
	view := f.View(t)
	if err := f.DB.CloseSessions(context.Background(), view.ID); !errors.Is(err, store.ErrStale) {
		t.Fatalf("settle while running = %v, want a conflict", err)
	}
	if got := f.Lifecycle(t, view.ID); got.Status != "ACTIVE" {
		t.Fatalf("status = %+v", got)
	}
	if _, err := f.Service.Stop(context.Background(), f.IssueID); err != nil {
		t.Fatal(err)
	}
	f.Wait(t, models.ExecutionPhaseStopped)
}

func TestAFailedSettlementStaysPendingUntilItSucceeds(t *testing.T) {
	var fail atomic.Bool
	f := execfixture.New(t, execfixture.Options{
		Description: testCriteria,
		Records: func(next workflow.Store) workflow.Store {
			return settlementFailureStore{Store: next, fail: &fail}
		},
	})
	view := approvedRun(t, f)
	fail.Store(true)
	accepted, err := f.Service.Accept(context.Background(), f.IssueID, "")
	if !errors.Is(err, erp.IssueSettlementPending) || accepted.Phase != models.ExecutionPhaseAccepted || !accepted.Metadata.SettlementPending {
		t.Fatalf("accept: phase=%s pending=%v err=%v", accepted.Phase, accepted.Metadata.SettlementPending, err)
	}
	f.Restart(t)
	if recovered := f.View(t); !recovered.Metadata.SettlementPending || recovered.Phase != models.ExecutionPhaseAccepted {
		t.Fatalf("the failure was hidden by a restart: %+v", recovered)
	}
	fail.Store(false)
	settled, err := f.Service.Accept(context.Background(), f.IssueID, "")
	if err != nil || settled.Metadata.SettlementPending {
		t.Fatalf("repeated Accept: pending=%v err=%v", settled.Metadata.SettlementPending, err)
	}
	if got := f.Lifecycle(t, view.ID); got.Status != "DONE" || got.Sessions["CLOSED"] != 2 || got.Sessions["ACTIVE"] != 0 {
		t.Fatalf("accepted execution: %+v", got)
	}
}
