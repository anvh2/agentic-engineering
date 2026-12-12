package sqlite

import (
	"context"
	"database/sql"
	"path/filepath"
	"slices"
	"testing"
)

// businessTables is the whole business schema, by owning module.
var businessTables = []string{
	"projects", "repositories", "project_repositories", // project
	"agents", "roles", // team
	"knowledge",                                    // knowledge
	"issues", "issue_comments", "issue_activities", // work
	"conversations", "messages", "message_deliveries", // collaboration
	"executions", "execution_attempts", "execution_events", // execution/workflow
	"execution_participants", "execution_sessions", "execution_turns", // execution/runtime
	"deliveries", "delivery_events", // delivery
	"usage",    // observability
	"settings", // configuration
}

func tablesIn(t *testing.T, db *sql.DB) []string {
	t.Helper()
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name <> 'schema_migrations' ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	var violations int
	if err := db.QueryRow(`SELECT count(*) FROM pragma_foreign_key_check`).Scan(&violations); err != nil || violations != 0 {
		t.Fatalf("foreign key violations = %d, err = %v", violations, err)
	}
	return names
}

func TestCleanInstallHasExactlyTheBusinessTables(t *testing.T) {
	db, err := Open(context.Background(), filepath.Join(t.TempDir(), "clean.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	got := tablesIn(t, db)
	want := slices.Sorted(slices.Values(businessTables))
	if !slices.Equal(got, want) {
		t.Fatalf("tables = %v\nwant     %v", got, want)
	}
}

func TestUpgradeFromV43HasExactlyTheBusinessTables(t *testing.T) {
	got := tablesIn(t, upgradeFrom(t, 43))
	want := slices.Sorted(slices.Values(businessTables))
	if !slices.Equal(got, want) {
		t.Fatalf("tables = %v\nwant     %v", got, want)
	}
}
