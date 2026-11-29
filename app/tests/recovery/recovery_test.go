package recovery_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models/working"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
	"github.com/anvh2/agentic-engineering/app/internal/service/issues"
	"github.com/anvh2/agentic-engineering/app/internal/service/team"
	"github.com/anvh2/agentic-engineering/app/internal/store"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
)

// Recovery must not start a turn, load knowledge or resolve a harness.
var errUnexpected = errors.New("recovery must not run native work")

type unusedTurns struct{}

func (unusedTurns) RunTurn(context.Context, collaboration.TurnRequest) (collaboration.TurnReport, error) {
	return collaboration.TurnReport{}, errUnexpected
}

func unusedKnowledge(context.Context, team.Profile, []string) (issues.Knowledge, error) {
	return issues.Knowledge{}, errUnexpected
}

func unusedHarness(context.Context, string, string) (agent.Binary, string, error) {
	return agent.Binary{}, "", errUnexpected
}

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
	projects := []working.Project{{ID: issue.Project, Name: "Fixture"}}
	if err := db.SaveWorkingProjects(ctx, projects, false); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveWorkingIssue(ctx, issue); err != nil {
		t.Fatal(err)
	}
	repos := []issues.RepositoryState{
		{ID: "primary", AssigneeDir: "/fixture/.worktrees/primary"},
		{ID: "secondary", AssigneeDir: "/fixture-secondary/.worktrees/secondary"},
	}
	view := issues.Execution{IssueID: issue.ID, Attempt: 2, Phase: issues.PhaseImplementing, Repositories: repos}
	cp := issues.ExecutionCheckpoint{View: view, Request: issues.StartRequest{IssueID: issue.ID}}
	body, err := json.Marshal(cp)
	if err != nil {
		t.Fatal(err)
	}
	record := store.ExecutionCheckpoint{
		UID:      "00000000-0000-4000-8000-000000000002",
		IssueUID: issue.ID,
		Phase:    string(issues.PhaseImplementing),
		Attempt:  2,
		Data:     body,
	}
	if err := db.SaveExecution(ctx, record); err != nil {
		t.Fatal(err)
	}
	events, err := store.StartEventWriter(ctx, store.DefaultEventConfig(), db.WriteExecutionEvents)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := events.Close(ctx); err != nil {
			t.Error(err)
		}
	}()
	cfg := issues.Config{
		Turns:       unusedTurns{},
		Store:       core.New(db, logr.Discard()),
		Board:       db,
		Durable:     db,
		Events:      events,
		Agents:      team.NewRegistry(db, logr.Discard()),
		Knowledge:   unusedKnowledge,
		Harness:     unusedHarness,
		EvidenceDir: t.TempDir(),
		Log:         logr.Discard(),
	}
	// New restores persisted executions before it returns.
	s, err := issues.New(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := s.Close(ctx); err != nil {
			t.Error(err)
		}
	}()
	result, err := s.Get(ctx, issue.ID)
	if err != nil {
		t.Fatal(err)
	}
	if result.Phase != issues.PhaseInterrupted || result.Active || result.Attempt != 2 {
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
	if len(records) != 1 || records[0].Phase != string(issues.PhaseInterrupted) || records[0].Version != 2 {
		t.Fatalf("unexpected persisted recovery state: %+v", records)
	}
}
