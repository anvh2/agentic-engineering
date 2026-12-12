package sqlite

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	wfmodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/model"
	projectmodel "github.com/anvh2/agentic-engineering/app/internal/service/project/model"
	workmodel "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func TestExecutionCheckpointAndIssueLifecycleCommitTogether(t *testing.T) {
	ctx := context.Background()
	db, err := OpenStore(ctx, filepath.Join(t.TempDir(), "fixture.sqlite"), DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	issue := workmodel.Issue{
		ID:              "00000000-0000-4000-8000-000000000001",
		IssueKey:        "TEST",
		Project:         "test",
		Title:           "Fixture",
		Status:          workmodel.Todo,
		Priority:        workmodel.NoPriority,
		WorkspacePolicy: workmodel.Isolated,
		CommitPolicy:    workmodel.NoCommits,
	}
	projects := []projectmodel.Project{{ID: issue.Project, Name: "Fixture"}}
	if err := db.SaveWorkingProjects(ctx, projects); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveWorkingIssue(ctx, issue); err != nil {
		t.Fatal(err)
	}
	original := wfmodel.ExecutionCheckpoint{
		UID:      "00000000-0000-4000-8000-000000000002",
		IssueUID: issue.ID,
		Attempt:  1,
		Phase:    "PREPARING",
		Data:     []byte("{}"),
	}
	if err := db.SaveExecution(ctx, original); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveExecution(ctx, original); !errors.Is(err, store.ErrStale) {
		t.Fatalf("expected duplicate fenced, got %v", err)
	}
	current := original
	current.Phase, current.Version = "IN_REVIEW", 1
	if err := db.SaveExecution(ctx, current); err != nil {
		t.Fatal(err)
	}
	row, err := db.WorkingIssue(ctx, issue.ID)
	if err != nil {
		t.Fatal(err)
	}
	if row.Status != workmodel.InReview || row.IssueKey != "TEST-01" {
		t.Fatalf("unexpected issue row: %+v", row)
	}
	history, err := db.LoadExecutions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 || history[0].Phase != "IN_REVIEW" || history[0].Version != 2 {
		t.Fatalf("unexpected execution history: %+v", history)
	}
}
