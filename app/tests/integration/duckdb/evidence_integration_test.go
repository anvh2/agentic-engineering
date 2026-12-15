//go:build duckdbintegration

package duckdb_test

import (
	"errors"
	"path/filepath"
	"testing"

	observabilityapi "github.com/anvh2/agentic-engineering/app/api/observability"
	"github.com/anvh2/agentic-engineering/app/internal/store/duckdb"
	fixtures "github.com/anvh2/agentic-engineering/app/tests/fixtures/observability"
)

func TestEvidenceReplayRollbackAndReopen(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "evidence.duckdb")
	db, err := duckdb.Open(ctx, path)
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
	batch := fixtures.EvidenceBatch()
	for i := 0; i < 2; i++ {
		if err := store.Ingest(ctx, batch); err != nil {
			t.Fatal(err)
		}
	}
	fixtures.AssertEvidenceCounts(t, db)

	changed := fixtures.EvidenceBatch()
	changed.Budgets[0].UID = "budget-rollback"
	changed.Events[0].Name = "different event"
	if err := store.Ingest(ctx, changed); !errors.Is(err, observabilityapi.ErrConflictingReplay) {
		t.Fatalf("expected conflicting replay, got %v", err)
	}
	fixtures.AssertEvidenceCounts(t, db)

	foreign := fixtures.Batch()
	foreign.Trace.UID = "trace-2"
	foreign.Trace.TraceID = "1123456789abcdef0123456789abcdef"
	foreign.Trace.AttemptID = 2
	foreign.Spans[0].UID = "span-2"
	foreign.Events = fixtures.EvidenceBatch().Events
	foreign.Events[0].UID = "event-2"
	if err := store.Ingest(ctx, foreign); err == nil {
		t.Fatal("an event pointing at another trace's span was accepted")
	}
	fixtures.AssertEvidenceCounts(t, db)

	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := duckdb.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	if err := duckdb.ApplyMigrations(ctx, reopened); err != nil {
		t.Fatal(err)
	}
	fixtures.AssertEvidenceCounts(t, reopened)
}
