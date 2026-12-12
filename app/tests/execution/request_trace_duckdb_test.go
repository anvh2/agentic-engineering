//go:build duckdbintegration

package execution_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"

	team "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// Request, tool, compaction and effort evidence must survive the real trace
// store, not only an in-memory sink: the store's attribute allowlist rejects
// any key it does not know, and a rejected fragment is lost telemetry.
func TestRequestToolCompactionAndEffortEvidencePersistInDuckDB(t *testing.T) {
	store, closeStore := openTraceStore(t, filepath.Join(t.TempDir(), "observability.duckdb"))
	defer closeStore()
	recorder, err := tracing.New(store, tracing.Config{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = recorder.Close(context.Background()) }()
	fixtureOptions := execfixture.Options{
		AssigneeHarness: team.HarnessClaude,
		ReviewerHarness: team.HarnessCodex,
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
		replay := events[0] // the first request delivered again, late
		replay.Seq = len(events) + 2
		return append(events, agent.Event{Seq: len(events) + 1, Type: "system", Raw: compaction}, replay), nil
	}
	review := f.Review(collmodel.VerdictApproved, verification(), passingTests(agent.Codex))
	review.Observe = func(context.Context, agent.TurnSpec) ([]agent.Event, error) {
		return []agent.Event{{Type: "effort.observed", Raw: json.RawMessage(`{"effort":"xhigh"}`)}}, nil
	}
	f.AssigneeAdapter().Queue(implement)
	f.ReviewerAdapter().Queue(review)
	f.Start(t)
	f.Wait(t, workflowapi.PhaseInReview)
	if err := recorder.Flush(t.Context()); err != nil {
		t.Fatalf("telemetry persistence: %v (%s)", err, recorder.Stats().LastError)
	}
	traces, err := store.ListTraces(t.Context(), f.IssueID, 10)
	if err != nil || len(traces) != 1 {
		t.Fatalf("traces: %v %d", err, len(traces))
	}
	detail, err := store.GetTrace(t.Context(), traces[0].Trace.ExecutionUID, 1)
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
	var claudeTurnSeen, codexTurnSeen bool
	for _, span := range detail.Spans {
		a := span.Attributes
		switch {
		case a["requested_effort"] == "high":
			claudeTurnSeen = a["effective_effort"] == "UNAVAILABLE" && a["effort_check"] == agent.ModelUnavailable &&
				a["native_compactions"] == "1" && a["requests_observed"] == "2" && a["native_id_dedup"] == agent.DedupExact
		case a["requested_effort"] == "xhigh":
			codexTurnSeen = a["effective_effort"] == "xhigh" && a["effort_check"] == agent.ModelMatch
		}
	}
	if !claudeTurnSeen || !codexTurnSeen {
		t.Fatalf("turn identity attributes missing: claude=%v codex=%v", claudeTurnSeen, codexTurnSeen)
	}
}
