package sqlite

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	api "github.com/anvh2/agentic-engineering/app/api/project"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func openProjectStore(t *testing.T) *Store {
	t.Helper()
	db, err := OpenStore(context.Background(), filepath.Join(t.TempDir(), "projects.sqlite"), DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return db
}

func TestProjectsShareRepositoriesAndKeepTheirTypedMetadata(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	shared := models.Repository{Name: "Shared", LocalPath: "/shared"}
	extra := models.Repository{Name: "Extra", LocalPath: "/extra"}
	first := api.Project{
		Project: models.Project{
			Name:           "First",
			Key:            "ONE",
			DeliveryPolicy: models.DeliveryPolicyLocalCommits,
			Metadata: models.ProjectMetadata{
				Profile:      models.ProjectProfile{Application: "desktop", Languages: "go,typescript"},
				Sources:      map[string][]string{"/source": {"1", "2"}},
				Tools:        map[string]models.ProjectTool{"git": {Enabled: true, Notes: "inspect changes"}},
				Environments: []models.ProjectEnvironment{{Name: "QA", Access: models.EnvironmentAccessReadOnly, Target: "fixture", Tools: "git"}},
			},
		},
		Repositories: []models.Repository{shared, extra},
	}
	second := api.Project{Project: models.Project{Name: "Second", Key: "TWO", DeliveryPolicy: models.DeliveryPolicyKeepIsolated}, Repositories: []models.Repository{shared}}

	firstID, err := db.SaveProject(ctx, first)
	if err != nil {
		t.Fatal(err)
	}
	secondID, err := db.SaveProject(ctx, second)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := db.Project(ctx, firstID)
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.Repositories) != 2 || saved.Key != "ONE" || saved.DeliveryPolicy != models.DeliveryPolicyLocalCommits ||
		saved.Metadata.Profile.Application != "desktop" || saved.Metadata.Tools["git"].Notes != "inspect changes" ||
		len(saved.Metadata.Sources["/source"]) != 2 || saved.Metadata.Environments[0].Access != models.EnvironmentAccessReadOnly {
		t.Fatalf("project = %+v", saved)
	}
	if saved.CreatedAt.IsZero() || !saved.UpdatedAt.Equal(saved.CreatedAt) {
		t.Fatalf("times = created %v updated %v", saved.CreatedAt, saved.UpdatedAt)
	}

	saved.Name = "First renamed"
	saved.Metadata.Profile.Application = "service"
	saved.Repositories = []models.Repository{extra}
	if _, err := db.SaveProject(ctx, saved); err != nil {
		t.Fatal(err)
	}
	updated, err := db.Project(ctx, firstID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "First renamed" || updated.Metadata.Profile.Application != "service" || len(updated.Repositories) != 1 ||
		updated.Repositories[0].LocalPath != "/extra" || !updated.CreatedAt.Equal(saved.CreatedAt) || !updated.UpdatedAt.After(saved.UpdatedAt) {
		t.Fatalf("updated project = %+v", updated)
	}
	other, err := db.Project(ctx, secondID)
	if err != nil {
		t.Fatal(err)
	}
	if len(other.Repositories) != 1 || other.Repositories[0].LocalPath != "/shared" {
		t.Fatalf("a shared repository left the other project: %+v", other.Repositories)
	}

	projects, err := db.Projects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(projects) != 2 || projects[0].ID != firstID || projects[1].ID != secondID {
		t.Fatalf("projects = %+v", projects)
	}
}

func TestProjectKeyIsUniqueAndAMissingProjectIsReported(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	project := api.Project{Project: models.Project{Name: "First", Key: "ONE", DeliveryPolicy: models.DeliveryPolicyKeepIsolated}}
	if _, err := db.SaveProject(ctx, project); err != nil {
		t.Fatal(err)
	}
	project.Name = "Other"
	if _, err := db.SaveProject(ctx, project); err == nil {
		t.Fatal("two projects with the same key were saved")
	}
	if projects, err := db.Projects(ctx); err != nil || len(projects) != 1 {
		t.Fatalf("a refused save left rows behind: %v %v", projects, err)
	}
	if _, err := db.Project(ctx, 99); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("missing project error = %v", err)
	}
	project.ID = 99
	if _, err := db.SaveProject(ctx, project); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("saving a missing project error = %v", err)
	}
}

func TestRefusedProjectSaveRollsBackItsRepositories(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	first := api.Project{Project: models.Project{Name: "First", Key: "ONE", DeliveryPolicy: models.DeliveryPolicyKeepIsolated}}
	if _, err := db.SaveProject(ctx, first); err != nil {
		t.Fatal(err)
	}
	clash := api.Project{
		Project:      models.Project{Name: "Clash", Key: "ONE", DeliveryPolicy: models.DeliveryPolicyKeepIsolated},
		Repositories: []models.Repository{{Name: "Orphan", LocalPath: "/orphan"}},
	}
	if _, err := db.SaveProject(ctx, clash); err == nil {
		t.Fatal("the duplicate key was saved")
	}
	var repositories int
	if err := db.db.QueryRowContext(ctx, `SELECT count(*) FROM repositories`).Scan(&repositories); err != nil {
		t.Fatal(err)
	}
	if repositories != 0 {
		t.Fatalf("a refused save left %d repositories", repositories)
	}
}

func TestUnlinkingARepositoryWaitsForItsUnfinishedExecutions(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	project := api.Project{
		Project:      models.Project{Name: "Work", Key: "WRK", DeliveryPolicy: models.DeliveryPolicyKeepIsolated},
		Repositories: []models.Repository{{Name: "api", LocalPath: "/api"}, {Name: "web", LocalPath: "/web"}},
	}
	id, err := db.SaveProject(ctx, project)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := db.Project(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	apiRepo, web := saved.Repositories[0], saved.Repositories[1]
	unlink := func(keep ...models.Repository) error {
		saved.Repositories = keep
		_, err := db.SaveProject(ctx, saved)
		return err
	}

	// A preparing execution has not recorded its repositories yet, so it
	// holds every linked repository.
	started := startExecution(t, db, id, false)
	var inUse store.RepositoryInUseError
	if err := unlink(apiRepo); !errors.As(err, &inUse) || len(inUse.Issues) != 1 || inUse.Issues[0] != "WRK-1" {
		t.Fatalf("unlink while preparing error = %v", err)
	}

	// Once it records the repository it works in, only that one stays held.
	execution := started.Execution
	execution.Phase = models.ExecutionPhaseInReview
	execution.Metadata.Repositories = []models.ExecutionRepository{{RepositoryID: apiRepo.ID, Dir: "/api/.worktrees/ae-wrk-1"}}
	execution, _, err = db.SaveExecution(ctx, execution, started.Attempt)
	if err != nil {
		t.Fatal(err)
	}
	if err := unlink(web); !errors.As(err, &inUse) {
		t.Fatalf("unlink of the repository in review error = %v", err)
	}
	if links, err := db.Project(ctx, id); err != nil || len(links.Repositories) != 2 {
		t.Fatalf("a refused unlink changed the links: %+v, %v", links.Repositories, err)
	}
	if err := unlink(apiRepo); err != nil {
		t.Fatalf("unlink of an unused repository error = %v", err)
	}

	// A cancelled execution no longer holds its repository.
	execution.Phase = models.ExecutionPhaseCancelled
	if _, _, err := db.SaveExecution(ctx, execution, started.Attempt); err != nil {
		t.Fatal(err)
	}
	if err := unlink(); err != nil {
		t.Fatalf("unlink after cancel error = %v", err)
	}
	if links, err := db.Project(ctx, id); err != nil || len(links.Repositories) != 0 {
		t.Fatalf("links after unlink = %+v, %v", links.Repositories, err)
	}
}
