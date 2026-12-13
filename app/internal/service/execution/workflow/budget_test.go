package workflow

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	observabilityapi "github.com/anvh2/agentic-engineering/app/internal/service/observability/api"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	configuration "github.com/anvh2/agentic-engineering/app/internal/service/configuration/model"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/budget"
	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"
)

type unavailableSpendStore struct{ Runtime }

func (unavailableSpendStore) ObjectiveSpend(context.Context, string) (observabilityapi.SpendTotals, error) {
	return observabilityapi.SpendTotals{}, errors.New("sqlite unavailable")
}

func TestHardBudgetStopsWhenSpendPersistenceCannotBeRead(t *testing.T) {
	s := &Service{
		runtime: unavailableSpendStore{},
		settings: func(context.Context) (configuration.DesktopSettings, error) {
			return configuration.DesktopSettings{
				BudgetCents:       100,
				BudgetEnforcement: configuration.BudgetEnforcementHard,
			}, nil
		},
	}
	e := &execution{}
	e.view.ObjectiveID = "objective"
	if _, err := s.budgetGate(t.Context(), e, nil, nil, "claude"); !errors.Is(err, erp.IssueBudgetUnverifiable) {
		t.Fatalf("unreadable persisted spend must stop HARD before a turn: %v", err)
	}
	if len(e.view.Activity) != 1 || e.view.Activity[0].Kind != "budget" {
		t.Fatalf("the failure decision must remain visible: %+v", e.view.Activity)
	}
}

type heldSink struct {
	release chan struct{}
	mu      sync.Mutex
	budgets int
}

func (s *heldSink) Ingest(_ context.Context, batch observability.Batch) error {
	<-s.release
	s.mu.Lock()
	defer s.mu.Unlock()
	s.budgets += len(batch.Budgets)
	return nil
}

// A decision is recorded once, but when the recorder refused its snapshot the
// next occurrence of the same decision must submit it.
func TestRecurringBudgetDecisionResubmitsARefusedSnapshot(t *testing.T) {
	sink := &heldSink{release: make(chan struct{})}
	release := sync.OnceFunc(func() { close(sink.release) })
	recorder, err := tracing.New(sink, tracing.Config{QueueSize: 1, BatchRows: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { release(); _ = recorder.Close(context.Background()) })
	attemptInfo := tracing.AttemptInfo{
		ProjectUID:   "p",
		IssueUID:     "i",
		ExecutionUID: "e",
		Attempt:      1,
		Name:         "Run",
	}
	trace := recorder.Begin(attemptInfo)
	for deadline := time.Now().Add(5 * time.Second); recorder.Stats().Queued != 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the writer did not take the first fragment")
		}
	}
	trace.Configuration("filler", nil)

	service, e := &Service{}, &execution{view: workflowapi.Execution{Attempt: 1}}
	decide := func() {
		service.recordBudgetDecision(e, trace, nil, configuration.DesktopSettings{BudgetCents: 100}, budget.Spend{}, 1_000_000,
			budget.Verdict{Decision: budget.DecisionExceeded}, observability.CoverageStatusUnavailable)
	}
	decide()
	if dropped := recorder.Stats().Dropped; dropped != 1 {
		t.Fatalf("setup: dropped = %d, want the budget snapshot refused", dropped)
	}
	release()
	for range 3 {
		_ = recorder.Flush(t.Context()) // drains the queue; the first reports the refusal
		decide()
	}
	_ = recorder.Flush(t.Context())
	sink.mu.Lock()
	defer sink.mu.Unlock()
	if sink.budgets != 1 {
		t.Fatalf("budget snapshots = %d, want 1", sink.budgets)
	}
	if len(e.view.Activity) != 1 {
		t.Fatalf("activity entries = %d, want the decision recorded once", len(e.view.Activity))
	}
}
