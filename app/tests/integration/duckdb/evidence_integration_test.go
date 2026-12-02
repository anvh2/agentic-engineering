//go:build duckdbintegration

package duckdb_test

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models/observability"
	"github.com/anvh2/agentic-engineering/app/internal/store/duckdb"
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
	batch := evidenceBatch()
	for i := 0; i < 2; i++ {
		if err := store.Ingest(ctx, batch); err != nil {
			t.Fatal(err)
		}
	}
	assertEvidenceCounts(t, db)

	changed := evidenceBatch()
	changed.Acceptance[0].UID = "acceptance-rollback"
	changed.Delivery[0].ArtifactRef = "different-commit"
	if err := store.Ingest(ctx, changed); !errors.Is(err, duckdb.ErrConflictingReplay) {
		t.Fatalf("expected conflicting replay, got %v", err)
	}
	assertEvidenceCounts(t, db)

	foreign := testBatch()
	foreign.Trace.UID = "trace-2"
	foreign.Trace.TraceID = "1123456789abcdef0123456789abcdef"
	foreign.Trace.ExecutionUID = "execution-2"
	foreign.Spans[0].UID = "span-2"
	foreign.Agents = []observability.TraceAgent{{
		UID:               "agent-snapshot-2",
		AgentUID:   "agent-2",
		Role:       "DEVELOPER",
		Harness:    "CLAUDE",
		CapturedAt: foreign.Trace.StartedAt,
	}}
	foreign.Turns = evidenceBatch().Turns
	foreign.Turns[0].UID = "turn-2"
	foreign.Turns[0].SpanUID = "span-2"
	if err := store.Ingest(ctx, foreign); err == nil {
		t.Fatal("cross-trace agent reference accepted")
	}
	assertEvidenceCounts(t, db)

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
	assertEvidenceCounts(t, reopened)
}
