package execution_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

type failingStore struct {
	workflow.Store
	armed *atomic.Bool
}

func (f failingStore) StartExecution(ctx context.Context, execution models.Execution, attempt models.ExecutionAttempt, cancelActive bool) (models.Execution, models.ExecutionAttempt, error) {
	if f.armed.Load() {
		return execution, attempt, errors.New("injected checkpoint failure")
	}
	return f.Store.StartExecution(ctx, execution, attempt, cancelActive)
}

func TestFreshStartThatCannotBePersistedAbandonsNothing(t *testing.T) {
	var armed atomic.Bool
	f := execfixture.New(t, execfixture.Options{
		Description: testCriteria,
		Records: func(next workflow.Store) workflow.Store {
			return failingStore{Store: next, armed: &armed}
		},
	})
	started := make(chan agent.TurnSpec, 1)
	f.AssigneeAdapter().Queue(f.Hang(map[string]string{"0/hello.txt": "partial\n"}, started))
	f.Start(t)
	first := <-started
	if _, err := f.Service.Stop(context.Background(), f.IssueID); err != nil {
		t.Fatal(err)
	}
	stopped := f.Wait(t, models.ExecutionPhaseStopped)

	armed.Store(true)
	_, err := f.Service.Start(context.Background(), executionapi.StartRequest{IssueID: f.IssueID, Fresh: true})
	armed.Store(false)
	if err == nil {
		t.Fatal("a fresh start whose checkpoint cannot be written must fail")
	}
	if view := f.View(t); view.Phase != models.ExecutionPhaseStopped || view.ID != stopped.ID {
		t.Fatalf("the failed fresh start changed the execution: %s on %d, want stopped on %d", view.Phase, view.ID, stopped.ID)
	}

	f.AssigneeAdapter().Queue(f.Implement(change, cumulativeUsage(agent.Claude, 100, 10, ptr(0.02))))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
	if _, err := f.Service.Start(context.Background(), executionapi.StartRequest{IssueID: f.IssueID}); err != nil {
		t.Fatalf("retry after the failed fresh start: %v", err)
	}
	view := f.Wait(t, models.ExecutionPhaseInReview)
	if view.ID != stopped.ID {
		t.Fatalf("retry moved to objective %d, want %d", view.ID, stopped.ID)
	}
	if retried := f.AssigneeAdapter().Specs()[1]; retried.NativeSessionID != first.NativeSessionID && retried.SessionID != first.SessionID {
		t.Fatalf("retry did not continue the stopped session: %+v", retried)
	}
}
