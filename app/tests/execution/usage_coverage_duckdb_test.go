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

// #125: a turn with complete usage and a turn with partial usage are stored
// alike in SQLite and DuckDB. The execution view and the trace both say which
// one is partial, and the tokens agree between the two stores.
func TestPartialUsageAgreesBetweenSQLiteAndDuckDB(t *testing.T) {
	store, closeStore := openTraceStore(t, filepath.Join(t.TempDir(), "observability.duckdb"))
	defer closeStore()
	recorder, err := tracing.New(store, tracing.Config{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = recorder.Close(context.Background()) }()
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: team.HarnessClaude,
		ReviewerHarness: team.HarnessClaude,
		Description:     testCriteria,
		Tracer:          recorder,
	})
	n := func(v int64) *int64 { return &v }
	complete := agent.Usage{
		Provider:             agent.Claude,
		Model:                "claude-sonnet-5-5",
		NormalizationVersion: agent.NormalizationVersion,
		UncachedInput:        n(4),
		CacheRead:            n(200),
		CacheWrite:           n(20),
		Output:               n(9),
		Raw:                  json.RawMessage(`{}`),
	}
	partial := agent.Usage{
		Provider:             agent.Claude,
		Model:                "claude-sonnet-5-5",
		NormalizationVersion: agent.NormalizationVersion,
		UncachedInput:        n(7),
		CacheRead:            n(900),
		CacheWrite:           n(30),
		Partial:              true,
		Raw:                  json.RawMessage(`null`),
	}
	f.AssigneeAdapter().Queue(f.Implement(change, complete))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(agent.Claude), partial))
	f.Start(t)
	view := f.Wait(t, workflowapi.PhaseInReview)

	sqlite := map[bool]workflowapi.Usage{}
	for _, run := range view.Runs {
		if len(run.Usage) != 1 {
			t.Fatalf("run %s usage: %+v", run.Purpose, run.Usage)
		}
		sqlite[run.Usage[0].Partial] = run.Usage[0]
	}
	if len(sqlite) != 2 || sqlite[true].Output != nil || *sqlite[true].CacheRead != 900 || *sqlite[false].CacheRead != 200 {
		t.Fatalf("execution view: %+v", sqlite)
	}

	if err := recorder.Flush(t.Context()); err != nil {
		t.Fatalf("telemetry persistence: %v (%s)", err, recorder.Stats().LastError)
	}
	traces, err := store.ListTraces(t.Context(), f.IssueID, 10)
	if err != nil || len(traces) != 1 {
		t.Fatalf("traces: %v %d", err, len(traces))
	}
	detail, err := store.GetTrace(t.Context(), traces[0].Trace.ExecutionUID, view.Attempt)
	if err != nil {
		t.Fatal(err)
	}
	granularity := map[string]string{}
	for _, span := range detail.Spans {
		granularity[span.UID] = span.Attributes["granularity"]
	}
	duck := map[bool][3]int64{}
	for _, u := range detail.Usage {
		if u.UncachedInputTokens == nil || u.CacheReadTokens == nil || u.CacheCreationTokens == nil {
			t.Fatalf("DuckDB usage lost counters: %+v", u)
		}
		duck[granularity[u.SpanUID] == "partial_turn"] = [3]int64{*u.UncachedInputTokens, *u.CacheReadTokens, *u.CacheCreationTokens}
		if granularity[u.SpanUID] == "partial_turn" && u.OutputTokens != nil {
			t.Fatalf("unknown output became a value in DuckDB: %+v", u)
		}
	}
	for _, p := range []bool{false, true} {
		s := sqlite[p]
		if want := [3]int64{*s.UncachedInput, *s.CacheRead, *s.CacheWrite}; duck[p] != want {
			t.Fatalf("partial=%v: DuckDB %v, SQLite %v", p, duck[p], want)
		}
	}
}
