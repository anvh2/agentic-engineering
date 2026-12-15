//go:build duckdbintegration

package execution_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

func TestRequestToolCompactionAndEffortEvidencePersistInDuckDB(t *testing.T) {
	store, closeStore := openTraceStore(t, filepath.Join(t.TempDir(), "observability.duckdb"))
	defer closeStore()
	recorder, err := tracing.New(store, tracing.Config{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = recorder.Close(context.Background()) }()
	fixtureOptions := execfixture.Options{
		AssigneeHarness: models.HarnessClaude,
		ReviewerHarness: models.HarnessCodex,
		AssigneeEffort:  "high",
		ReviewerEffort:  "xhigh",
		Description:     testCriteria,
		Tracer:          recorder,
	}
	f := execfixture.New(t, fixtureOptions)
	implement := f.Implement(change)
	stream := claudeTurn("Read", 40_000, [4]int64{5, 0, 30_000, 20}, [4]int64{5, 30_000, 500, 30})
	implement.Observe = func(ctx context.Context, spec agent.TurnSpec) ([]agent.Event, error) {
		events, err := stream(ctx, spec)
		if err != nil {
			return nil, err
		}
		compaction, _ := json.Marshal(map[string]any{"type": "system", "subtype": "compact_boundary",
			"compact_metadata": map[string]any{"trigger": "auto", "pre_tokens": 150_000}})
		replay := events[0]
		replay.Seq = len(events) + 2
		return append(events, agent.Event{Seq: len(events) + 1, Type: "system", Raw: compaction}, replay), nil
	}
	review := f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex))
	review.Observe = func(context.Context, agent.TurnSpec) ([]agent.Event, error) {
		return []agent.Event{{Type: "effort.observed", Raw: json.RawMessage(`{"effort":"xhigh"}`)}}, nil
	}
	f.AssigneeAdapter().Queue(implement)
	f.ReviewerAdapter().Queue(review)
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseInReview)
	if err := recorder.Flush(t.Context()); err != nil {
		t.Fatalf("telemetry persistence: %v (%s)", err, recorder.Stats().LastError)
	}
	traces, err := store.ListTraces(t.Context(), f.IssueID, 10)
	if err != nil || len(traces) != 1 {
		t.Fatalf("traces: %v %d", err, len(traces))
	}
	detail, err := store.GetTrace(t.Context(), traces[0].Trace.AttemptID)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, e := range detail.Events {
		counts[e.Name]++
		if e.Name == "effort.effective" && (e.Attributes["effective_effort"] != "xhigh" || e.Attributes["check"] != agent.ModelMatch) {
			t.Fatalf("Codex effort evidence: %v", e.Attributes)
		}
	}
	if counts["model.request"] != 2 || counts["tool.start"] != 1 || counts["tool.call"] != 1 ||
		counts["context.compacted"] != 1 || counts["effort.effective"] != 1 || counts["effort.requested"] != 2 {
		t.Fatalf("persisted evidence: %v", counts)
	}
	// Effort is recorded as events on each turn's own span, not as span attributes.
	effort := map[string]map[string]map[string]string{}
	for _, e := range detail.Events {
		if e.Name == "effort.requested" || e.Name == "effort.effective" {
			if effort[e.SpanUID] == nil {
				effort[e.SpanUID] = map[string]map[string]string{}
			}
			effort[e.SpanUID][e.Name] = e.Attributes
		}
	}
	var claudeTurnSeen, codexTurnSeen bool
	for _, span := range detail.Spans {
		if span.Name != "agent.turn" {
			continue
		}
		a, requested, effective := span.Attributes, effort[span.UID]["effort.requested"], effort[span.UID]["effort.effective"]
		switch a["harness"] {
		case string(models.HarnessClaude):
			claudeTurnSeen = requested["requested_effort"] == "high" && requested["effective_effort"] == "UNAVAILABLE" &&
				effective == nil && a["native_compactions"] == "1" && a["requests_observed"] == "2" &&
				a["native_id_dedup"] == agent.DedupExact
		case string(models.HarnessCodex):
			codexTurnSeen = requested["requested_effort"] == "xhigh" &&
				effective["effective_effort"] == "xhigh" && effective["check"] == agent.ModelMatch
		}
	}
	if !claudeTurnSeen || !codexTurnSeen {
		t.Fatalf("turn evidence missing: claude=%v codex=%v", claudeTurnSeen, codexTurnSeen)
	}
}
