package duckdb

import (
	"strings"
	"testing"
)

func TestMigrationsAreVersioned(t *testing.T) {
	list, err := migrations()
	if err != nil {
		t.Fatalf("load DuckDB migrations: %v", err)
	}
	if len(list) < 4 || list[0].version != 1 || list[1].version != 2 || list[2].version != 3 || list[3].version != 4 {
		t.Fatalf("expected migrations v1 through v4, got %#v", list)
	}
	if len(list[0].checksum) != 64 {
		t.Fatalf("expected SHA-256 checksum, got %q", list[0].checksum)
	}
	statements := splitStatements(list[0].body)
	if len(statements) < 20 {
		t.Fatalf("incomplete initial schema: got %d statements", len(statements))
	}
	need := []string{"CREATE TABLE traces", "CREATE TABLE spans", "CREATE TABLE span_events",
		"CREATE TABLE usage_records", "CREATE TABLE context_components",
		"CREATE TABLE configuration_snapshots", "CREATE TABLE budget_snapshots"}
	for _, table := range need {
		found := false
		for _, statement := range statements {
			if strings.Contains(statement, table) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("migration is missing %s", table)
		}
	}
}

func TestExecutionEvidenceMigration(t *testing.T) {
	list, err := migrations()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) < 2 || len(list[1].checksum) != 64 {
		t.Fatal("missing versioned execution evidence migration")
	}
	for _, table := range []string{
		"trace_agents", "agent_turns", "knowledge_accesses",
		"acceptance_evidence", "delivery_artifacts",
	} {
		if !strings.Contains(list[1].body, "CREATE TABLE "+table+" (") {
			t.Errorf("migration v2 is missing %s", table)
		}
	}
}

func TestSplitStatements(t *testing.T) {
	input := "-- a comment with ; is not a statement\n" +
		"SELECT ';' AS value;\n" +
		"CREATE TABLE test (payload JSON DEFAULT '{}');\n"
	statements := splitStatements(input)
	if len(statements) != 2 {
		t.Fatalf("expected 2 statements, got %d: %#v", len(statements), statements)
	}
	if !strings.Contains(statements[0], "SELECT ';' AS value") {
		t.Errorf("single-quoted semicolon was split: %q", statements[0])
	}
}

func TestApplyMigrationsRejectsNilConnection(t *testing.T) {
	err := ApplyMigrations(t.Context(), nil)
	if err == nil {
		t.Fatal("expected error for nil DuckDB connection")
	}
}
