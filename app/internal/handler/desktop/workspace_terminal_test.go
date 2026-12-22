package desktop

import (
	"os"
	"path/filepath"
	"testing"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

func TestWorkspaceTerminalDirectory(t *testing.T) {
	root := t.TempDir()
	repo, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	checkout := filepath.Join(repo, ".worktrees", "ANT-41")
	if err := os.MkdirAll(checkout, 0700); err != nil {
		t.Fatal(err)
	}
	run := &executionapi.Execution{Execution: models.Execution{IssueID: 41}, ProjectID: 1, Attempt: 2, Repositories: []executionapi.RepositoryState{{Checkout: models.ExecutionRepository{RepositoryID: 5, Dir: checkout}}}}
	if got, err := workspaceTerminalDirectory(root, nil, 1, 5, 0, 0); err != nil || got != repo {
		t.Fatalf("root %q %v", got, err)
	}
	if got, err := workspaceTerminalDirectory(root, run, 1, 5, 41, 2); err != nil || got != checkout {
		t.Fatalf("checkout %q %v", got, err)
	}
	for _, ids := range [][4]int64{{2, 5, 41, 2}, {1, 6, 41, 2}, {1, 5, 42, 2}, {1, 5, 41, 1}} {
		if _, err := workspaceTerminalDirectory(root, run, ids[0], ids[1], ids[2], int(ids[3])); err == nil {
			t.Fatalf("accepted wrong scope %v", ids)
		}
	}
	run.Repositories[0].Checkout.Dir = t.TempDir()
	if _, err := workspaceTerminalDirectory(root, run, 1, 5, 41, 2); err == nil {
		t.Fatal("accepted checkout outside linked workspace")
	}
	run.Repositories[0].Checkout.Dir = filepath.Join(root, "missing")
	if _, err := workspaceTerminalDirectory(root, run, 1, 5, 41, 2); err == nil {
		t.Fatal("accepted unavailable checkout")
	}
}
