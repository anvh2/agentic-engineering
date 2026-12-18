package cli

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models"
)

func TestUpdateEditsThroughTheWorkService(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	client := h.client(t, projectAgent)
	title, status, priority := "Renamed", "backlog", "urgent"
	updated, err := client.UpdateIssue(ctx, "AEP-1", UpdateRequest{Title: &title, Status: &status, Priority: &priority})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Issue.Title != title || updated.Issue.Status != "BACKLOG" || updated.Issue.Priority != "URGENT" || updated.Issue.Version != 2 {
		t.Fatalf("updated = %+v", updated.Issue)
	}
	if notified, _ := h.backend.snapshot(); len(notified) != 1 || notified[0] != 1 {
		t.Fatalf("notified = %v", notified)
	}
	if _, err := client.UpdateIssue(ctx, "AEP-1", UpdateRequest{Title: &title, Version: 1}); code(err) != CodeConflict {
		t.Fatalf("stale version = %v", err)
	}
	if _, err := client.UpdateIssue(ctx, "AEP-1", UpdateRequest{}); code(err) != CodeInvalid {
		t.Fatalf("empty update = %v", err)
	}
	blank := " "
	if _, err := client.UpdateIssue(ctx, "AEP-1", UpdateRequest{Title: &blank}); code(err) != CodeInvalid {
		t.Fatalf("blank title = %v", err)
	}
	bad := "someday"
	if _, err := client.UpdateIssue(ctx, "AEP-1", UpdateRequest{Status: &bad}); code(err) != CodeInvalid {
		t.Fatalf("bad status = %v", err)
	}
	if _, err := client.UpdateIssue(ctx, "AEP-1", UpdateRequest{Priority: &bad}); code(err) != CodeInvalid {
		t.Fatalf("bad priority = %v", err)
	}
	if _, err := client.UpdateIssue(ctx, "OTH-2", UpdateRequest{Title: &title}); code(err) != CodeForbidden {
		t.Fatalf("other project = %v", err)
	}
	if _, err := client.UpdateIssue(ctx, "404", UpdateRequest{Title: &title}); code(err) != CodeNotFound {
		t.Fatalf("missing = %v", err)
	}
}

func TestUpdateCommand(t *testing.T) {
	h := newHarness(t)
	exit, stdout, _ := h.run(t, projectAgent, "issue", "update", "AEP-1", "--description", "more", "--status", "backlog")
	if exit != ExitOK || !strings.Contains(stdout, "Updated AEP-1 (version 2): BACKLOG") {
		t.Fatalf("update: %d %q", exit, stdout)
	}
	exit, stdout, _ = h.run(t, projectAgent, "issue", "update", "AEP-1", "--title", "x", "--version", "1", "--json")
	if exit != ExitConflict || !strings.Contains(stdout, `"code": "conflict"`) {
		t.Fatalf("conflict: %d %q", exit, stdout)
	}
	if exit, _, _ := h.run(t, projectAgent, "issue", "update", "AEP-9", "--title", "x"); exit != ExitNotFound {
		t.Fatalf("missing exit = %d", exit)
	}
}

func TestUpdateRefusesToReopenADoneIssue(t *testing.T) {
	h := newHarness(t)
	done := h.backend.seed(1, "Closed by the Director", models.IssueStatusDone)
	client := h.client(t, projectAgent)
	todo := "todo"
	if _, err := client.UpdateIssue(context.Background(), done.Key, UpdateRequest{Status: &todo}); code(err) != CodeForbidden {
		t.Fatalf("reopen = %v; want forbidden", err)
	}
	title := "Still editable"
	if _, err := client.UpdateIssue(context.Background(), done.Key, UpdateRequest{Title: &title}); err != nil {
		t.Fatalf("title edit = %v", err)
	}
}

func TestUpdateChangesAnIssuesRepositoryScope(t *testing.T) {
	h := newHarness(t)
	h.backend.mu.Lock()
	h.backend.projects[0].Repositories = []models.Repository{{ID: 11, Name: "api"}, {ID: 12, Name: "web"}}
	h.backend.mu.Unlock()
	ctx := context.Background()
	client := h.client(t, projectAgent)
	chosen, base := []string{"web"}, " release/1.4 "
	updated, err := client.UpdateIssue(ctx, "AEP-1", UpdateRequest{Repositories: &chosen, BaseBranch: &base})
	if err != nil {
		t.Fatal(err)
	}
	if scope := updated.Issue.Scope; !slices.Equal(scope.RepositoryIDs, []int64{12}) || scope.BaseBranch != "release/1.4" {
		t.Fatalf("scope = %+v", scope)
	}
	typo := []string{"wbe"}
	if _, err := client.UpdateIssue(ctx, "AEP-1", UpdateRequest{Repositories: &typo}); code(err) != CodeNotFound {
		t.Fatalf("unknown repository = %v", err)
	}

	// The base branch alone keeps the repositories; --all-repositories clears them.
	exit, stdout, _ := h.run(t, projectAgent, "issue", "update", "AEP-1", "--base-branch", "main")
	if exit != ExitOK {
		t.Fatalf("base branch: %d %q", exit, stdout)
	}
	exit, stdout, _ = h.run(t, projectAgent, "issue", "update", "AEP-1", "--all-repositories", "--base-branch", "")
	if exit != ExitOK {
		t.Fatalf("all repositories: %d %q", exit, stdout)
	}
	h.backend.mu.Lock()
	var scopes []models.IssueScope
	for _, issue := range h.backend.issues {
		if issue.Key == "AEP-1" {
			scopes = append(scopes, issue.Scope)
		}
	}
	h.backend.mu.Unlock()
	if last := scopes[len(scopes)-1]; len(last.RepositoryIDs) != 0 || last.BaseBranch != "" {
		t.Fatalf("after --all-repositories and an empty base branch = %+v", last)
	}
	if exit, _, _ := h.run(t, projectAgent, "issue", "update", "AEP-1", "--all-repositories", "--repository", "api"); exit != ExitUsage {
		t.Fatalf("both flags exit = %d", exit)
	}
}
