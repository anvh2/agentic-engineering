package project

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/go-logr/logr"

	api "github.com/anvh2/agentic-engineering/app/api/project"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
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
