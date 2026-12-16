package cli

import (
	"context"
	"strings"
	"testing"

	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

func TestProjectsAreReadOnlyAndScopedToTheGrant(t *testing.T) {
	h := newHarness(t)
	h.backend.mu.Lock()
	h.backend.projects[0].Repositories = []models.Repository{{ID: 5, Name: "app", LocalPath: "/src/app"}}
	h.backend.mu.Unlock()
	ctx := context.Background()
	scoped := h.client(t, projectAgent)
	list, err := scoped.ListProjects(ctx)
	if err != nil || len(list.Projects) != 1 || list.Projects[0].Key != "AEP" || list.Projects[0].Repositories[0].LocalPath != "/src/app" {
		t.Fatalf("project grant list = %+v, %v", list, err)
	}
	if got, err := scoped.GetProject(ctx, "aep"); err != nil || got.Project.ID != 1 {
		t.Fatalf("get by key = %+v, %v", got, err)
	}
	if _, err := scoped.GetProject(ctx, "2"); code(err) != CodeForbidden {
		t.Fatalf("other project = %v", err)
	}
	if _, err := scoped.GetProject(ctx, "NOPE"); code(err) != CodeNotFound {
		t.Fatalf("missing project = %v", err)
	}
	if list, err := h.client(t, directorChat).ListProjects(ctx); err != nil || len(list.Projects) != 2 {
		t.Fatalf("all-projects list = %+v, %v", list, err)
	}
	if view := projectView(projectapi.Project{}); view.Repositories == nil {
		t.Fatal("a project without repositories renders null")
	}
}

func TestProjectCommands(t *testing.T) {
	h := newHarness(t)
	exit, stdout, _ := h.run(t, directorChat, "project", "list")
	if exit != ExitOK || !strings.Contains(stdout, "AEP") || !strings.Contains(stdout, "OTH") {
		t.Fatalf("list: %d %q", exit, stdout)
	}
	exit, stdout, _ = h.run(t, projectAgent, "project", "get", "AEP", "--json")
	if exit != ExitOK || !strings.Contains(stdout, `"key": "AEP"`) {
		t.Fatalf("get: %d %q", exit, stdout)
	}
	if exit, _, _ := h.run(t, projectAgent, "project", "get", "OTH"); exit != ExitUnauthorized {
		t.Fatalf("cross-project exit = %d", exit)
	}
}
