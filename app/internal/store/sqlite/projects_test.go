package sqlite

import (
	"context"
	"path/filepath"
	"testing"

	projectapi "github.com/anvh2/agentic-engineering/app/internal/service/project/api"

	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"
	projectmodel "github.com/anvh2/agentic-engineering/app/internal/service/project/model"
	_ "modernc.org/sqlite"
)

func TestWorkingProjectsPersistSharedRepositoriesAndPrimarySelection(t *testing.T) {
	ctx := context.Background()
	db, err := OpenStore(ctx, filepath.Join(t.TempDir(), "projects.sqlite"), DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	shared := projectapi.Repository{ID: "repo-1", Name: "Shared", Path: "/shared"}
	extra := projectapi.Repository{ID: "repo-2", Name: "Extra", Path: "/extra"}
	p := projectapi.Project{
		ID:                "project-1",
		Name:              "First",
		IssuePrefix:       "ONE",
		Profile:           projectmodel.ProjectProfile{Application: "desktop", Languages: "go,typescript"},
		Sources:           map[string][]string{"/source": {shared.ID, extra.ID}},
		Tools:             map[string]projectmodel.ProjectTool{"git": {Enabled: true, Notes: "inspect changes"}},
		Environments:      []projectmodel.ProjectEnvironment{{Name: "QA", Access: "Read-only", Target: "fixture", Tools: "git"}},
		Repositories:      []projectapi.Repository{shared, extra},
		DefaultRepository: extra.ID,
	}
	q := projectapi.Project{
		ID:           "project-2",
		Name:         "Second",
		Repositories: []projectapi.Repository{shared},
	}
	if err := db.SaveWorkingProjects(ctx, []projectapi.Project{p, q}); err != nil {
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
	p.Repositories = []projectapi.Repository{extra}
	if err := db.SaveWorkingProjects(ctx, []projectapi.Project{p}); err != nil {
		t.Fatal(err)
	}
	other, err := db.WorkingProject(ctx, q.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(other.Repositories) != 1 || other.Repositories[0] != shared {
		t.Fatalf("unlink affected another project: %+v", other)
	}
	p.Repositories, p.Sources, p.DefaultRepository = nil, nil, ""
	if err := db.SaveWorkingProjects(ctx, []projectapi.Project{p}); err != nil {
		t.Fatal(err)
	}
	cleared, err := db.WorkingProject(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(cleared.Repositories) != 0 || cleared.DefaultRepository != "" {
		t.Fatalf("cleared repositories = %+v", cleared)
	}
}

func TestWorkingProjectsPersistTheDeliveryDefault(t *testing.T) {
	ctx := context.Background()
	db, err := OpenStore(ctx, filepath.Join(t.TempDir(), "projects.sqlite"), DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	lib := projectapi.Repository{ID: "lib", Name: "lib", Path: "/work/lib"}
	api := projectapi.Repository{ID: "api", Name: "api", Path: "/work/api"}
	project := projectapi.Project{
		ID:             "project-1",
		Name:           "First",
		Repositories:   []projectapi.Repository{lib, api},
		DeliveryPolicy: delivery.PullRequests,
	}
	plain := projectapi.Project{ID: "project-2", Name: "Second"}
	if err := db.SaveWorkingProjects(ctx, []projectapi.Project{project, plain}); err != nil {
		t.Fatal(err)
	}
	saved, err := db.WorkingProject(ctx, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if saved.DeliveryPolicy != delivery.PullRequests {
		t.Fatalf("delivery policy = %q", saved.DeliveryPolicy)
	}
	defaulted, err := db.WorkingProject(ctx, plain.ID)
	if err != nil {
		t.Fatal(err)
	}
	if defaulted.DeliveryPolicy != delivery.KeepIsolated {
		t.Fatalf("a project without a choice must default to the policy that publishes nothing: %q", defaulted.DeliveryPolicy)
	}
	project.DeliveryPolicy = "FORCE_PUSH"
	if err := db.SaveWorkingProjects(ctx, []projectapi.Project{project}); err == nil {
		t.Fatal("an undeclared delivery policy was stored")
	}
}

func TestProjectsMigrationAbsorbsWorkingProjects(t *testing.T) {
	db := upgradeFrom(t, 43,
		`INSERT INTO projects(id, name, description, created_at) VALUES ('p1', 'One', 'first', '2026-12-01T00:00:00Z'), ('p2', 'Two', '', '2026-12-01T00:00:00Z')`,
		`INSERT INTO repositories(id, canonical_id, name, local_path, created_at) VALUES ('r1', '/repo/one', 'one', '/repo/one', '2026-12-01T00:00:00Z')`,
		`INSERT INTO project_repositories(project_id, repository_id, created_at) VALUES ('p1', 'r1', '2026-12-01T00:00:00Z')`,
		`INSERT INTO working_projects(project_id, default_repository_id, knowledge, issue_prefix, profile, sources, tools, environments, delivery_policy, delivery_dependencies)
			VALUES ('p1', 'r1', '{"a":"b"}', 'ONE', '{"application":"x"}', '{"root":["r1"]}', '{"git":{"enabled":true,"notes":""}}', '[{"name":"dev"}]', 'LOCAL_COMMITS', '[]')`)
	store := NewStore(db)
	projects, err := store.WorkingProjects(context.Background())
	if err != nil || len(projects) != 2 {
		t.Fatalf("projects = %+v, %v", projects, err)
	}
	one, two := projects[0], projects[1]
	if one.ID != "p1" || one.DefaultRepository != "r1" || one.IssuePrefix != "ONE" || one.Knowledge["a"] != "b" ||
		one.Profile.Application != "x" || one.DeliveryPolicy != "LOCAL_COMMITS" || len(one.Repositories) != 1 || len(one.Environments) != 1 {
		t.Fatalf("project one = %+v", one)
	}
	if two.IssuePrefix != "" || two.DeliveryPolicy != "KEEP_ISOLATED" || two.DefaultRepository != "" {
		t.Fatalf("project without configuration = %+v", two)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name = 'working_projects'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("working_projects remains (%d), %v", n, err)
	}
	var violations int
	rows, err := db.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		violations++
	}
	rows.Close()
	if violations != 0 {
		t.Fatalf("%d foreign key violations", violations)
	}
}
