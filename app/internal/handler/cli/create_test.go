package cli

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models"
)

func TestCreateUsesTheWorkServiceAsTheRuntimeActor(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	client := h.client(t, projectAgent)
	created, err := client.CreateIssue(ctx, CreateRequest{Title: "From an agent", Description: "why", Priority: "high"})
	if err != nil {
		t.Fatal(err)
	}
	issue := created.Issue
	if issue.ProjectID != 1 || issue.Status != "TODO" || issue.Priority != "HIGH" || issue.Description != "why" || issue.Key == "" {
		t.Fatalf("created = %+v", issue)
	}
	notified, actors := h.backend.snapshot()
	if !slices.Equal(notified, []int64{issue.ID}) || !slices.Equal(actors, []models.Actor{models.ActorRuntime}) {
		t.Fatalf("notified %v, actors %v", notified, actors)
	}
	if created, err := client.CreateIssue(ctx, CreateRequest{Title: "defaults"}); err != nil || created.Issue.Priority != "NO_PRIORITY" {
		t.Fatalf("default priority = %+v, %v", created.Issue, err)
	}
}

func TestCreateChecksTheProjectAgainstTheGrant(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	scoped := h.client(t, projectAgent)
	if _, err := scoped.CreateIssue(ctx, CreateRequest{Title: "x", Project: "OTH"}); code(err) != CodeForbidden {
		t.Fatalf("scoped grant into another project = %v", err)
	}
	if created, err := scoped.CreateIssue(ctx, CreateRequest{Title: "x", Project: "aep"}); err != nil || created.Issue.ProjectID != 1 {
		t.Fatalf("own project by key = %+v, %v", created, err)
	}
	all := h.client(t, directorChat)
	if _, err := all.CreateIssue(ctx, CreateRequest{Title: "x"}); code(err) != CodeInvalid {
		t.Fatalf("all-projects grant without a project = %v", err)
	}
	if created, err := all.CreateIssue(ctx, CreateRequest{Title: "x", Project: "2"}); err != nil || created.Issue.ProjectID != 2 {
		t.Fatalf("all-projects grant with a project = %+v, %v", created, err)
	}
	if _, err := all.CreateIssue(ctx, CreateRequest{Title: "x", Project: "404"}); code(err) != CodeNotFound {
		t.Fatalf("unknown project = %v", err)
	}
	if _, err := all.CreateIssue(ctx, CreateRequest{Title: "  ", Project: "1"}); code(err) != CodeInvalid {
		t.Fatalf("blank title = %v", err)
	}
	if _, err := all.CreateIssue(ctx, CreateRequest{Title: "x", Project: "1", Priority: "now"}); code(err) != CodeInvalid {
		t.Fatalf("bad priority = %v", err)
	}
}

func TestCreateCommand(t *testing.T) {
	h := newHarness(t)
	exit, stdout, _ := h.run(t, projectAgent, "issue", "create", "--title", "CLI issue", "--priority", "low")
	if exit != ExitOK || !strings.HasPrefix(stdout, "Created AEP-") {
		t.Fatalf("create: %d %q", exit, stdout)
	}
	if exit, _, _ := h.run(t, projectAgent, "issue", "create", "--title", "x", "--project", "OTH"); exit != ExitUnauthorized {
		t.Fatalf("cross-project exit = %d", exit)
	}
	if exit, _, _ := h.run(t, directorChat, "issue", "create", "--title", "x", "--project", "999"); exit != ExitNotFound {
		t.Fatalf("missing project exit = %d", exit)
	}
	if exit, _, _ := h.run(t, projectAgent, "issue", "create", "--title", "x", "--priority", "now"); exit != ExitUsage {
		t.Fatalf("bad priority exit = %d", exit)
	}
}

func TestCreateScopesAnIssueToNamedRepositoriesAndABaseBranch(t *testing.T) {
	h := newHarness(t)
	h.backend.mu.Lock()
	h.backend.projects[0].Repositories = []models.Repository{{ID: 11, Name: "api"}, {ID: 12, Name: "web"}}
	h.backend.mu.Unlock()
	ctx := context.Background()
	client := h.client(t, projectAgent)
	created, err := client.CreateIssue(ctx, CreateRequest{Title: "scoped", Repositories: []string{"API", "12"}, BaseBranch: " release/1.4 "})
	if err != nil {
		t.Fatal(err)
	}
	if scope := created.Issue.Scope; !slices.Equal(scope.RepositoryIDs, []int64{11, 12}) || scope.BaseBranch != "release/1.4" {
		t.Fatalf("scope = %+v", scope)
	}
	_, err = client.CreateIssue(ctx, CreateRequest{Title: "typo", Repositories: []string{"wbe"}})
	if code(err) != CodeNotFound || !strings.Contains(err.Error(), "linked repositories: api, web") {
		t.Fatalf("unknown repository = %v", err)
	}
	exit, stdout, _ := h.run(t, projectAgent, "issue", "create", "--title", "CLI scoped", "--repository", "web", "--base-branch", "main")
	if exit != ExitOK || !strings.HasPrefix(stdout, "Created AEP-") {
		t.Fatalf("create with scope flags: %d %q", exit, stdout)
	}
	h.backend.mu.Lock()
	last := h.backend.issues[len(h.backend.issues)-1].Scope
	h.backend.mu.Unlock()
	if !slices.Equal(last.RepositoryIDs, []int64{12}) || last.BaseBranch != "main" {
		t.Fatalf("CLI scope = %+v", last)
	}
}
