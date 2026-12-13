package execution_test

import (
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

func TestRequestAndToolEventsAreEmittedBeforeTheTurnEnds(t *testing.T) {
	sink := &batchSink{}
	recorder, err := tracing.New(sink, tracing.Config{})
	if err != nil {
		t.Fatal(err)
	}
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: models.HarnessClaude,
		ReviewerHarness: models.HarnessCodex,
		Description:     testCriteria,
		Tracer:          recorder,
	})
	turn := f.Implement(change)
	turn.Observe = claudeTurn("Grep", 2_000, [4]int64{5, 0, 30_000, 20}, [4]int64{5, 30_000, 500, 30}, [4]int64{5, 30_500, 400, 10})
	f.AssigneeAdapter().Queue(turn)
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests("CODEX")))
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseInReview)
	if err := recorder.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}

	sink.mu.Lock()
	defer sink.mu.Unlock()
	var turnEnded time.Time
	events := map[string]int{}
	for _, batch := range sink.batches {
		for _, o := range batch.SpanOutcomes {
			if o.Attributes["request_granularity"] == "REQUEST" {
				turnEnded = o.EndedAt
			}
		}
	}
	for _, batch := range sink.batches {
		for _, e := range batch.Events {
			switch e.Name {
			case "model.request", "tool.start", "tool.call":
				events[e.Name]++
				if e.OccurredAt.After(turnEnded) {
					t.Errorf("%s was emitted after the turn ended", e.Name)
				}
			}
		}
	}
	if events["model.request"] != 3 || events["tool.start"] != 1 || events["tool.call"] != 1 {
		t.Fatalf("events = %v", events)
	}
}
