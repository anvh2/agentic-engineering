//go:build duckdbintegration

package execution_test

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/anvh2/agentic-engineering/app/api/observability"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"
	"github.com/anvh2/agentic-engineering/app/internal/store/duckdb"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

func openTraceStore(t *testing.T, path string) (*duckdb.Store, func()) {
	t.Helper()
	ctx := t.Context()
	db, err := duckdb.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := duckdb.ApplyMigrations(ctx, db); err != nil {
		t.Fatal(err)
	}
	store, err := duckdb.New(db)
	if err != nil {
		t.Fatal(err)
	}
	return store, func() { _ = db.Close() }
}

func TestExecutionTraceThroughTheRealOrchestrationInDuckDB(t *testing.T) {
	path := filepath.Join(t.TempDir(), "observability.duckdb")
	store, closeStore := openTraceStore(t, path)
	recorder, err := tracing.New(store, tracing.Config{})
	if err != nil {
		t.Fatal(err)
	}
	f := execfixture.New(t, execfixture.Options{Description: testCriteria, Tracer: recorder})
	assignee, reviewer := execfixture.KindOf(f.Harnesses.AssigneeHarness), execfixture.KindOf(f.Harnesses.ReviewerHarness)
	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "draft\n"}, cumulativeUsage(assignee, 100, 10, ptr(0.01))))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested,
		`[{"id":"AC-1","status":"FAILED","evidence":"lib.txt is unchanged"},{"id":"AC-2","status":"UNVERIFIED","evidence":""}]`,
		nil, cumulativeUsage(reviewer, 40, 4, nil)))
	f.AssigneeAdapter().Queue(f.Implement(change, cumulativeUsage(assignee, 250, 30, ptr(0.03))))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(reviewer), cumulativeUsage(reviewer, 90, 9, nil)))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseInReview)
	if _, err := f.Service.Accept(context.Background(), f.IssueID, "verified"); err != nil {
		t.Fatal(err)
	}
	if err := recorder.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	if s := recorder.Stats(); s.Dropped != 0 || s.Failed != 0 || s.Persisted == 0 {
		t.Fatalf("telemetry lost: %+v", s)
	}

	traces, err := store.ListTraces(t.Context(), f.IssueID, 10)
	if err != nil || len(traces) != 1 {
		t.Fatalf("traces: %v %+v", err, traces)
	}
	summary := traces[0]
	if !summary.Finalized || summary.Trace.Status != observability.TraceStatusSucceeded || summary.Trace.AttemptNumber != 1 {
		t.Fatalf("accepted attempt must be finalized as succeeded: %+v", summary)
	}
	detail, err := store.GetTrace(t.Context(), summary.Trace.AttemptID)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]int{}
	byUID := map[string]observability.Span{}
	for _, span := range detail.Spans {
		kinds[span.Kind]++
		byUID[span.UID] = span
		if span.ParentUID != "" && byUID[span.ParentUID].UID == "" {
			t.Fatalf("span %s precedes its parent", span.Name)
		}
		if span.Status == observability.SpanStatusRunning {
			t.Fatalf("every span of a finished attempt must be finalized: %+v", span)
		}
	}
	// Delivery runs in its own service after acceptance and is not part of the execution trace.
	for kind, want := range map[string]int{"EXECUTION": 1, "RUN": 1, "PREPARATION": 1, "CONTEXT": 3, "PREFLIGHT": 1,
		"AGENT": 4, "REVIEW": 2, "REVISION": 1, "IMPLEMENTATION": 1, "DELIVERY": 0, "MODEL": 4} {
		if kinds[kind] != want {
			t.Errorf("span kind %s = %d, want %d (all: %v)", kind, kinds[kind], want, kinds)
		}
	}
	turns, agents := 0, map[string]bool{}
	for _, span := range detail.Spans {
		if span.Name == "agent.turn" {
			turns++
			agents[span.Attributes["agent"]] = true
		}
	}
	if turns != 4 || len(agents) != 2 || len(detail.Context) == 0 {
		t.Fatalf("evidence incomplete: turns=%d agents=%d context=%d", turns, len(agents), len(detail.Context))
	}
	// Every turn records the launch Antra applied; the evidence survives the
	// store's metadata validation with the fingerprint's parts intact.
	launches := 0
	for _, event := range detail.Events {
		if event.Name != "launch.effective" {
			continue
		}
		launches++
		if event.Attributes["launch_fingerprint"] == "" || event.Attributes["isolation"] == "" {
			t.Errorf("launch.effective lacks its evidence: %+v", event.Attributes)
		}
	}
	if launches != turns {
		t.Fatalf("launch.effective events = %d, want one per turn (%d)", launches, turns)
	}

	var want, got int64
	for _, run := range view.Runs {
		for _, u := range run.Usage {
			want += *u.Output
		}
	}
	for _, u := range detail.Usage {
		if u.Harness != observability.ProviderAgentMock || u.CostMicroUSD != nil || u.CostKind != observability.CostKindUnknown {
			t.Fatalf("mock usage must be simulated and unpriced: %+v", u)
		}
		got += *u.OutputTokens
	}
	if want == 0 || got != want || !detail.Summary.Usage.Simulated {
		t.Fatalf("usage output tokens trace=%d sqlite=%d simulated=%v", got, want, detail.Summary.Usage.Simulated)
	}

	if err := recorder.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	closeStore()
	reopened, closeReopened := openTraceStore(t, path)
	defer closeReopened()
	again, err := reopened.GetTrace(t.Context(), summary.Trace.AttemptID)
	if err != nil || len(again.Spans) != len(detail.Spans) || again.Summary.Usage.OutputTokens == nil || *again.Summary.Usage.OutputTokens != got {
		t.Fatalf("trace lost on reopen: %v", err)
	}
}

func TestATurnLimitAndItsCauseAreTracedInDuckDB(t *testing.T) {
	store, closeStore := openTraceStore(t, filepath.Join(t.TempDir(), "observability.duckdb"))
	defer closeStore()
	recorder, err := tracing.New(store, tracing.Config{})
	if err != nil {
		t.Fatal(err)
	}
	f := execfixture.New(t, execfixture.Options{
		Description: testCriteria, MCP: true, Tracer: recorder, Limits: workflow.TurnLimits{ToolCalls: 2},
	})
	hang := f.Hang(map[string]string{"0/partial.txt": "partial\n"}, make(chan agent.TurnSpec, 1))
	hang.Observe = func(context.Context, agent.TurnSpec) ([]agent.Event, error) { return failures(3)[:5], nil }
	f.AssigneeAdapter().Queue(hang)
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseFailed)
	if err := recorder.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	if s := recorder.Stats(); s.Dropped != 0 || s.Failed != 0 {
		t.Fatalf("telemetry lost: %+v", s)
	}

	traces, err := store.ListTraces(t.Context(), f.IssueID, 10)
	if err != nil || len(traces) != 1 {
		t.Fatalf("traces: %v %+v", err, traces)
	}
	detail, err := store.GetTrace(t.Context(), traces[0].Trace.AttemptID)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(detail.Spans, func(span observability.Span) bool {
		return span.Kind == "RUN" && span.Attributes["cause"] == string(models.ExecutionCauseTurnLimit)
	}) {
		t.Fatalf("the run span does not carry its cause: %+v", detail.Spans)
	}
	if !slices.ContainsFunc(detail.Events, func(event observability.Event) bool {
		return event.Name == "turn.limit" && event.Attributes["limit"] == "tool_calls"
	}) {
		t.Fatalf("the limit is not recorded: %+v", detail.Events)
	}
}
