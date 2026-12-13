package duckdb

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	observability "github.com/anvh2/agentic-engineering/app/api/observability"
	fixtures "github.com/anvh2/agentic-engineering/app/tests/fixtures/observability"
)

func TestMigrationsAreVersioned(t *testing.T) {
	list, err := migrations()
	if err != nil {
		t.Fatalf("load DuckDB migrations: %v", err)
	}
	if len(list) != 1 || list[0].version != 1 {
		t.Fatalf("expected the single telemetry migration, got %#v", list)
	}
	if len(list[0].checksum) != 64 {
		t.Fatalf("expected SHA-256 checksum, got %q", list[0].checksum)
	}
	need := []string{"CREATE TABLE traces", "CREATE TABLE spans", "CREATE TABLE span_events",
		"CREATE TABLE usage", "CREATE TABLE context_components",
		"CREATE TABLE configuration_snapshots", "CREATE TABLE budget_snapshots"}
	for _, table := range need {
		if !strings.Contains(list[0].body, table) {
			t.Errorf("migration is missing %s", table)
		}
	}
	if got := strings.Count(list[0].body, "CREATE TABLE "); got != len(need) {
		t.Errorf("the projection has %d tables, want %d", got, len(need))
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

func TestOutcomesFoldIntoSpansAndTracesInPlace(t *testing.T) {
	ctx := t.Context()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "outcomes.duckdb"))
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
	batch := fixtures.Batch()
	batch.Spans = append(batch.Spans, observability.Span{
		UID: "span-child", ParentUID: "span-1", Name: "child", Kind: "STEP", Status: observability.SpanStatusRunning,
		Source: observability.SourceAeRuntime, StartedAt: batch.Trace.StartedAt.Add(time.Second),
	})
	if err := store.Ingest(ctx, batch); err != nil {
		t.Fatal(err)
	}
	ended := batch.Trace.StartedAt.Add(time.Minute)
	duration := int64(1000)
	outcome := observability.Batch{
		Trace: batch.Trace,
		SpanOutcomes: []observability.SpanOutcome{{
			SpanUID: "span-1", Status: observability.SpanStatusSucceeded, EndedAt: ended, DurationMS: &duration,
			Attributes: map[string]string{"state": "ok"},
		}},
		TraceOutcome: &observability.TraceOutcome{Status: observability.TraceStatusSucceeded, EndedAt: ended},
	}
	for range 2 {
		if err := store.Ingest(ctx, outcome); err != nil {
			t.Fatalf("an outcome replay must be a no-op: %v", err)
		}
	}
	var status, state string
	if err := db.QueryRowContext(ctx, `SELECT status, json_extract_string(attributes, '$.model') || '/' || json_extract_string(attributes, '$.state') FROM spans WHERE uid = 'span-1'`).Scan(&status, &state); err != nil {
		t.Fatal(err)
	}
	if status != "SUCCEEDED" || state != "test/ok" {
		t.Fatalf("span outcome = %s %s, want SUCCEEDED test/ok", status, state)
	}
	detail, err := store.GetTrace(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !detail.Summary.Finalized || detail.Summary.Trace.Status != observability.TraceStatusSucceeded {
		t.Fatalf("trace summary = %+v", detail.Summary)
	}
	conflicting := outcome
	conflicting.SpanOutcomes = []observability.SpanOutcome{{SpanUID: "span-1", Status: observability.SpanStatusFailed, EndedAt: ended}}
	conflicting.TraceOutcome = nil
	if err := store.Ingest(ctx, conflicting); !errors.Is(err, observability.ErrConflictingReplay) {
		t.Fatalf("a different terminal status must conflict, got %v", err)
	}
	crashed := fixtures.Batch()
	crashed.Trace.UID, crashed.Trace.TraceID, crashed.Trace.AttemptID = "second-trace", "fedcba9876543210fedcba9876543210", 2
	crashed.Spans[0].UID = "span-open"
	if err := store.Ingest(ctx, crashed); err != nil {
		t.Fatal(err)
	}
	open, err := store.ListUnfinalized(ctx, 10)
	if err != nil || len(open) != 1 || open[0].AttemptID != 2 {
		t.Fatalf("unfinalized traces = %+v, %v", open, err)
	}
}
