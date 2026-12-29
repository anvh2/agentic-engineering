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

func console(t *testing.T) *desktop.HarnessConsole {
	t.Helper()
	session := &desktop.Session{}
	session.Set(context.Background())
	return desktop.NewHarnessConsole(session, nil, desktop.FolderGit{Resolve: workspace.Resolve})
}

// Regression for QA-004 (fixed in 386e351): one broken checkout under the
// selected folder must not hide the healthy repositories.
func TestQA004OneBrokenCheckoutDoesNotHideTheOthers(t *testing.T) {
	root := t.TempDir()
	execfixture.InitRepository(t, filepath.Join(root, "api"), map[string]string{"README.md": "api\n"})
	execfixture.InitRepository(t, filepath.Join(root, "web"), map[string]string{"README.md": "web\n"})
	// A worktree whose main checkout was deleted: its .git file points nowhere.
	writeTree(t, root, map[string]string{"old-worktree/.git": "gitdir: /nonexistent/.git/worktrees/old\n"})

	scanned, err := console(t).ScanProjectFolder(root)
	found := scanned.Repositories
	if err != nil {
		t.Fatalf("scan failed for the whole folder because of old-worktree: %v", err)
	}
	for _, want := range []string{"api", "web"} {
		if !slices.Contains(found, filepath.Join(resolved(t, root), want)) {
			t.Errorf("%s not discovered: %v", want, found)
		}
	}
}

func resolved(t *testing.T, path string) string {
	t.Helper()
	out, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return out
}
