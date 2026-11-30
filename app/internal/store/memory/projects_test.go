package memory

import (
	"context"
	"errors"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models/working"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func TestBoardProjects(t *testing.T) {
	ctx := context.Background()
	s := NewBoard()
	first := working.Project{
		ID: "p1", Repositories: []working.Repository{{ID: "r1", Path: "/repo"}},
		DefaultRepository: "r1",
	}
	second := working.Project{
		ID: "p2", Repositories: []working.Repository{{ID: "r2", Path: "/repo"}},
		DefaultRepository: "r2", Sources: map[string][]string{"root": {"r2", "r2"}},
	}
	if err := s.SaveWorkingProjects(ctx, []working.Project{first, second}, false); err != nil {
		t.Fatal(err)
	}
	p, err := s.WorkingProject(ctx, "p2")
	if err != nil || p.DefaultRepository != "r1" || len(p.Sources["root"]) != 1 || p.Sources["root"][0] != "r1" {
		t.Fatalf("unexpected canonical project: %+v, %v", p, err)
	}
	p.Sources["root"][0] = "mutated"
	p, err = s.WorkingProject(ctx, "p2")
	if err != nil || p.Sources["root"][0] != "r1" {
		t.Fatalf("unexpected source mutation: %+v, %v", p, err)
	}
	issue := working.Issue{
		ID: "i", Project: "p2", Repository: "r1", IssueKey: "AE",
		Status: working.Todo, Priority: working.High,
		WorkspacePolicy: working.Isolated, CommitPolicy: working.NoCommits,
	}
	if err := s.SaveWorkingIssue(ctx, issue); err != nil {
		t.Fatal(err)
	}
	first.Name = "changed"
	second.DefaultRepository = "missing"
	if err := s.SaveWorkingProjects(ctx, []working.Project{first, second}, false); !errors.Is(err, store.ErrStale) {
		t.Fatalf("expected invalid default repository, got %v", err)
	}
	p, err = s.WorkingProject(ctx, "p1")
	if err != nil || p.Name != "" {
		t.Fatalf("expected atomic rollback: %+v, %v", p, err)
	}
}

func TestProjectImportPreservesEdits(t *testing.T) {
	ctx := context.Background()
	s := NewBoard()
	p := working.Project{ID: "p", Name: "current"}
	if err := s.SaveWorkingProjects(ctx, []working.Project{p}, false); err != nil {
		t.Fatal(err)
	}
	legacy := working.Project{ID: "p", Name: "old", IssuePrefix: "AE"}
	for i := 0; i < 2; i++ {
		if err := s.SaveWorkingProjects(ctx, []working.Project{legacy}, true); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.WorkingProject(ctx, "p")
	if err != nil || got.Name != "current" || got.IssuePrefix != "AE" {
		t.Fatalf("unexpected recovered project: %+v, %v", got, err)
	}
}
