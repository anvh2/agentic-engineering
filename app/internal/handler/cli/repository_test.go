package cli

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestScopedRepositoryInspection(t *testing.T) {
	ctx := context.Background()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v", out, err)
		}
	}
	git("init")
	for name, data := range map[string]string{"go.mod": "module example.org/test", "main.go": "package main\nfunc Example() {}\n"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git("add", ".")
	git("-c", "user.name=Test", "-c", "user.email=test@example.org", "commit", "-m", "seed")
	repo := RepositoryView{LocalPath: root}
	got := inspectRepository(ctx, repo, "map", "")
	if got.State != "clean" || got.Revision == "" || !slices.Contains(got.Matches, "go.mod") {
		t.Fatal(got)
	}
	got = inspectRepository(ctx, repo, "symbol", "Example")
	if !slices.Equal(got.Matches, []string{"main.go:2"}) {
		t.Fatal(got)
	}
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got = inspectRepository(ctx, repo, "search", "Example")
	if got.State != "dirty" || len(got.Matches) > 0 {
		t.Fatal(got)
	}
	if exit, help, _ := runWith(nil, "workspace", "map", "--help"); exit != ExitOK || !strings.Contains(help, "workspace map") {
		t.Fatal(help, exit)
	}
}
