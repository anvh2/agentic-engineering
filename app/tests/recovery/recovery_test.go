package recovery_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	teamapi "github.com/anvh2/agentic-engineering/app/internal/service/team/api"

	projectapi "github.com/anvh2/agentic-engineering/app/internal/service/project/api"

	workapi "github.com/anvh2/agentic-engineering/app/internal/service/work/api"

	"github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"
	"github.com/go-logr/logr"

	wfmodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/model"

	"github.com/anvh2/agentic-engineering/app/internal/service/team"

	workmodel "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/coretest"
)

// Recovery must not start a turn, load knowledge or resolve a harness.
var errUnexpected = errors.New("recovery must not run native work")

type unusedTurns struct{}

func (unusedTurns) RunTurn(context.Context, runtimeapi.TurnRequest) (runtimeapi.TurnReport, error) {
	return runtimeapi.TurnReport{}, errUnexpected
}

func unusedKnowledge(context.Context, teamapi.Profile, []string) (runtimeapi.Knowledge, error) {
	return runtimeapi.Knowledge{}, errUnexpected
}

func unusedHarness(context.Context, string, string) (agent.Binary, string, error) {
	return agent.Binary{}, "", errUnexpected
}

var errDatabase = errors.New("database disk image is malformed")

// brokenExecutions is a store in which one of the queries recovery needs fails.
type brokenExecutions struct {
	workflow.Records
	query string
}

func (b brokenExecutions) LoadExecutions(ctx context.Context) ([]store.ExecutionCheckpoint, error) {
	if b.query == "load" {
		return nil, errDatabase
	}
	return b.Records.LoadExecutions(ctx)
}

func (b brokenExecutions) ExecutionRunAttempts(ctx context.Context, uid string) (map[string]int, error) {
	if b.query == "attempts" {
		return nil, errDatabase
	}
	return b.Records.ExecutionRunAttempts(ctx, uid)
}

func (b brokenExecutions) RecentExecutionEvents(ctx context.Context, uid string, limit int) ([]wfmodel.ExecutionEvent, error) {
	if b.query == "events" {
		return nil, errDatabase
	}
	return b.Records.RecentExecutionEvents(ctx, uid, limit)
}

func TestRestoreInterruptsCheckpointAndRetainsWorkspaceReferences(t *testing.T) {
	ctx := context.Background()
	location := filepath.Join(t.TempDir(), "fixture.sqlite")
	db, err := sqlite.OpenStore(ctx, location, sqlite.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	issue := workapi.Issue{
		ID:              "00000000-0000-4000-8000-000000000001",
		IssueKey:        "REC",
		Project:         "fixture",
		Title:           "Resume fixture",
		Status:          workmodel.Todo,
		Priority:        workmodel.NoPriority,
		WorkspacePolicy: workmodel.Isolated,
		CommitPolicy:    workmodel.NoCommits,
	}
	projects := []projectapi.Project{{ID: issue.Project, Name: "Fixture"}}
	if err := db.SaveWorkingProjects(ctx, projects); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveWorkingIssue(ctx, issue); err != nil {
		t.Fatal(err)
	}
	repos := []workflowapi.RepositoryState{
		{ID: "primary", AssigneeDir: "/fixture/.worktrees/primary"},
		{ID: "secondary", AssigneeDir: "/fixture-secondary/.worktrees/secondary"},
	}
	view := workflowapi.Execution{
		IssueID:      issue.ID,
		Attempt:      2,
		Phase:        workflowapi.PhaseImplementing,
		Repositories: repos,
	}
	cp := workflow.CheckpointDocument{View: view, Request: workflowapi.StartRequest{IssueID: issue.ID}}
	body, err := json.Marshal(cp)
	if err != nil {
		t.Fatal(err)
	}
	record := store.ExecutionCheckpoint{
		UID:      "00000000-0000-4000-8000-000000000002",
		IssueUID: issue.ID,
		Phase:    string(workflowapi.PhaseImplementing),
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
	services := coretest.NewServices(db, logr.Discard())
	cfg := workflow.Config{
		Turns:       unusedTurns{},
		Runtime:     services.Runtime,
		Mailbox:     services.Mailbox,
		Board:       db,
		Durable:     db,
		Events:      events,
		Agents:      team.NewRegistry(db, logr.Discard()),
		Context:     runtime.NewContextBuilder(db, knowledge.BuildKnowledgeContext),
		Knowledge:   unusedKnowledge,
		Harness:     unusedHarness,
		EvidenceDir: t.TempDir(),
		Log:         logr.Discard(),
	}
	// A database that cannot be read is not one bad record: startup fails
	// instead of setting executions aside.
	for _, query := range []string{"load", "attempts", "events"} {
		broken := cfg
		broken.Durable = brokenExecutions{Records: db, query: query}
		if _, err := workflow.New(ctx, broken); !errors.Is(err, errDatabase) {
			t.Fatalf("failed %s query: %v", query, err)
		}
	}
	// New restores persisted executions before it returns.
	s, err := workflow.New(ctx, cfg)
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
	if result.Phase != workflowapi.PhaseInterrupted || result.Active || result.Attempt != 2 {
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
	if len(records) != 1 || records[0].Phase != string(workflowapi.PhaseInterrupted) || records[0].Version != 2 {
		t.Fatalf("unexpected persisted recovery state: %+v", records)
	}
}
