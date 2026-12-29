package qa_test

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/handler/desktop"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// Regression: discovery finds sibling repositories, skips dependency
// folders and Antra's own worktrees, and returns nothing for a folder
// without Git instead of an error.
func TestDiscoveryFindsSiblingRepositoriesAndSkipsWorktrees(t *testing.T) {
	session := &desktop.Session{}
	session.Set(context.Background())
	scan := desktop.NewHarnessConsole(session, nil, desktop.FolderGit{Resolve: workspace.Resolve}).ScanProjectFolder

	root := t.TempDir()
	execfixture.InitRepository(t, filepath.Join(root, "group", "api"), map[string]string{"README.md": "api\n"})
	execfixture.InitRepository(t, filepath.Join(root, "web"), map[string]string{"README.md": "web\n"})
	execfixture.InitRepository(t, filepath.Join(root, "web", "node_modules", "dep"), map[string]string{"x": "x\n"})
	scanned, err := scan(root)
	if err != nil {
		t.Fatal(err)
	}
	found := scanned.Repositories
	base, _ := filepath.EvalSymlinks(root)
	want := []string{filepath.Join(base, "group", "api"), filepath.Join(base, "web")}
	slices.Sort(found)
	if !slices.Equal(found, want) {
		t.Fatalf("found %v, want %v", found, want)
	}

	plain := t.TempDir()
	writeTree(t, plain, map[string]string{"notes/todo.md": "x\n"})
	scanned, err = scan(plain)
	if err != nil || len(scanned.Repositories) != 0 {
		t.Fatalf("non-Git folder: found %v, err %v", scanned.Repositories, err)
	}
	if _, err := scan("relative/path"); err == nil {
		t.Fatal("a relative path must be refused")
	}
}
