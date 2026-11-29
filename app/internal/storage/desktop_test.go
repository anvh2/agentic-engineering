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
	profile := json.RawMessage(`{"id":"agent-1","name":"Emma","username":"emma","role":"developer","harness":"Claude","model":"opus","languages":["go"],"assigned":[]}`)
	issue := json.RawMessage(`{"id":"issue-1","title":"Persist history","status":"TODO","comments":[{"body":"hello","at":"2026-11-29T00:00:00Z"}]}`)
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
	if _, err := store.TransitionIssueStatus(ctx, "issue-1", "IN_PROGRESS", "Director", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := store.TransitionIssueStatus(ctx, "issue-1", "DONE", "Director", 2); !errors.Is(err, ErrInvalidTransition) {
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
	if err := json.Unmarshal(issues[0], &state); err != nil || state.Status != "IN_PROGRESS" {
		t.Fatalf("restored status = %+v, %v", state, err)
	}
	var activityCount, commentCount int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM issue_activities WHERE issue_id = (SELECT id FROM issues WHERE public_id = ?)", "issue-1").Scan(&activityCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM issue_comments WHERE issue_id = (SELECT id FROM issues WHERE public_id = ?)", "issue-1").Scan(&commentCount); err != nil {
		t.Fatal(err)
	}
	if activityCount != 2 || commentCount != 1 {
		t.Fatalf("activity=%d comments=%d after restart", activityCount, commentCount)
	}
	if _, err := store.TransitionIssueStatus(ctx, "issue-1", "IN_REVIEW", "Director", 1); !errors.Is(err, ErrDesktopConflict) {
		t.Fatalf("stale revision accepted: %v", err)
	}
	if err := store.SaveIssue(ctx, "issue-1", json.RawMessage(`{"id":"issue-1","title":"Changed","status":"TODO"}`)); !errors.Is(err, ErrDesktopConflict) {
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
	first := json.RawMessage(`{"id":"one","name":"One","username":"same","role":"developer","harness":"Claude"}`)
	second := json.RawMessage(`{"id":"two","name":"Two","username":"same","role":"reviewer","harness":"Codex"}`)
	if err := store.ReplaceAgents(ctx, map[string]json.RawMessage{"one": first}); err != nil {
		t.Fatal(err)
	}
	if err := store.ReplaceAgents(ctx, map[string]json.RawMessage{"one": first, "two": second}); err == nil {
		t.Fatal("duplicate username must be rejected")
	}
	agents, err := store.Agents(ctx)
	if err != nil || len(agents) != 1 || string(agents[0]) != string(first) {
		t.Fatalf("rollback did not preserve registry: %s %v", agents, err)
	}
}

func TestMigrationFromReleasedSchema(t *testing.T) {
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
	for _, m := range migrations[:3] {
		if _, err := legacy.ExecContext(ctx, m.sql); err != nil {
			t.Fatalf("%s: %v", m.name, err)
		}
		if _, err := legacy.ExecContext(ctx, "INSERT INTO schema_migrations(version,name,applied_at) VALUES(?,?,?)", m.version, m.name, utcNow()); err != nil {
			t.Fatal(err)
		}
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
	if err != nil || len(agents) != 0 {
		t.Fatalf("new registry: %s %v", agents, err)
	}
	var count int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM desktop_agents").Scan(&count); err == nil {
		t.Fatal("legacy table unexpectedly retained")
	}
}

func TestInternalAgentIdentitySurvivesRegistrySync(t *testing.T) {
 ctx := context.Background()
 db, err := Open(ctx, filepath.Join(t.TempDir(), "identity.sqlite"))
 if err != nil { t.Fatal(err) }; defer db.Close()
 store := NewDesktopStore(db)
 profile := json.RawMessage(`{"id":"agent-1","name":"Emma","username":"emma","role":"developer","harness":"Claude"}`)
 profiles := map[string]json.RawMessage{"agent-1":profile}
 if err := store.ReplaceAgents(ctx, profiles); err != nil { t.Fatal(err) }
 var before, after int64
 if err := db.QueryRowContext(ctx,"SELECT id FROM agents WHERE public_id = ?", "agent-1").Scan(&before); err != nil { t.Fatal(err) }
 if err := store.SaveIssue(ctx,"issue-1",json.RawMessage(`{"id":"issue-1","title":"Test","assignee":"agent-1"}`)); err != nil { t.Fatal(err) }
 if err := store.ReplaceAgents(ctx, profiles); err != nil { t.Fatal(err) }
 if err := db.QueryRowContext(ctx,"SELECT assignee_id FROM issues WHERE public_id = ?", "issue-1").Scan(&after); err != nil { t.Fatal(err) }
 if before != after { t.Fatal("internal identity changed") }
 if err := store.SaveIssue(ctx,"issue-2",json.RawMessage(`{"id":"issue-2","title":"Test","assignee":"missing"}`)); !errors.Is(err,ErrDesktopNotFound) { t.Fatalf("unknown agent: %v",err) }
}
