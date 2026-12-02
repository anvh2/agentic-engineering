//go:build duckdbintegration

package duckdb

import (
	"database/sql"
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
