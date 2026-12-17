package cli

import (
	"context"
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
