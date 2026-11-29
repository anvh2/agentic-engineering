package sqlite

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models/working"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func TestExecutionCheckpointAndIssueLifecycleCommitTogether(t *testing.T) {
	ctx := context.Background()
	db, err := OpenCoordination(ctx, filepath.Join(t.TempDir(), "fixture.sqlite"), DefaultConfig())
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
		IssueKey:        "TEST",
		Project:         "test",
		Title:           "Fixture",
		Status:          working.Todo,
		Priority:        working.NoPriority,
		WorkspacePolicy: working.Isolated,
		CommitPolicy:    working.NoCommits,
	}
	if err := db.SaveWorkingIssue(ctx, issue); err != nil {
		t.Fatal(err)
	}
	original := store.ExecutionCheckpoint{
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
	if row.Status != working.InReview || row.IssueKey != "TEST-01" {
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

func BenchmarkExecutionEventPersistence(b *testing.B) {
	for _, size := range []int{1, 100} {
		b.Run(fmt.Sprintf("batch_%d", size), func(b *testing.B) {
			ctx := context.Background()
			db, err := OpenCoordination(ctx, filepath.Join(b.TempDir(), "bench.sqlite"), DefaultConfig())
			if err != nil {
				b.Fatal(err)
			}
			defer func() {
				if err := db.Close(); err != nil {
					b.Error(err)
				}
			}()
			seeds := []string{
				"INSERT INTO projects(id,name,created_at) VALUES ('p','Fixture','2026-11-29T00:00:00Z')",
				"INSERT INTO issues(uid,created_at,updated_at,record) VALUES ('issue','2026-11-29T00:00:00Z','2026-11-29T00:00:00Z','{}')",
				"INSERT INTO objectives(id,project_id,title,status,wake_budget,created_at,updated_at) VALUES ('o','p','Fixture','active',0,'2026-11-29T00:00:00Z','2026-11-29T00:00:00Z')",
				"INSERT INTO participants(id,objective_id,handle,agent,role,workdir,created_at) VALUES ('a','o','fixture','codex','Developer','/fixture','2026-11-29T00:00:00Z')",
				"INSERT INTO sessions(id,participant_id,workdir,state,created_at) VALUES ('s','a','/fixture','active','2026-11-29T00:00:00Z')",
				"INSERT INTO turns(id,session_id,seq,trigger,prompt,state,started_at) VALUES ('turn','s',1,'human','fixture','running','2026-11-29T00:00:00Z')",
				"INSERT INTO executions(uid,issue_id,phase,version,checkpoint,created_at,updated_at) VALUES ('execution',1,'IMPLEMENTING',1,'{}','2026-11-29T00:00:00Z','2026-11-29T00:00:00Z')",
				"INSERT INTO execution_attempts(execution_id,number,status,started_at,updated_at) VALUES (1,1,'IN_PROGRESS','2026-11-29T00:00:00Z','2026-11-29T00:00:00Z')",
				"INSERT INTO execution_runs(attempt_id,turn_id,launch) VALUES (1,'turn','{}')",
			}
			for _, sql := range seeds {
				if _, err := db.db.ExecContext(ctx, sql); err != nil {
					b.Fatal(err)
				}
			}
			events := make([]store.ExecutionEvent, size)
			for i := range events {
				events[i] = store.ExecutionEvent{
					TurnID:  "turn",
					Kind:    "item.completed",
					Payload: "[{\"Kind\":\"command\",\"Command\":\"go test ./...\"}]",
					At:      "2026-11-29T00:00:00Z",
				}
			}
			b.ResetTimer()
			for i := range b.N {
				for j := range events {
					events[j].Sequence = i*size + j + 1
				}
				if err := db.WriteExecutionEvents(ctx, events); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(b.N*size)/b.Elapsed().Seconds(), "events/s")
		})
	}
}

func TestWorkingProjectsPersistSharedRepositoriesAndPrimarySelection(t *testing.T) {
	ctx := context.Background()
	db, err := OpenCoordination(ctx, filepath.Join(t.TempDir(), "projects.sqlite"), DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	shared := working.Repository{ID: "repo-1", Name: "Shared", Path: "/shared"}
	extra := working.Repository{ID: "repo-2", Name: "Extra", Path: "/extra"}
	p := working.Project{
		ID:                "project-1",
		Name:              "First",
		IssuePrefix:       "ONE",
		Profile:           working.ProjectProfile{Application: "desktop", Languages: "go,typescript"},
		Sources:           map[string][]string{"/source": {shared.ID, extra.ID}},
		Tools:             map[string]working.ProjectTool{"git": {Enabled: true, Notes: "inspect changes"}},
		Environments:      []working.ProjectEnvironment{{Name: "QA", Access: "Read-only", Target: "fixture", Tools: "git"}},
		Repositories:      []working.Repository{shared, extra},
		DefaultRepository: extra.ID,
	}
	q := working.Project{ID: "project-2", Name: "Second", Repositories: []working.Repository{shared}}
	if err := db.SaveWorkingProjects(ctx, []working.Project{p, q}, false); err != nil {
		t.Fatal(err)
	}
	saved, err := db.WorkingProject(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.Repositories) != 2 || saved.DefaultRepository != extra.ID || saved.IssuePrefix != "ONE" ||
		saved.Profile.Application != "desktop" || saved.Tools["git"].Notes != "inspect changes" ||
		len(saved.Sources["/source"]) != 2 || len(saved.Environments) != 1 {
		t.Fatalf("project repositories = %+v", saved)
	}
	p.Repositories = []working.Repository{extra}
	if err := db.SaveWorkingProjects(ctx, []working.Project{p}, false); err != nil {
		t.Fatal(err)
	}
	other, err := db.WorkingProject(ctx, q.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(other.Repositories) != 1 || other.Repositories[0] != shared {
		t.Fatalf("unlink affected another project: %+v", other)
	}
}
