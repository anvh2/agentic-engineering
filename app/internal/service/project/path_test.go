package project

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	api "github.com/anvh2/agentic-engineering/app/api/project"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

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
