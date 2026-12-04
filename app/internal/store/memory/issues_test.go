package memory

import (
	"context"
	"errors"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models/working"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func TestIssues(t *testing.T) {
	ctx := context.Background()
	s := NewIssues([]working.Project{{ID: "p"}}, nil)
	issue := working.Issue{
		ID: "i", Project: "p", IssueKey: "AE", Status: working.Todo,
		Priority: working.High, WorkspacePolicy: working.Isolated, CommitPolicy: working.NoCommits,
	}
	if err := s.SaveWorkingIssue(ctx, issue); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveWorkingIssue(ctx, issue); !errors.Is(err, store.ErrStale) {
		t.Fatalf("expected stale revision, got %v", err)
	}
	saved, err := s.WorkingIssue(ctx, issue.ID)
	if err != nil || saved.Revision != 1 || saved.IssueKey != "AE-01" {
		t.Fatalf("unexpected saved issue: %+v, %v", saved, err)
	}
	comment := working.Comment{ID: "c", Body: "hello"}
	first, err := s.AppendIssueComment(ctx, issue.ID, comment)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := s.AppendIssueComment(ctx, issue.ID, comment)
	if err != nil || first != replay {
		t.Fatalf("unexpected replay: %+v, %v", replay, err)
	}
	comment.Body = "different"
	if _, err := s.AppendIssueComment(ctx, issue.ID, comment); !errors.Is(err, store.ErrStale) {
		t.Fatalf("expected comment conflict, got %v", err)
	}
	saved, err = s.WorkingIssue(ctx, issue.ID)
	if err != nil || len(saved.Comments) != 1 {
		t.Fatalf("unexpected comments: %+v, %v", saved.Comments, err)
	}
	saved.Comments[0].Body = "mutated"
	saved.Status = working.InProgress
	if err := s.SaveWorkingIssue(ctx, saved); err != nil {
		t.Fatal(err)
	}
	saved, err = s.WorkingIssue(ctx, issue.ID)
	if err != nil || saved.Revision != 2 || saved.Comments[0].Body != "hello" {
		t.Fatalf("unexpected update: %+v, %v", saved, err)
	}
}

func TestImportRollback(t *testing.T) {
	ctx := context.Background()
	s := NewIssues(nil, nil)
	valid := working.Issue{
		ID: "i", Status: working.Todo, Priority: working.High,
		WorkspacePolicy: working.Isolated, CommitPolicy: working.NoCommits,
	}
	invalid := valid
	invalid.ID = "bad"
	invalid.Status = "invalid"
	if err := s.ImportWorkingIssues(ctx, []working.Issue{valid, invalid}); err == nil {
		t.Fatal("expected import failure")
	}
	if _, err := s.WorkingIssue(ctx, valid.ID); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("expected rollback, got %v", err)
	}
	if err := s.ImportWorkingIssues(ctx, []working.Issue{valid}); err != nil {
		t.Fatal(err)
	}
	if err := s.ImportWorkingIssues(ctx, []working.Issue{invalid}); err != nil {
		t.Fatal(err)
	}
}
