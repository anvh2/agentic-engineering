package storage

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
)

func TestDesktopRecordsSurviveReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "desktop.sqlite")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	store := NewDesktopStore(db)
	profile := json.RawMessage(`{"id":"agent-1","name":"Emma"}`)
	issue := json.RawMessage(`{"id":"issue-1","status":"Todo","comments":[{"body":"hello"}]}`)
	if err := store.ReplaceAgents(ctx, map[string]json.RawMessage{"agent-1": profile}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveIssue(ctx, "issue-1", issue); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveAgentSnapshot(ctx, "run-1", "agent-1", profile); err != nil {
		t.Fatal(err)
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
	if err != nil || len(issues) != 1 || string(issues[0]) != string(issue) {
		t.Fatalf("issues: %s, %v", issues, err)
	}
	if err := store.SaveAgentSnapshot(ctx, "run-1", "agent-1", profile); err == nil {
		t.Fatal("snapshot overwrite accepted")
	}
}
