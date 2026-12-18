package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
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

	root, files, _, err := Initialize(ctx, dir)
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
		if _, _, _, err := Initialize(ctx, dir); !errors.Is(err, ErrAlreadyRepository) {
			t.Fatalf("Initialize(%s) error = %v, want %v", dir, err, ErrAlreadyRepository)
		}
	}
	if _, err := os.Stat(filepath.Join(repository.Path, "pkg", ".git")); !os.IsNotExist(err) {
		t.Fatalf("a nested repository was created: %v", err)
	}
	if _, _, _, err := Initialize(ctx, "relative/dir"); err == nil {
		t.Fatal("a relative path was initialized")
	}
}

func TestInitializeLeavesSecretLookingFilesOutOfTheFirstCommit(t *testing.T) {
	withGitIdentity(t)
	ctx := context.Background()
	dir := t.TempDir()
	for name, content := range map[string]string{
		".env": "TOKEN=x\n", ".env.local": "TOKEN=y\n", ".env.example": "TOKEN=\n", "certs/server.key": "key\n",
		"id_ed25519": "key\n", "id_ed25519.pub": "public\n", "deploy/credentials.json": "{}\n", "main.go": "package main\n",
		"odd [name].pem": "key\n",
	} {
		writeFile(t, dir, name, content)
	}
	root, files, excluded, err := Initialize(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(excluded)
	want := []string{".env", ".env.local", "certs/server.key", "deploy/credentials.json", "id_ed25519", "odd [name].pem"}
	if !slices.Equal(excluded, want) || files != 3 {
		t.Fatalf("excluded, files = %q, %d; want %q, 3", excluded, files, want)
	}
	commit, err := CommitInitial(ctx, root, "Initial commit")
	if err != nil {
		t.Fatal(err)
	}
	listed, err := run(ctx, nil, "-C", root, "ls-tree", "-r", "--name-only", commit)
	if err != nil || listed != ".env.example\nid_ed25519.pub\nmain.go\n" {
		t.Fatalf("first commit holds %q, %v", listed, err)
	}
	if _, err := os.Stat(filepath.Join(root, ".env")); err != nil {
		t.Fatalf("the excluded file must stay on disk: %v", err)
	}
	if status, _ := run(ctx, nil, "-C", root, "status", "--porcelain"); status != "" {
		t.Fatalf("the excluded files must not show as untracked: %q", status)
	}
}

// QA-017: a repository whose first commit never happened (git init outside
// Antra, or a commit that failed) reports what a first commit would hold
// without changing anything, and CommitInitial still leaves its secrets out.
func TestFirstCommitPendingReportsAndTheCommitLeavesSecretsOut(t *testing.T) {
	withGitIdentity(t)
	ctx := context.Background()
	dir := t.TempDir()
	if _, err := run(ctx, nil, "-C", dir, "init", "--quiet"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "main.go", "package main\n")
	writeFile(t, dir, ".env", "TOKEN=x\n")
	files, secrets, pending, err := FirstCommitPending(ctx, dir)
	if err != nil || !pending || files != 1 || !slices.Equal(secrets, []string{".env"}) {
		t.Fatalf("FirstCommitPending = %d, %q, %v, %v; want 1 file, .env, pending", files, secrets, pending, err)
	}
	if status, _ := run(ctx, nil, "-C", dir, "status", "--porcelain"); status != "?? .env\n?? main.go\n" {
		t.Fatalf("FirstCommitPending changed what Git sees: %q", status)
	}
	commit, err := CommitInitial(ctx, dir, "Initial commit")
	if err != nil {
		t.Fatal(err)
	}
	if listed, err := run(ctx, nil, "-C", dir, "ls-tree", "-r", "--name-only", commit); err != nil || listed != "main.go\n" {
		t.Fatalf("first commit holds %q, %v", listed, err)
	}
	if _, _, pending, err := FirstCommitPending(ctx, dir); err != nil || pending {
		t.Fatalf("after the commit pending = %v, %v", pending, err)
	}
}

// QA-017 P3: a project .npmrc that only sets a registry belongs in the first
// commit; one with a token does not. Without a .gitignore, dependency and
// build output folders stay out too, and the count leaves them out.
func TestTheFirstCommitKeepsPlainConfigsAndLeavesOutGeneratedFolders(t *testing.T) {
	withGitIdentity(t)
	ctx := context.Background()
	dir := t.TempDir()
	for name, content := range map[string]string{
		".npmrc":                         "registry=https://registry.example.com/\nengine-strict=true\n",
		"tools/.npmrc":                   "//registry.example.com/:_authToken=abc\n",
		".pypirc":                        "[distutils]\nindex-servers = pypi\n",
		"node_modules/left/index.js":     "module.exports = 1\n",
		"node_modules/left/package.json": "{}\n",
		"dist/app.js":                    "x\n",
		"src/dist/keep.txt":              "kept: only top-level folders count\n",
		"index.js":                       "x\n",
	} {
		writeFile(t, dir, name, content)
	}
	if _, err := run(ctx, nil, "-C", dir, "init", "--quiet"); err != nil {
		t.Fatal(err)
	}
	files, out, pending, err := FirstCommitPending(ctx, dir)
	slices.Sort(out)
	if err != nil || !pending || !slices.Equal(out, []string{"dist/", "node_modules/", "tools/.npmrc"}) || files != 4 {
		t.Fatalf("FirstCommitPending = %d, %q, %v, %v; want 4 files and dist/, node_modules/, tools/.npmrc left out", files, out, pending, err)
	}
	commit, err := CommitInitial(ctx, dir, "Initial commit")
	if err != nil {
		t.Fatal(err)
	}
	listed, err := run(ctx, nil, "-C", dir, "ls-tree", "-r", "--name-only", commit)
	if err != nil || listed != ".npmrc\n.pypirc\nindex.js\nsrc/dist/keep.txt\n" {
		t.Fatalf("first commit holds %q, %v", listed, err)
	}

	ignored := t.TempDir()
	writeFile(t, ignored, ".gitignore", "*.log\n")
	writeFile(t, ignored, "dist/app.js", "x\n")
	if _, err := run(ctx, nil, "-C", ignored, "init", "--quiet"); err != nil {
		t.Fatal(err)
	}
	if _, out, _, err := FirstCommitPending(ctx, ignored); err != nil || len(out) != 0 {
		t.Fatalf("with a .gitignore the Owner decides about dist/: left out %q, %v", out, err)
	}
}
