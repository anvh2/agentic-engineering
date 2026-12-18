package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func withGitIdentity(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	config := "[user]\n\tname = Fixture\n\temail = test@localhost\n"
	if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestInitializeMakesAFolderARepositoryWithoutCommittingAnything(t *testing.T) {
	withGitIdentity(t)
	ctx := context.Background()
	dir := t.TempDir()
	writeFile(t, dir, "main.go", "package main\n")
	writeFile(t, dir, "docs/notes.md", "notes\n")
	writeFile(t, dir, ".gitignore", "secret.env\n")
	writeFile(t, dir, "secret.env", "TOKEN=x\n")

	root, files, err := Initialize(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.EvalSymlinks(dir)
	if root != want || files != 3 {
		t.Fatalf("root, files = %q, %d; want %q, 3 (secret.env is ignored)", root, files, want)
	}
	if _, err := run(ctx, nil, "-C", root, "rev-parse", "--verify", "--quiet", "HEAD^{commit}"); err == nil {
		t.Fatal("Initialize made a commit")
	}
	if resolved, err := Resolve(ctx, root); err != nil || resolved != root {
		t.Fatalf("the initialized folder does not resolve as a repository root: %q, %v", resolved, err)
	}
	if _, err := Create(ctx, Repository{ID: 1, Name: "plain", Path: root}, "x"); err == nil {
		t.Fatal("a worktree was created from a repository with no commit")
	}

	commit, err := CommitInitial(ctx, root, "Initial commit")
	if err != nil {
		t.Fatal(err)
	}
	listed, err := run(ctx, nil, "-C", root, "ls-tree", "-r", "--name-only", commit)
	if err != nil {
		t.Fatal(err)
	}
	if listed != ".gitignore\ndocs/notes.md\nmain.go\n" {
		t.Fatalf("first commit holds %q", listed)
	}
	checkout, err := Create(ctx, Repository{ID: 1, Name: "plain", Path: root}, "x")
	if err != nil {
		t.Fatalf("worktree from the first commit: %v", err)
	}
	if _, err := os.Stat(filepath.Join(checkout.Dir, "main.go")); err != nil {
		t.Fatalf("the worktree lacks the committed file: %v", err)
	}
	if _, err := CommitInitial(ctx, root, "again"); !errors.Is(err, ErrHasCommits) {
		t.Fatalf("second CommitInitial error = %v, want %v", err, ErrHasCommits)
	}
}

func TestInitializeRefusesAFolderInsideARepository(t *testing.T) {
	withGitIdentity(t)
	ctx := context.Background()
	repository, _ := fixtureRepository(t, map[string]string{"pkg/a.go": "package pkg\n"})
	for _, dir := range []string{repository.Path, filepath.Join(repository.Path, "pkg")} {
		if _, _, err := Initialize(ctx, dir); !errors.Is(err, ErrAlreadyRepository) {
			t.Fatalf("Initialize(%s) error = %v, want %v", dir, err, ErrAlreadyRepository)
		}
	}
	if _, err := os.Stat(filepath.Join(repository.Path, "pkg", ".git")); !os.IsNotExist(err) {
		t.Fatalf("a nested repository was created: %v", err)
	}
	if _, _, err := Initialize(ctx, "relative/dir"); err == nil {
		t.Fatal("a relative path was initialized")
	}
}
