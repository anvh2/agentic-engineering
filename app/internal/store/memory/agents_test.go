package memory

import (
	"context"
	"errors"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models/team"
	"github.com/anvh2/agentic-engineering/app/internal/models/working"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func TestAgents(t *testing.T) {
	ctx := context.Background()
	s := NewAgents()
	first := team.Profile{
		ID:       "00000000-0000-4000-8000-000000000001",
		Username: "dev", AssignedGroups: []string{"go"},
	}
	second := team.Profile{
		ID:       "00000000-0000-4000-8000-000000000002",
		Username: "reviewer",
	}
	if err := s.SaveTeamAgents(ctx, []team.Profile{first, second}, false); err != nil {
		t.Fatal(err)
	}
	first.AssignedGroups[0] = "changed"
	got, err := s.TeamAgents(ctx)
	if err != nil || len(got) != 2 || got[0].AssignedGroups[0] != "go" {
		t.Fatalf("unexpected agents: %+v, %v", got, err)
	}
	got[0].AssignedGroups[0] = "changed again"
	first.Username = "new-dev"
	second.Username = "new-dev"
	if err := s.SaveTeamAgents(ctx, []team.Profile{first, second}, false); !errors.Is(err, store.ErrStale) {
		t.Fatalf("expected username conflict, got %v", err)
	}
	got, err = s.TeamAgents(ctx)
	if err != nil || got[0].Username != "dev" || got[0].AssignedGroups[0] != "go" {
		t.Fatalf("expected rollback: %+v, %v", got, err)
	}
	if err := s.SaveWorkingProjects(ctx, []working.Project{{ID: "p"}}, false); err != nil {
		t.Fatal(err)
	}
	issue := working.Issue{
		ID: "i", Project: "p", IssueKey: "AE", Assignee: first.ID, Reviewer: second.ID,
		Status: working.Todo, Priority: working.High,
		WorkspacePolicy: working.Isolated, CommitPolicy: working.NoCommits,
	}
	if err := s.SaveWorkingIssue(ctx, issue); err != nil {
		t.Fatal(err)
	}
	saved, err := s.WorkingIssue(ctx, issue.ID)
	if err != nil || saved.Assignee != first.ID || saved.Reviewer != second.ID {
		t.Fatalf("unexpected issue relationships: %+v, %v", saved, err)
	}
}

func TestAgentImport(t *testing.T) {
	ctx := context.Background()
	s := NewAgents()
	p := team.Profile{ID: "legacy", Username: "dev"}
	if err := s.SaveTeamAgents(ctx, []team.Profile{p}, false); !errors.Is(err, store.ErrStale) {
		t.Fatalf("expected invalid new ID, got %v", err)
	}
	if err := s.SaveTeamAgents(ctx, []team.Profile{p}, true); err != nil {
		t.Fatal(err)
	}
	p.Name = "updated"
	if err := s.SaveTeamAgents(ctx, []team.Profile{p}, false); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveTeamAgents(ctx, []team.Profile{{ID: p.ID, Username: "old"}}, true); err != nil {
		t.Fatal(err)
	}
	got, err := s.TeamAgents(ctx)
	if err != nil || len(got) != 1 || got[0].Name != "updated" || got[0].Username != "dev" {
		t.Fatalf("unexpected imported agents: %+v, %v", got, err)
	}
}
