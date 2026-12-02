//go:build duckdbintegration

package duckdb

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestEnginePersistence(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "observability.duckdb")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	for i := 0; i < 2; i++ {
		if err := ApplyMigrations(ctx, db); err != nil {
			t.Fatalf("apply migrations: %v", err)
		}
	}
	store, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	batch := testBatch()
	batch.Usage = []Usage{{
		UID:        "usage-1",
		SpanUID:    "span-1",
		Provider:   "CLAUDE",
		Model:      "test",
		ObservedAt: batch.Trace.StartedAt,
		CostKind:   "UNAVAILABLE",
	}}
	for i := 0; i < 2; i++ {
		if err := store.Ingest(ctx, batch); err != nil {
			t.Fatalf("ingest: %v", err)
		}
	}
	summary, err := store.SummarizeUsage(ctx, batch.Trace.UID)
	if err != nil {
		t.Fatal(err)
	}
	if summary.Records != 1 || summary.CostedRecords != 0 || summary.KnownCostMicroUSD != nil {
		t.Fatalf("incorrect replay or cost coverage: %+v", summary)
	}
	batch.Spans[0].Name = "changed intent"
	if err := store.Ingest(ctx, batch); !errors.Is(err, ErrConflictingReplay) {
		t.Fatalf("expected conflicting replay, got %v", err)
	}
	spans, err := store.ListSpans(ctx, batch.Trace.UID, 100)
	if err != nil || len(spans) != 1 || spans[0].Span.Name != "model.invoke" {
		t.Fatalf("unexpected persisted spans: %+v, %v", spans, err)
	}
}

func TestUsageAttribution(t *testing.T) {
	ctx := t.Context()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "usage.duckdb"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := ApplyMigrations(ctx, db); err != nil {
		t.Fatal(err)
	}
	store, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	batch := testBatch()
	cache, cost := int64(1200), int64(250)
	batch.Usage = []Usage{{
		UID:             "usage-1",
		SpanUID:         "span-1",
		Provider:        "CLAUDE",
		Model:           "test",
		ObservedAt:      batch.Trace.StartedAt,
		CacheReadTokens: &cache,
		CostMicroUSD:    &cost,
		CostKind:        "ESTIMATED",
	}}
	if err := store.Ingest(ctx, batch); err != nil {
		t.Fatal(err)
	}
	batch.Usage[0].UID = "overlapping-usage"
	if err := store.Ingest(ctx, batch); err == nil {
		t.Fatal("overlapping usage accepted")
	}
	summary, err := store.SummarizeUsage(ctx, batch.Trace.UID)
	if err != nil {
		t.Fatal(err)
	}
	if summary.Records != 1 || summary.CacheReadTokens == nil || *summary.CacheReadTokens != cache ||
		summary.KnownCostMicroUSD == nil || *summary.KnownCostMicroUSD != cost {
		t.Fatalf("unexpected usage summary: %+v", summary)
	}
	for _, kind := range []string{"AGENT", "MODEL"} {
		candidate := testBatch()
		candidate.Spans[0].UID = "invalid-" + kind
		candidate.Spans[0].Kind = kind
		if kind == "MODEL" {
			candidate.Spans[0].Source = "INFERRED"
		}
		candidate.Usage = append([]Usage(nil), batch.Usage...)
		candidate.Usage[0].SpanUID = candidate.Spans[0].UID
		candidate.Usage[0].UID = "invalid-usage-" + kind
		if err := store.Ingest(ctx, candidate); err == nil {
			t.Fatalf("invalid usage attribution accepted: %s", kind)
		}
	}
	spans, err := store.ListSpans(ctx, batch.Trace.UID, 100)
	if err != nil || len(spans) != 1 {
		t.Fatalf("invalid attribution left partial spans: %+v, %v", spans, err)
	}
}
