package execution_test

import (
	"testing"
	"time"

	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"

	teammodel "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// Request and tool events are recorded for every request and tool of a turn:
// a start and a completed call for the tool, one event per request. That they
// are emitted while the turn runs, not after it, is proved at the unit level.
func TestRequestAndToolEventsAreEmittedBeforeTheTurnEnds(t *testing.T) {
	sink := &batchSink{}
	recorder, err := tracing.New(sink, tracing.Config{})
	if err != nil {
		t.Fatal(err)
	}
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: teammodel.HarnessClaude,
		ReviewerHarness: teammodel.HarnessCodex,
		Description:     testCriteria,
		Tracer:          recorder,
	})
	turn := f.Implement(change)
	turn.Observe = claudeTurn("Grep", 2_000, [4]int64{5, 0, 30_000, 20}, [4]int64{5, 30_000, 500, 30}, [4]int64{5, 30_500, 400, 10})
	f.AssigneeAdapter().Queue(turn)
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests("CODEX")))
	f.Start(t)
	f.Wait(t, workflowapi.PhaseInReview)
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
