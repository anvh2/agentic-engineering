package desktop

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestIndexWorkspaceFilesScoped(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"src", "node_modules", ".worktrees", ".github"} {
		if err := os.Mkdir(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"src/main.go", "README.md", ".env", "node_modules/package.json", ".worktrees/private.go", ".github/workflow.yml", "secret.pem"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("content"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	index, err := indexWorkspaceFiles(context.Background(), root)
	if err != nil || index.Truncated || !reflect.DeepEqual(index.Paths, []string{".github/workflow.yml", "README.md", "src/main.go"}) {
		t.Fatalf("index = %+v, err = %v", index, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := indexWorkspaceFiles(ctx, root); err == nil {
		t.Fatal("ignored cancellation")
	}
}
