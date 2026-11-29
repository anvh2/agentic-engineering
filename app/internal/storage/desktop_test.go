package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func TestDesktopRecordsSurviveReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "desktop.sqlite")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	store := NewDesktopStore(db)
	profile := json.RawMessage(`{"id":"agent-1","name":"Emma","handle":"emma","role":"developer","harness":"Claude","model":"opus","languages":["go"],"assigned":[]}`)
	issue := json.RawMessage(`{"id":"issue-1","title":"Persist history","status":"Todo","comments":[{"body":"hello","at":"2026-11-29T00:00:00Z"}]}`)
	if err := store.ReplaceAgents(ctx, map[string]json.RawMessage{"agent-1": profile}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveIssue(ctx, "issue-1", issue); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveIssue(ctx, "issue-1", issue); err != nil {
		t.Fatalf("idempotent create: %v", err)
	}
	if err := store.SaveAgentSnapshot(ctx, "run-1", "agent-1", profile); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveAgentSnapshot(ctx, "run-1", "agent-1", profile); err != nil {
		t.Fatalf("idempotent snapshot: %v", err)
	}
	if err := store.SaveAgentSnapshot(ctx, "run-1", "agent-1", json.RawMessage(`{"id":"changed"}`)); !errors.Is(err, ErrDesktopConflict) {
		t.Fatalf("expected immutable snapshot conflict, got %v", err)
	}
	if _, err := store.TransitionIssueStatus(ctx, "issue-1", "In Progress", "Director", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := store.TransitionIssueStatus(ctx, "issue-1", "Done", "Director", 2); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("expected invalid transition, got %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store = NewDesktopStore(db)
	agents, err := store.Agents(ctx)
	if err != nil || len(agents) != 1 || string(agents[0]) != string(profile) {
		t.Fatalf("agents: %s, %v", agents, err)
	}
	issues, err := store.Issues(ctx)
	if err != nil || len(issues) != 1 {
		t.Fatalf("issues: %s, %v", issues, err)
	}
	var state struct{ Status string `json:"status"` }
	if err := json.Unmarshal(issues[0], &state); err != nil || state.Status != "In Progress" {
		t.Fatalf("restored status = %+v, %v", state, err)
	}
	var activityCount, commentCount int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM issue_activities WHERE issue_id = ?", "issue-1").Scan(&activityCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM issue_comments WHERE issue_id = ?", "issue-1").Scan(&commentCount); err != nil {
		t.Fatal(err)
	}
	if activityCount != 2 || commentCount != 1 {
		t.Fatalf("activity=%d comments=%d after restart", activityCount, commentCount)
	}
	if _, err := store.TransitionIssueStatus(ctx, "issue-1", "In Review", "Director", 1); !errors.Is(err, ErrDesktopConflict) {
		t.Fatalf("stale revision accepted: %v", err)
	}
	if err := store.SaveIssue(ctx, "issue-1", json.RawMessage(`{"id":"issue-1","title":"Changed","status":"Todo"}`)); !errors.Is(err, ErrDesktopConflict) {
		t.Fatalf("different create intent accepted: %v", err)
	}
}

func TestAgentRegistryReplacementIsAtomic(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "desktop.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := NewDesktopStore(db)
	first := json.RawMessage(`{"id":"one","name":"One","handle":"same","role":"developer","harness":"Claude"}`)
	second := json.RawMessage(`{"id":"two","name":"Two","handle":"same","role":"reviewer","harness":"Codex"}`)
	if err := store.ReplaceAgents(ctx, map[string]json.RawMessage{"one": first}); err != nil {
		t.Fatal(err)
	}
	if err := store.ReplaceAgents(ctx, map[string]json.RawMessage{"one": first, "two": second}); err == nil {
		t.Fatal("duplicate handle must be rejected")
	}
	agents, err := store.Agents(ctx)
	if err != nil || len(agents) != 1 || string(agents[0]) != string(first) {
		t.Fatalf("rollback did not preserve registry: %s %v", agents, err)
	}
}

func TestMigrationPreservesDraftDesktopData(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "existing.sqlite")
	legacy, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.ExecContext(ctx, `CREATE TABLE schema_migrations (
		version INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at TEXT NOT NULL
	)`); err != nil {
		t.Fatal(err)
	}
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range migrations[:4] {
		if _, err := legacy.ExecContext(ctx, m.sql); err != nil {
			t.Fatalf("%s: %v", m.name, err)
		}
		if _, err := legacy.ExecContext(ctx, "INSERT INTO schema_migrations(version,name,applied_at) VALUES(?,?,?)", m.version, m.name, utcNow()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := legacy.ExecContext(ctx, `INSERT INTO desktop_agents(id,profile) VALUES ('legacy-agent', ?)`,
		`{"id":"legacy-agent","name":"Legacy","handle":"legacy","role":"developer","harness":"Claude"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.ExecContext(ctx, `INSERT INTO desktop_issues(id,record) VALUES ('legacy-issue', ?)`,
		`{"id":"legacy-issue","title":"Retain history","status":"Todo","comments":[{"body":"original"}]}`); err != nil {
		t.Fatal(err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := NewDesktopStore(db)
	agents, err := store.Agents(ctx)
	if err != nil || len(agents) != 1 {
		t.Fatalf("migrated agents: %s %v", agents, err)
	}
	issues, err := store.Issues(ctx)
	if err != nil || len(issues) != 1 {
		t.Fatalf("migrated issues: %s %v", issues, err)
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM issue_comments WHERE issue_id = 'legacy-issue'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("migrated comments = %d, %v", count, err)
	}
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM desktop_agents").Scan(&count); err == nil {
		t.Fatal("legacy table unexpectedly retained")
	}
}
