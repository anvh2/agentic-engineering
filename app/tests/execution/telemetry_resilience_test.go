package execution_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// brokenStore is an analytical store that rejects every write.
type brokenStore struct{ calls atomic.Int64 }

func (b *brokenStore) Ingest(context.Context, observability.Batch) error {
	b.calls.Add(1)
	return errors.New("observability store unavailable")
}

// Round 7: optional observability failing must never change a business outcome.
func TestRound7ExecutionSurvivesATelemetryStoreThatRejectsEverything(t *testing.T) {
	store := &brokenStore{}
	recorder, err := tracing.New(store, tracing.Config{Retries: -1, FlushInterval: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = recorder.Close(context.Background()) })
	f, run := runScenario(t, "round1-simple", execfixture.Options{Description: testCriteria, Tracer: recorder}, workflowapi.PhaseInReview)
	requireNoViolations(t, run)
	var incomplete *tracing.IncompleteError
	if err := recorder.Flush(t.Context()); !errors.As(err, &incomplete) || incomplete.Failed == 0 {
		t.Fatalf("flush must not claim persistence when every write failed: %v", err)
	}
	s := recorder.Stats()
	if s.Persisted != 0 || s.Pending != 0 || s.Failed == 0 || store.calls.Load() == 0 {
		t.Fatalf("losses must be counted, not hidden: %+v", s)
	}
	view := f.View(t)
	if len(view.Runs) != 2 || view.Phase != workflowapi.PhaseInReview {
		t.Fatalf("the business execution must be unaffected: %d runs, phase %s", len(view.Runs), view.Phase)
	}
	if _, err := f.Service.Accept(context.Background(), f.IssueID, "verified"); err != nil {
		t.Fatalf("the Director can still accept: %v", err)
	}
}

func TestRound7FullQueueDropsTelemetryNotTheExecution(t *testing.T) {
	gate := make(chan struct{})
	store := &gatedStore{gate: gate}
	recorder, err := tracing.New(store, tracing.Config{QueueSize: 1, Retries: -1, FlushInterval: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		close(gate)
		_ = recorder.Close(context.Background())
	})
	_, run := runScenario(t, "round1-simple", execfixture.Options{Description: testCriteria, Tracer: recorder}, workflowapi.PhaseInReview)
	requireNoViolations(t, run)
	if s := recorder.Stats(); s.Dropped == 0 {
		t.Fatalf("backpressure must drop telemetry rather than block the workflow: %+v", s)
	}
}

type gatedStore struct{ gate chan struct{} }

func (g *gatedStore) Ingest(ctx context.Context, _ observability.Batch) error {
	select {
	case <-g.gate:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
