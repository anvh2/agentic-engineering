package issues

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/models/working"
	"github.com/anvh2/agentic-engineering/app/internal/store"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
)

func TestRestoreInterruptsCheckpointAndRetainsWorkspaceReferences(t *testing.T) {
	ctx := context.Background()
	location := filepath.Join(t.TempDir(), "fixture.sqlite")
	db, err := sqlite.OpenCoordination(ctx, location, sqlite.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	issue := working.Issue{
		ID:              "00000000-0000-4000-8000-000000000001",
		IssueKey:        "REC",
		Project:         "fixture",
		Title:           "Resume fixture",
		Status:          working.Todo,
		Priority:        working.NoPriority,
		WorkspacePolicy: working.Isolated,
		CommitPolicy:    working.NoCommits,
	}
	if err := db.SaveWorkingIssue(ctx, issue); err != nil {
		t.Fatal(err)
	}
	repos := []RepositoryState{
		{ID: "primary", AssigneeDir: "/fixture/.worktrees/primary"},
		{ID: "secondary", AssigneeDir: "/fixture-secondary/.worktrees/secondary"},
	}
	view := Execution{IssueID: issue.ID, Attempt: 2, Phase: PhaseImplementing, Repositories: repos}
	cp := executionCheckpoint{View: view, Request: StartRequest{IssueID: issue.ID}}
	body, err := json.Marshal(cp)
	if err != nil {
		t.Fatal(err)
	}
	record := store.ExecutionCheckpoint{
		UID:      "00000000-0000-4000-8000-000000000002",
		IssueUID: issue.ID,
		Phase:    string(PhaseImplementing),
		Attempt:  2,
		Data:     body,
	}
	if err := db.SaveExecution(ctx, record); err != nil {
		t.Fatal(err)
	}
	s := &Service{
		ctx:        ctx,
		durable:    db,
		log:        logr.Discard(),
		notify:     func(string) {},
		executions: map[string]*execution{},
	}
	if err := s.restoreExecutions(ctx); err != nil {
		t.Fatal(err)
	}
	result, err := s.Get(ctx, issue.ID)
	if err != nil {
		t.Fatal(err)
	}
	if result.Phase != PhaseInterrupted || result.Active || result.Attempt != 2 {
		t.Fatalf("unexpected recovered state: %s/%t/%d", result.Phase, result.Active, result.Attempt)
	}
	for i, repo := range result.Repositories {
		if repo.AssigneeDir != repos[i].AssigneeDir {
			t.Fatalf("workspace reference changed for %s", repo.ID)
		}
	}
	records, err := db.LoadExecutions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].Phase != string(PhaseInterrupted) || records[0].Version != 2 {
		t.Fatalf("unexpected persisted recovery state: %+v", records)
	}
}
