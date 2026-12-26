package inspect

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@localhost", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@localhost")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestClassify(t *testing.T) {
	cases := map[string]string{
		".M": "MODIFIED", "M.": "MODIFIED", "MM": "MODIFIED", "A.": "ADDED", "AM": "ADDED", ".D": "DELETED",
		"R.": "RENAMED", "C.": "COPIED", ".T": "TYPE_CHANGED", "??": "UNTRACKED", "UU": "CONFLICTED",
		"AA": "CONFLICTED", "DD": "CONFLICTED", "AU": "CONFLICTED",
	}
	for code, want := range cases {
		if got := classify(code[0], code[1]); got != want {
			t.Errorf("classify(%s) = %s, want %s", code, got, want)
		}
	}
}

func TestReadStatusHidesExcludedPathsAndReportsWhereChangesSit(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "--quiet", "-b", "trunk")
	write(t, dir, "app.go", "package app\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "--quiet", "-m", "base")
	write(t, dir, "app.go", "package app\n\nfunc A() {}\n")
	write(t, dir, "staged.go", "package app\n")
	git(t, dir, "add", "staged.go")
	write(t, dir, ".env", "TOKEN=secret\n")

	status, err := ReadStatus(context.Background(), dir, func(path string) bool { return !strings.HasPrefix(path, ".") })
	if err != nil {
		t.Fatal(err)
	}
	if status.Branch != "trunk" || status.Head == "" || status.Hidden != 1 || status.InspectedAt.IsZero() {
		t.Fatalf("status = %+v", status)
	}
	files := map[string]ChangedFile{}
	for _, file := range status.Files {
		files[file.Path] = file
	}
	if len(files) != 2 {
		t.Fatalf("files = %+v", status.Files)
	}
	if f := files["app.go"]; f.Status != "MODIFIED" || f.Staged || !f.Unstaged {
		t.Fatalf("app.go = %+v", f)
	}
	if f := files["staged.go"]; f.Status != "ADDED" || !f.Staged || f.Unstaged {
		t.Fatalf("staged.go = %+v", f)
	}
	if _, shown := files[".env"]; shown {
		t.Fatal("excluded path was returned")
	}
}

func TestReadStatusOutsideARepositoryIsUnavailable(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(dir))
	if _, err := ReadStatus(context.Background(), dir, func(string) bool { return true }); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v", err)
	}
}

func TestReadCheckoutTranslatesWhatCannotBeRead(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	if _, err := ReadCheckout(ctx, dir); !errors.Is(err, ErrNotCheckout) {
		t.Fatalf("outside a checkout = %v", err)
	}
	git(t, dir, "init", "--quiet", "-b", "main")
	if _, err := ReadCheckout(ctx, dir); !errors.Is(err, ErrNoCommit) {
		t.Fatalf("unborn HEAD = %v", err)
	}
	write(t, dir, "app.go", "package app\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "--quiet", "-m", "base")
	if got, err := ReadCheckout(ctx, dir); err != nil || got.Root == "" || len(got.Commit) != 40 || got.Dirty {
		t.Fatalf("checkout = %+v %v", got, err)
	}
}

func TestReadHeadFile(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "--quiet", "-b", "main")
	write(t, dir, "app.go", "package app\n")
	write(t, dir, "blob.bin", "a\x00b")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "--quiet", "-m", "base")
	write(t, dir, "app.go", "package changed\n")

	ctx := context.Background()
	if content, found, err := ReadHeadFile(ctx, dir, "app.go", 1024); err != nil || !found || content != "package app\n" {
		t.Fatalf("app.go = %q %t %v", content, found, err)
	}
	if _, found, err := ReadHeadFile(ctx, dir, "new.go", 1024); err != nil || found {
		t.Fatalf("new.go found=%t err=%v", found, err)
	}
	if _, _, err := ReadHeadFile(ctx, dir, "blob.bin", 1024); !errors.Is(err, ErrBinary) {
		t.Fatalf("binary err = %v", err)
	}
	if _, _, err := ReadHeadFile(ctx, dir, "app.go", 3); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("limit err = %v", err)
	}
}
