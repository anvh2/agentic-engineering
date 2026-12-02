//go:build duckdbintegration

package duckdb

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models/observability"
)

func evidenceBatch() Batch {
	b := testBatch()
	at := b.Trace.StartedAt
	b.Agents = []observability.TraceAgent{{
		UID:        "agent-snapshot-1",
		AgentUID:   "agent-1",
		Role:       "DEVELOPER",
		Harness:    "CLAUDE",
		CapturedAt: at,
	}}
	b.Turns = []observability.AgentTurn{{
		UID:           "turn-1",
		TraceAgentUID: "agent-snapshot-1",
		SpanUID:       "span-1",
		Ordinal:       1,
		Phase:         "IMPLEMENTING",
		Status:        observability.TurnStatusSucceeded,
		StartedAt:     at,
	}}
	b.Context = []ContextComponent{{
		UID:          "context-1",
		SpanUID:      "span-1",
		ComponentKey: "engineering",
		Kind:         "KNOWLEDGE",
		Action:       "RETRIEVED",
		LoadPolicy:   "ON_DEMAND",
		Source:       "AE_RUNTIME",
		OccurredAt:   at,
	}}
	b.Knowledge = []observability.KnowledgeAccess{{
		UID:                 "access-1",
		AgentTurnUID:        "turn-1",
		ContextComponentUID: "context-1",
		OccurredAt:          at,
	}}
	b.Acceptance = []observability.AcceptanceEvidence{{
		UID:          "acceptance-1",
		CriterionKey: "AC-01",
		Verdict:      observability.AcceptanceVerdictPassed,
		ObservedAt:   at,
	}}
	b.Delivery = []observability.DeliveryArtifact{{
		UID:         "delivery-1",
		SpanUID:     "span-1",
		Kind:        observability.ArtifactKindCommit,
		ArtifactRef: "synthetic-commit",
		ObservedAt:  at,
	}}
	return b
}

func assertEvidenceCounts(t *testing.T, db *sql.DB) {
	t.Helper()
	queries := []string{
		"SELECT count(*) FROM traces",
		"SELECT count(*) FROM spans",
		"SELECT count(*) FROM trace_agents",
		"SELECT count(*) FROM agent_turns",
		"SELECT count(*) FROM context_components",
		"SELECT count(*) FROM knowledge_accesses",
		"SELECT count(*) FROM acceptance_evidence",
		"SELECT count(*) FROM delivery_artifacts",
	}
	for _, query := range queries {
		var count int
		if err := db.QueryRowContext(t.Context(), query).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 1 {
			t.Fatalf("%s: got %d, want 1", query, count)
		}
	}
}

func TestEvidenceReplayRollbackAndReopen(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "evidence.duckdb")
	db, err := Open(ctx, path)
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
	if err := store.Ingest(ctx, changed); !errors.Is(err, ErrConflictingReplay) {
		t.Fatalf("expected conflicting replay, got %v", err)
	}
	assertEvidenceCounts(t, db)

	foreign := testBatch()
	foreign.Trace.UID = "trace-2"
	foreign.Trace.TraceID = "1123456789abcdef0123456789abcdef"
	foreign.Trace.ExecutionUID = "execution-2"
	foreign.Spans[0].UID = "span-2"
	foreign.Agents = []observability.TraceAgent{{
		UID:        "agent-snapshot-2",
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
	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	if err := ApplyMigrations(ctx, reopened); err != nil {
		t.Fatal(err)
	}
	assertEvidenceCounts(t, reopened)
}
