package execution_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	issues "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow"
	wfmodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// failingCheckpoints fails every execution checkpoint write while armed.
type failingCheckpoints struct {
	store.Executions
	armed *atomic.Bool
}

func (f failingCheckpoints) SaveExecution(ctx context.Context, record wfmodel.ExecutionCheckpoint) error {
	if f.armed.Load() {
		return errors.New("injected checkpoint failure")
	}
	return f.Executions.SaveExecution(ctx, record)
}

// failingSettlement fails the settlement of an objective while armed.
type failingSettlement struct {
	issues.Store
	armed *atomic.Bool
}

func (f failingSettlement) SettleObjective(ctx context.Context, id string) error {
	if f.armed.Load() {
		return errors.New("injected settlement failure")
	}
	return f.Store.SettleObjective(ctx, id)
}

// A Start fresh abandons the previous objective and its native sessions. If the
// replacement cannot be persisted, the Director's request failed, so nothing may
// have been abandoned: the stopped execution stays retryable on its own
// objective and native session. (Start settled the old objective as cancelled
// before the new execution was persisted.)
func TestFreshStartThatCannotBePersistedAbandonsNothing(t *testing.T) {
	var armed atomic.Bool
	f := execfixture.New(t, execfixture.Options{
		Description: testCriteria,
		Durable: func(next store.Executions) store.Executions {
			return failingCheckpoints{Executions: next, armed: &armed}
		},
	})
	started := make(chan agent.TurnSpec, 1)
	f.AssigneeAdapter().Queue(f.Hang(map[string]string{"0/hello.txt": "partial\n"}, started))
	f.Start(t)
	first := <-started
	if _, err := f.Service.Stop(f.IssueID); err != nil {
		t.Fatal(err)
	}
	stopped := f.Wait(t, issues.PhaseStopped)

	armed.Store(true)
	_, err := f.Service.Start(context.Background(), issues.StartRequest{IssueID: f.IssueID, Fresh: true})
	armed.Store(false)
	if err == nil {
		t.Fatal("a fresh start whose checkpoint cannot be written must fail")
	}
	if view := f.View(t); view.Phase != issues.PhaseStopped || view.ObjectiveID != stopped.ObjectiveID {
		t.Fatalf("the failed fresh start changed the execution: %s on %s, want stopped on %s", view.Phase, view.ObjectiveID, stopped.ObjectiveID)
	}

	// The same stopped execution is still retryable and resumes its own session.
	f.AssigneeAdapter().Queue(f.Implement(change, cumulativeUsage(agent.Claude, 100, 10, ptr(0.02))))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(agent.Codex)))
	if _, err := f.Service.Start(context.Background(), issues.StartRequest{IssueID: f.IssueID}); err != nil {
		t.Fatalf("retry after the failed fresh start: %v", err)
	}
	view := f.Wait(t, issues.PhaseInReview)
	if view.ObjectiveID != stopped.ObjectiveID {
		t.Fatalf("retry moved to objective %s, want %s", view.ObjectiveID, stopped.ObjectiveID)
	}
	if retried := f.AssigneeAdapter().Specs()[1]; retried.NativeSessionID != first.NativeSessionID && retried.SessionID != first.SessionID {
		t.Fatalf("retry did not continue the stopped session: %+v", retried)
	}
}

// The same request whose old objective cannot be settled: the replacement was
// already durable, so the previous checkpoint is restored and the stopped
// execution is retryable, and a later retry of the same issue still succeeds.
func TestFreshStartThatCannotSettleItsPredecessorRestoresIt(t *testing.T) {
	var armed atomic.Bool
	f := execfixture.New(t, execfixture.Options{
		Description: testCriteria,
		Store:       func(next issues.Store) issues.Store { return failingSettlement{Store: next, armed: &armed} },
	})
	started := make(chan agent.TurnSpec, 1)
	f.AssigneeAdapter().Queue(f.Hang(map[string]string{"0/hello.txt": "partial\n"}, started))
	f.Start(t)
	<-started
	if _, err := f.Service.Stop(f.IssueID); err != nil {
		t.Fatal(err)
	}
	stopped := f.Wait(t, issues.PhaseStopped)

	armed.Store(true)
	_, err := f.Service.Start(context.Background(), issues.StartRequest{IssueID: f.IssueID, Fresh: true})
	armed.Store(false)
	if err == nil {
		t.Fatal("a fresh start that cannot settle its predecessor must fail")
	}
	if view := f.View(t); view.Phase != issues.PhaseStopped || view.ObjectiveID != stopped.ObjectiveID {
		t.Fatalf("the failed fresh start changed the execution: %s on %s, want stopped on %s", view.Phase, view.ObjectiveID, stopped.ObjectiveID)
	}
	// The durable record is the one a restart would recover: it must describe
	// the stopped execution again, not the replacement that never ran.
	records, err := f.DB.LoadExecutions(context.Background())
	if err != nil || len(records) != 1 {
		t.Fatalf("durable executions: %d, %v", len(records), err)
	}
	if records[0].Phase != string(issues.PhaseStopped) || records[0].ObjectiveID != stopped.ObjectiveID {
		t.Fatalf("durable record is %s on %s, want %s on %s", records[0].Phase, records[0].ObjectiveID, issues.PhaseStopped, stopped.ObjectiveID)
	}
	f.AssigneeAdapter().Queue(f.Implement(change, cumulativeUsage(agent.Claude, 100, 10, ptr(0.02))))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(agent.Codex)))
	if _, err := f.Service.Start(context.Background(), issues.StartRequest{IssueID: f.IssueID}); err != nil {
		t.Fatalf("retry after the failed fresh start: %v", err)
	}
	if view := f.Wait(t, issues.PhaseInReview); view.ObjectiveID != stopped.ObjectiveID {
		t.Fatalf("retry moved to objective %s, want %s", view.ObjectiveID, stopped.ObjectiveID)
	}
}
