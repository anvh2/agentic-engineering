package project

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	api "github.com/anvh2/agentic-engineering/app/api/project"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
	"github.com/go-logr/logr"
)

func newService(t *testing.T) (Service, *sqlite.Store) {
	t.Helper()
	db, err := sqlite.OpenStore(context.Background(), filepath.Join(t.TempDir(), "projects.sqlite"), sqlite.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return New(db, logr.Discard()), db
}

func gitCheckout(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	cmd := exec.Command("git", "init", "--quiet", dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	return dir
}

func TestSaveCreatesAndUpdatesAProjectWithItsCheckouts(t *testing.T) {
	ctx := context.Background()
	svc, _ := newService(t)
	api1, api2 := gitCheckout(t), gitCheckout(t)

	created, err := svc.Save(ctx, api.Project{
		Project:      models.Project{Name: "  Antra ", Key: "AEP"},
		Repositories: []models.Repository{{Name: "api", LocalPath: api1}, {Name: "duplicate", LocalPath: api1 + "/"}, {Name: "web", LocalPath: api2}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.ID == 0 || created.Name != "Antra" || created.DeliveryPolicy != models.DeliveryPolicyKeepIsolated || len(created.Repositories) != 2 {
		t.Fatalf("created = %+v", created)
	}

	created.Description = "Agentic engineering"
	created.Repositories = created.Repositories[:1]
	updated, err := svc.Save(ctx, created)
	if err != nil {
		t.Fatal(err)
	}
	if updated.ID != created.ID || updated.Description != "Agentic engineering" || len(updated.Repositories) != 1 {
		t.Fatalf("updated = %+v", updated)
	}
}

func TestSaveRefusesWhatIsNotAProject(t *testing.T) {
	ctx := context.Background()
	svc, _ := newService(t)
	repositories := make([]models.Repository, api.MaxRepositories+1)
	for i := range repositories {
		repositories[i] = models.Repository{Name: "r", LocalPath: "/r" + string(rune('a'+i))}
	}
	cases := map[string]api.Project{
		"no name":                   {Project: models.Project{Key: "AEP"}},
		"no key":                    {Project: models.Project{Name: "Antra"}},
		"a lower-case key":          {Project: models.Project{Name: "Antra", Key: "aep"}},
		"a key with a dash":         {Project: models.Project{Name: "Antra", Key: "AE-P"}},
		"too many checkouts":        {Project: models.Project{Name: "Antra", Key: "AEP"}, Repositories: repositories},
		"a checkout without a path": {Project: models.Project{Name: "Antra", Key: "AEP"}, Repositories: []models.Repository{{Name: "r"}}},
	}
	for name, project := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := svc.Save(ctx, project); !errors.Is(err, erp.IssueInvalid) {
				t.Fatalf("error = %v, want %v", err, erp.IssueInvalid)
			}
		})
	}
}

func TestSaveRefusesANewCheckoutThatIsNotAGitRepositoryButKeepsLinkedOnes(t *testing.T) {
	ctx := context.Background()
	svc, _ := newService(t)
	checkout := gitCheckout(t)
	project := api.Project{Project: models.Project{Name: "Antra", Key: "AEP"}, Repositories: []models.Repository{{Name: "api", LocalPath: checkout}}}
	saved, err := svc.Save(ctx, project)
	if err != nil {
		t.Fatal(err)
	}

	plain := t.TempDir()
	saved.Repositories = append(saved.Repositories, models.Repository{Name: "docs", LocalPath: plain})
	if _, err := svc.Save(ctx, saved); !errors.Is(err, erp.RepositoryPathInvalid) {
		t.Fatalf("error = %v, want %v", err, erp.RepositoryPathInvalid)
	}

	if err := os.RemoveAll(checkout); err != nil {
		t.Fatal(err)
	}
	saved.Repositories = saved.Repositories[:1]
	saved.Name = "Antra renamed"
	if _, err := svc.Save(ctx, saved); err != nil {
		t.Fatalf("a checkout that is already linked must not be resolved again: %v", err)
	}
}

func TestSaveReportsAMissingAndAConflictingProject(t *testing.T) {
	ctx := context.Background()
	svc, _ := newService(t)
	if _, err := svc.Save(ctx, api.Project{Project: models.Project{ID: 42, Name: "Ghost", Key: "GHO"}}); !errors.Is(err, erp.NotFound) {
		t.Fatalf("missing project error = %v, want %v", err, erp.NotFound)
	}
	if _, err := svc.Save(ctx, api.Project{Project: models.Project{Name: "One", Key: "AEP"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Save(ctx, api.Project{Project: models.Project{Name: "Two", Key: "AEP"}}); err == nil {
		t.Fatal("two projects with the same key were saved")
	}
}

// A typed "~/..." path, or a symlinked spelling, is stored as the absolute
// repository root that was validated, so the runtime can create worktrees in
// it and the same repository is not linked twice.
func TestSaveStoresTheResolvedRepositoryRoot(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	repo := filepath.Join(home, "src", "api")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "-c", "git init -q && git -c user.name=t -c user.email=t@t commit -q --allow-empty -m init")
	cmd.Dir = repo
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	root, err := filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(home, "api-link")
	if err := os.Symlink(repo, link); err != nil {
		t.Fatal(err)
	}
	svc, _ := newService(t)
	saved, err := svc.Save(context.Background(), api.Project{
		Project:      models.Project{Name: "Antra", Key: "AEP"},
		Repositories: []models.Repository{{Name: "api", LocalPath: "~/src/api"}, {Name: "api", LocalPath: link}},
	})
	if err != nil {
		t.Fatalf("save refused: %v", err)
	}
	if len(saved.Repositories) != 1 || saved.Repositories[0].LocalPath != root {
		t.Fatalf("stored repositories = %+v, want one at %q", saved.Repositories, root)
	}
	checkout, err := workspace.Create(context.Background(), workspace.Repository{ID: 1, Name: "api", Path: saved.Repositories[0].LocalPath}, "aep-1")
	if err != nil {
		t.Fatalf("worktree creation from the stored path: %v", err)
	}
	_ = checkout
}

// P-05: a repository that an unfinished execution works in stays linked, and
// the refusal names the issue to accept or cancel first.
func TestSaveKeepsARepositoryLinkedWhileAnExecutionUsesIt(t *testing.T) {
	ctx := context.Background()
	svc, db := newService(t)
	saved, err := svc.Save(ctx, api.Project{
		Project:      models.Project{Name: "Antra", Key: "AEP"},
		Repositories: []models.Repository{{Name: "api", LocalPath: gitCheckout(t)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	issueID, err := db.CreateIssue(ctx, models.Issue{ProjectID: saved.ID, Title: "work", Priority: models.IssuePriorityMedium,
		Status: models.IssueStatusTodo, WorkspacePolicy: models.WorkspacePolicyIsolated, CommitPolicy: models.CommitPolicyNoCommits})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := db.StartExecution(ctx, models.Execution{IssueID: issueID, Phase: models.ExecutionPhasePreparing}, models.ExecutionAttempt{Number: 1}, false); err != nil {
		t.Fatal(err)
	}

	saved.Repositories = nil
	_, err = svc.Save(ctx, saved)
	if !errors.Is(err, erp.RepositoryInUse) || !strings.Contains(err.Error(), "AEP-1") {
		t.Fatalf("error = %v, want %v naming AEP-1", err, erp.RepositoryInUse)
	}
	if erp.Public(err) != erp.RepositoryInUse {
		t.Fatalf("public reason = %v", erp.Public(err))
	}
}
