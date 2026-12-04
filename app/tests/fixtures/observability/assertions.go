package observability

import (
	"database/sql"
	"testing"
)

func AssertEvidenceCounts(t *testing.T, db *sql.DB) {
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
