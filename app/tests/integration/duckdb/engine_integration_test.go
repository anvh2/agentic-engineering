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

func TestEnginePersistence(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "observability.duckdb")
	db, err := duckdb.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	for i := 0; i < 2; i++ {
		if err := duckdb.ApplyMigrations(ctx, db); err != nil {
			t.Fatalf("apply migrations: %v", err)
		}
	}
	store, err := duckdb.New(db)
	if err != nil {
		t.Fatal(err)
	}
	batch := fixtures.Batch()
	batch.Usage = []observability.SpanUsage{{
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
	if err := store.Ingest(ctx, batch); !errors.Is(err, observabilityapi.ErrConflictingReplay) {
		t.Fatalf("expected conflicting replay, got %v", err)
	}
	spans, err := store.ListSpans(ctx, batch.Trace.UID, 100)
	if err != nil || len(spans) != 1 || spans[0].Span.Name != "model.invoke" {
		t.Fatalf("unexpected persisted spans: %+v, %v", spans, err)
	}
}

func TestUsageAttribution(t *testing.T) {
	ctx := t.Context()
	db, err := duckdb.Open(ctx, filepath.Join(t.TempDir(), "usage.duckdb"))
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
	batch := fixtures.Batch()
	cache, cost := int64(1200), int64(250)
	batch.Usage = []observability.SpanUsage{{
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
		candidate := fixtures.Batch()
		candidate.Spans[0].UID = "invalid-" + kind
		candidate.Spans[0].Kind = kind
		if kind == "MODEL" {
			candidate.Spans[0].Source = "INFERRED"
		}
		candidate.Usage = append([]observability.SpanUsage(nil), batch.Usage...)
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

func TestCanonicalReplayAndProviderRequest(t *testing.T) {
	ctx := t.Context()
	db, err := duckdb.Open(ctx, filepath.Join(t.TempDir(), "canonical.duckdb"))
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
	batch := fixtures.Batch()
	batch.Spans[0].Attributes = nil
	batch.Usage = []observability.SpanUsage{{
		UID:               "usage-canonical",
		SpanUID:           "span-1",
		Provider:          "CLAUDE",
		ProviderRequestID: "req_synthetic",
		Model:             "test",
		ObservedAt:        batch.Trace.StartedAt,
		CostKind:          "UNAVAILABLE",
	}}
	if err := store.Ingest(ctx, batch); err != nil {
		t.Fatal(err)
	}
	zone := time.FixedZone("UTC+7", 7*60*60)
	batch.Trace.StartedAt = batch.Trace.StartedAt.In(zone)
	batch.Spans[0].StartedAt = batch.Spans[0].StartedAt.In(zone)
	batch.Spans[0].Attributes = map[string]string{}
	batch.Usage[0].ObservedAt = batch.Usage[0].ObservedAt.In(zone)
	if err := store.Ingest(ctx, batch); err != nil {
		t.Fatalf("canonical replay rejected: %v", err)
	}
	batch.Spans[0].UID = "span-duplicate-request"
	batch.Usage[0].UID = "usage-duplicate-request"
	batch.Usage[0].SpanUID = batch.Spans[0].UID
	if err := store.Ingest(ctx, batch); err == nil {
		t.Fatal("duplicate provider request accepted across spans")
	}
	summary, err := store.SummarizeUsage(ctx, batch.Trace.UID)
	if err != nil || summary.Records != 1 {
		t.Fatalf("duplicate request changed usage: %+v, %v", summary, err)
	}
	spans, err := store.ListSpans(ctx, batch.Trace.UID, 100)
	if err != nil || len(spans) != 1 {
		t.Fatalf("duplicate request left partial spans: %+v, %v", spans, err)
	}
}
