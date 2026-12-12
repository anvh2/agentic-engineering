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

	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"

	team "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

func codexNative(kind string, body map[string]any) agent.Event {
	body["type"] = kind
	raw, _ := json.Marshal(body)
	return agent.Event{Type: kind, Raw: raw}
}

// A Codex review turn's requests and tools persist in the real trace store with
// the store's attribute allowlist, the trace stays open while the Director
// reviews, and an acceptance after a restart still finalizes it.
func TestCodexRequestsPersistAndAcceptanceFinalizesTheTraceInDuckDB(t *testing.T) {
	store, closeStore := openTraceStore(t, filepath.Join(t.TempDir(), "observability.duckdb"))
	defer closeStore()
	recorder, err := tracing.New(store, tracing.Config{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = recorder.Close(context.Background()) }()
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: team.HarnessClaude,
		ReviewerHarness: team.HarnessCodex,
		Description:     testCriteria,
		Tracer:          recorder,
	})
	review := f.Review(collmodel.VerdictApproved, verification(), passingTests(agent.Codex))
	review.Observe = func(context.Context, agent.TurnSpec) ([]agent.Event, error) {
		item := map[string]any{"id": "cmd-1", "type": "command_execution", "command": "git diff --check", "aggregated_output": "", "exit_code": 0}
		return []agent.Event{
			codexNative("item.started", map[string]any{"item": item}),
			codexNative("item.completed", map[string]any{"item": item}),
			codexNative("request.observed", map[string]any{"id": "t#1", "ordinal": 1, "model": "gpt-5.6-luna", "input": 1000, "cached": 400, "output": 50, "reasoning": 10, "reconciled": true}),
			codexNative("request.observed", map[string]any{"id": "t#2", "ordinal": 2, "model": "gpt-5.6-luna", "input": 1300, "cached": 1000, "output": 20, "reasoning": 5, "reconciled": true}),
			codexNative("request.observed", map[string]any{"id": "t#1", "ordinal": 1, "model": "gpt-5.6-luna", "input": 1000, "cached": 400, "output": 50, "reasoning": 10, "reconciled": true}),
		}, nil
	}
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(review)
	f.Start(t)
	view := f.Wait(t, workflowapi.PhaseInReview)
	var observed *int
	for _, run := range view.Runs {
		if run.Harness == team.HarnessCodex {
			observed = run.Context.NativeRequests
		}
	}
	if observed == nil || *observed != 2 {
		t.Fatalf("agent log observed requests = %v, want 2", observed)
	}
	if err := recorder.Flush(t.Context()); err != nil {
		t.Fatalf("telemetry persistence: %v (%s)", err, recorder.Stats().LastError)
	}
	traces, err := store.ListTraces(t.Context(), f.IssueID, 10)
	if err != nil || len(traces) != 1 {
		t.Fatalf("traces: %v %d", err, len(traces))
	}
	if traces[0].Finalized {
		t.Fatal("the trace of an execution waiting for the Director must stay open")
	}
	detail, err := store.GetTrace(t.Context(), traces[0].Trace.ExecutionUID, view.Attempt)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	var reconciled int
	for _, e := range detail.Events {
		counts[e.Name]++
		if e.Name == "model.request" && e.Attributes["reconciled"] == "true" && e.Attributes["reasoning_tokens"] != "" {
			reconciled++
		}
	}
	if counts["model.request"] != 2 || reconciled != 2 || counts["tool.start"] != 1 || counts["tool.call"] != 1 {
		t.Fatalf("persisted Codex evidence: %v, reconciled %d", counts, reconciled)
	}
	var granular bool
	for _, span := range detail.Spans {
		granular = granular || span.Attributes["request_granularity"] == "REQUEST" && span.Attributes["requests_observed"] == "2"
	}
	if !granular {
		t.Fatal("the Codex turn does not report request granularity")
	}

	f.Restart(t)
	if _, err := f.Service.Accept(t.Context(), f.IssueID, ""); err != nil {
		t.Fatal(err)
	}
	if err := recorder.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	traces, err = store.ListTraces(t.Context(), f.IssueID, 10)
	if err != nil || len(traces) != 1 || !traces[0].Finalized || traces[0].Trace.Status != observability.TraceStatusSucceeded {
		t.Fatalf("after Accept: %v %+v", err, traces)
	}
}
