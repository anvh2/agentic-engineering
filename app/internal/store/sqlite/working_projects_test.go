package sqlite

import (
	"context"
	"path/filepath"
	"testing"

	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"
	projectmodel "github.com/anvh2/agentic-engineering/app/internal/service/project/model"
)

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
	shared := projectmodel.Repository{ID: "repo-1", Name: "Shared", Path: "/shared"}
	extra := projectmodel.Repository{ID: "repo-2", Name: "Extra", Path: "/extra"}
	p := projectmodel.Project{
		ID:                "project-1",
		Name:              "First",
		IssuePrefix:       "ONE",
		Profile:           projectmodel.ProjectProfile{Application: "desktop", Languages: "go,typescript"},
		Sources:           map[string][]string{"/source": {shared.ID, extra.ID}},
		Tools:             map[string]projectmodel.ProjectTool{"git": {Enabled: true, Notes: "inspect changes"}},
		Environments:      []projectmodel.ProjectEnvironment{{Name: "QA", Access: "Read-only", Target: "fixture", Tools: "git"}},
		Repositories:      []projectmodel.Repository{shared, extra},
		DefaultRepository: extra.ID,
	}
	q := projectmodel.Project{ID: "project-2", Name: "Second", Repositories: []projectmodel.Repository{shared}}
	if err := db.SaveWorkingProjects(ctx, []projectmodel.Project{p, q}); err != nil {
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
	p.Repositories = []projectmodel.Repository{extra}
	if err := db.SaveWorkingProjects(ctx, []projectmodel.Project{p}); err != nil {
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

func TestWorkingProjectsPersistTheDeliveryDefaultAndDependencies(t *testing.T) {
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
	lib := projectmodel.Repository{ID: "lib", Name: "lib", Path: "/work/lib"}
	api := projectmodel.Repository{ID: "api", Name: "api", Path: "/work/api"}
	project := projectmodel.Project{
		ID:             "project-1",
		Name:           "First",
		Repositories:   []projectmodel.Repository{lib, api},
		DeliveryPolicy: delivery.PullRequests,
		DeliveryDependencies: []delivery.Dependency{{
			Upstream: "lib", Downstream: "api", Kinds: []delivery.GateKind{delivery.UpstreamMerge, delivery.PackagePublished},
			Module: "example.com/lib", Version: "v1.2.3",
		}},
	}
	plain := projectmodel.Project{ID: "project-2", Name: "Second"}
	if err := db.SaveWorkingProjects(ctx, []projectmodel.Project{project, plain}); err != nil {
		t.Fatal(err)
	}
	saved, err := db.WorkingProject(ctx, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if saved.DeliveryPolicy != delivery.PullRequests || len(saved.DeliveryDependencies) != 1 ||
		saved.DeliveryDependencies[0].Upstream != "lib" || saved.DeliveryDependencies[0].Version != "v1.2.3" {
		t.Fatalf("delivery configuration = %q %+v", saved.DeliveryPolicy, saved.DeliveryDependencies)
	}
	defaulted, err := db.WorkingProject(ctx, plain.ID)
	if err != nil {
		t.Fatal(err)
	}
	if defaulted.DeliveryPolicy != delivery.KeepIsolated || defaulted.DeliveryDependencies == nil || len(defaulted.DeliveryDependencies) != 0 {
		t.Fatalf("a project without a choice must default to the policy that publishes nothing: %q %+v", defaulted.DeliveryPolicy, defaulted.DeliveryDependencies)
	}
	project.DeliveryPolicy = "FORCE_PUSH"
	if err := db.SaveWorkingProjects(ctx, []projectmodel.Project{project}); err == nil {
		t.Fatal("an undeclared delivery policy was stored")
	}
}
