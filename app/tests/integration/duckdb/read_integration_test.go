//go:build duckdbintegration

package duckdb_test

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	observabilityapi "github.com/anvh2/agentic-engineering/app/internal/service/observability/api"

	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
	"github.com/anvh2/agentic-engineering/app/internal/store/duckdb"
	fixtures "github.com/anvh2/agentic-engineering/app/tests/fixtures/observability"
)

func openStore(t *testing.T) *duckdb.Store {
	t.Helper()
	ctx := t.Context()
	db, err := duckdb.Open(ctx, filepath.Join(t.TempDir(), "observability.duckdb"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := duckdb.ApplyMigrations(ctx, db); err != nil {
		t.Fatal(err)
	}
	store, err := duckdb.New(db)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func TestReaderMergesOutcomesAndKeepsMissingTelemetryHonest(t *testing.T) {
	ctx := t.Context()
	store := openStore(t)
	if _, err := store.GetTrace(ctx, "execution-1", 1); !errors.Is(err, observabilityapi.ErrTraceNotFound) {
		t.Fatalf("empty store must report not found, got %v", err)
	}
	batch := fixtures.EvidenceBatch()
	if err := store.Ingest(ctx, batch); err != nil {
		t.Fatal(err)
	}
	running, err := store.GetTrace(ctx, "execution-1", 1)
	if err != nil {
		t.Fatal(err)
	}
	if running.Summary.Finalized || running.Spans[0].EndedAt != nil && running.Spans[0].Status == "RUNNING" {
		t.Fatalf("unfinalized trace must not look finished: %+v", running.Summary)
	}
	if running.Summary.Usage.Records != 0 || running.Summary.Usage.OutputTokens != nil {
		t.Fatalf("missing usage must stay nil, got %+v", running.Summary.Usage)
	}
	ended := batch.Trace.StartedAt.Add(5 * time.Second)
	duration := int64(4000)
	final := batch
	final.SpanOutcomes = []observabilityapi.SpanOutcome{{
		UID:        "outcome-span-1",
		SpanUID:    "span-1",
		Status:     observability.SpanStatusFailed,
		EndedAt:    ended,
		DurationMS: &duration,
		Attributes: map[string]string{"error_code": "ERR_X"},
	}}
	final.TraceOutcome = &observabilityapi.TraceOutcome{
		UID:     "outcome-trace",
		Status:  observability.TraceStatusFailed,
		EndedAt: ended,
	}
	for i := 0; i < 2; i++ {
		if err := store.Ingest(ctx, final); err != nil {
			t.Fatalf("ingest %d: %v", i, err)
		}
	}
	got, err := store.GetTrace(ctx, "execution-1", 1)
	if err != nil {
		t.Fatal(err)
	}
	span := got.Spans[0]
	if !got.Summary.Finalized || got.Summary.Trace.Status != observability.TraceStatusFailed ||
		span.Status != observability.SpanStatusFailed || span.DurationMS == nil || *span.DurationMS != 4000 ||
		span.Attributes["error_code"] != "ERR_X" || span.Attributes["model"] != "test" {
		t.Fatalf("outcome not merged: %+v %+v", got.Summary, span)
	}
	if len(got.Turns) != 1 || len(got.Knowledge) != 1 || len(got.Acceptance) != 1 || len(got.Delivery) != 1 || len(got.Context) != 1 {
		t.Fatalf("evidence lists incomplete: %+v", got)
	}
	conflict := final
	conflict.SpanOutcomes = []observabilityapi.SpanOutcome{{UID: "outcome-other", SpanUID: "span-1", Status: observability.SpanStatusSucceeded, EndedAt: ended}}
	if err := store.Ingest(ctx, conflict); err == nil {
		t.Fatal("a second outcome for one span must be rejected")
	}
	list, err := store.ListTraces(ctx, "issue-1", 10)
	if err != nil || len(list) != 1 || list[0].SpanCount != 1 {
		t.Fatalf("list: %v %+v", err, list)
	}
}

func TestReaderUsageTotalsAndSimulation(t *testing.T) {
	ctx := t.Context()
	store := openStore(t)
	batch := fixtures.Batch()
	batch.Spans[0].Attributes = map[string]string{"simulated": "true", "granularity": "turn_total"}
	out := int64(7)
	batch.Usage = []observability.SpanUsage{{
		UID:          "u1",
		SpanUID:      "span-1",
		Provider:     observability.ProviderAgentMock,
		Model:        "mock",
		ObservedAt:   batch.Trace.StartedAt,
		OutputTokens: &out,
		CostKind:     observability.CostKindUnavailable,
	}}
	if err := store.Ingest(ctx, batch); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetTrace(ctx, "execution-1", 1)
	if err != nil {
		t.Fatal(err)
	}
	u := got.Summary.Usage
	if !u.Simulated || u.OutputTokens == nil || *u.OutputTokens != 7 || u.CostMicroUSD != nil || u.CostedRecords != 0 || u.CacheReadTokens != nil {
		t.Fatalf("unknown measurements must stay nil and mock must be flagged: %+v", u)
	}
}

func TestContextStatesPersistAndReplay(t *testing.T) {
	store := openStore(t)
	batch := fixtures.Batch()
	states := []observability.ContextAction{
		observability.ContextActionAvailable, observability.ContextActionSelected,
		observability.ContextActionInjected, observability.ContextActionReused,
		observability.ContextActionRead, observability.ContextActionSkipped,
	}
	for i, state := range states {
		component := observability.ContextComponent{
			UID:          "state-" + string(state),
			SpanUID:      "span-1",
			ComponentKey: "doc-" + string(state),
			Kind:         "KNOWLEDGE",
			Action:       state,
			Source:       observability.SourceAeRuntime,
			OccurredAt:   batch.Trace.StartedAt.Add(time.Duration(i) * time.Second),
		}
		batch.Context = append(batch.Context, component)
	}
	for i := 0; i < 2; i++ {
		if err := store.Ingest(t.Context(), batch); err != nil {
			t.Fatalf("ingest %d: %v", i, err)
		}
	}
	got, err := store.GetTrace(t.Context(), "execution-1", 1)
	if err != nil || len(got.Context) != len(states) {
		t.Fatalf("context replay: %v %+v", err, got.Context)
	}
	for i, item := range got.Context {
		if item.Action != states[i] {
			t.Fatalf("state %d: got %s, want %s", i, item.Action, states[i])
		}
	}
	batch.Context[0].Action = "UNKNOWN"
	if err := store.Ingest(t.Context(), batch); err == nil {
		t.Fatal("invalid context state accepted")
	}
}
