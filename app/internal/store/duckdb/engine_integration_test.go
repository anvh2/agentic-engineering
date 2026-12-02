//go:build duckdbintegration

package duckdb

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	_ "github.com/duckdb/duckdb-go/v2"
)

func TestEnginePersistence(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "observability.duckdb")
	db, err := sql.Open("duckdb", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	db.SetMaxOpenConns(1)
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
		UID: "usage-1",
		SpanUID: "span-1",
		Provider: "CLAUDE",
		Model: "test",
		ObservedAt: batch.Trace.StartedAt,
		CostKind: "UNAVAILABLE",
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
