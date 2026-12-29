package workspace

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestChangedSinceNamesWhatDiffersFromARetainedSnapshot(t *testing.T) {
	ctx := context.Background()
	name := t.TempDir()
	dir, err := filepath.EvalSymlinks(name)
	if err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) string {
		t.Helper()
		out, err := run(ctx, nil, append([]string{"-C", dir}, args...)...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	git("init", "--quiet")
	git("-c", "user.name=Fixture", "-c", "user.email=test@localhost", "commit", "--quiet", "--allow-empty", "-m", "base")
	repo := Repository{Name: "fixture", Path: dir}
	assignee, err := Create(ctx, repo, "assignee")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assignee.Dir, "feature.txt"), []byte("implementation"), 0o600); err != nil {
		t.Fatal(err)
	}
	snapshot, err := assignee.Capture(ctx, "fixture snapshot")
	if err != nil {
		t.Fatal(err)
	}
	git("show-ref", "--verify", "refs/agentic-engineering/evidence/"+snapshot.Commit)

	head, err := assignee.Head(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if changed, err := assignee.ChangedSince(ctx, snapshot.Tree); err != nil || len(changed) != 0 {
		t.Fatalf("an untouched worktree differs from its snapshot: %v %v", changed, err)
	}
	for name, content := range map[string]string{"feature.txt": "modified in review", "new file.txt": "review work"} {
		if err := os.WriteFile(filepath.Join(assignee.Dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	changed, err := assignee.ChangedSince(ctx, snapshot.Tree)
	if err != nil || !slices.Equal(changed, []string{"feature.txt", "new file.txt"}) {
		t.Fatalf("changed = %q %v", changed, err)
	}
	if after, err := assignee.Head(ctx); err != nil || after != head {
		t.Fatalf("HEAD = %q %v, want %q", after, err, head)
	}
}

func fixtureRepository(t *testing.T, files map[string]string) (Repository, func(...string) string) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) string {
		t.Helper()
		out, err := run(context.Background(), nil, append([]string{"-C", dir}, args...)...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	git("init", "--quiet")
	for name, content := range files {
		writeFile(t, dir, name, content)
	}
	git("add", "--all")
	git("-c", "user.name=Fixture", "-c", "user.email=test@localhost", "commit", "--quiet", "--allow-empty", "-m", "base")
	return Repository{Name: "fixture", Path: dir}, git
}

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestCaptureCurrentCheckoutExcludesLinkedWorktreesAndHarnessFiles(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
	}{
		{name: "worktrees ignored", files: map[string]string{".gitignore": ".worktrees/\n"}},
		{name: "worktrees not ignored", files: map[string]string{"README": "x"}},
		{
			name:  "harness settings tracked",
			files: map[string]string{".gitignore": ".worktrees/\n", ".claude/settings.local.json": "{}"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			repo, _ := fixtureRepository(t, tc.files)
			current, err := BindCurrent(ctx, repo)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Create(ctx, repo, "issue"); err != nil {
				t.Fatal(err)
			}
			writeFile(t, repo.Path, "feature.txt", "implementation")
			writeFile(t, repo.Path, ".claude/settings.local.json", `{"changed":true}`)
			snapshot, err := current.Capture(ctx, "fixture snapshot")
			if err != nil {
				t.Fatal(err)
			}
			if len(snapshot.Files) != 1 || snapshot.Files[0].Path != "feature.txt" {
				t.Fatalf("change set = %+v", snapshot.Files)
			}
		})
	}
}

func TestSnapshotsShowWhatIsStored(t *testing.T) {
	f := newSubmoduleFixture(t)
	ctx := t.Context()
	f.sh(f.checkout.Dir, "echo stored > a; git replace -f $(git hash-object -w a) $(echo shown | git hash-object -w --stdin)")
	snapshot, err := f.checkout.Capture(ctx, "snapshot")
	if err != nil {
		t.Fatal(err)
	}
	onDisk, err := os.ReadFile(filepath.Join(f.checkout.Dir, "a"))
	if err != nil {
		t.Fatal(err)
	}
	verified, err := VerifySnapshot(ctx, f.checkout.Repository.Path, Reviewed{Base: f.checkout.Base, Snapshot: snapshot.Commit, PatchSHA256: snapshot.PatchSHA256})
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"captured patch": snapshot.Patch, "reviewer's file": string(onDisk), "delivered patch": verified} {
		if !strings.Contains(content, "stored") || strings.Contains(content, "shown") {
			t.Errorf("the %s is not what the snapshot stores: %q", name, content)
		}
	}
}

func TestCreateKeepsWorktreesOutOfTheCanonicalStatusWithoutTrackedChanges(t *testing.T) {
	ctx := context.Background()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) string {
		t.Helper()
		out, err := run(ctx, nil, append([]string{"-C", dir}, args...)...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	git("init", "--quiet")
	git("-c", "user.name=Fixture", "-c", "user.email=test@localhost", "commit", "--quiet", "--allow-empty", "-m", "base")
	repo := Repository{Name: "fixture", Path: dir}
	for range 2 {
		if _, err := Create(ctx, repo, "assignee"); err != nil {
			t.Fatal(err)
		}
	}
	if status := git("status", "--porcelain=v1", "--untracked-files=all"); status != "" {
		t.Fatalf("status of the canonical checkout = %q, want clean", status)
	}
	exclude, err := os.ReadFile(filepath.Join(dir, ".git", "info", "exclude"))
	if err != nil || strings.Count(string(exclude), worktreesExclude) != 1 {
		t.Fatalf("local exclude = %q, %v; want the worktree line once", exclude, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".gitignore")); !os.IsNotExist(err) {
		t.Fatalf("a tracked .gitignore was created: %v", err)
	}
}

func TestCreateLeavesTheLocalExcludeAloneWhenWorktreesAreAlreadyIgnored(t *testing.T) {
	ctx := context.Background()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) string {
		t.Helper()
		out, err := run(ctx, nil, append([]string{"-C", dir}, args...)...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	git("init", "--quiet")
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(".worktrees/\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git("add", ".gitignore")
	git("-c", "user.name=Fixture", "-c", "user.email=test@localhost", "commit", "--quiet", "-m", "base")
	if _, err := Create(ctx, Repository{Name: "fixture", Path: dir}, "assignee"); err != nil {
		t.Fatal(err)
	}
	exclude, err := os.ReadFile(filepath.Join(dir, ".git", "info", "exclude"))
	if err == nil && strings.Contains(string(exclude), worktreesExclude) {
		t.Fatalf("local exclude %q repeats what .gitignore already says", exclude)
	}
}

func TestCappedBufferLimitHoldsThroughIOCopy(t *testing.T) {
	strict := &cappedBuffer{limit: 10}
	if _, err := io.Copy(strict, strings.NewReader(strings.Repeat("x", 20))); !errors.Is(err, ErrPatchTooLarge) {
		t.Fatalf("io.Copy into a strict buffer = %v; want ErrPatchTooLarge", err)
	}
	if !strict.overflow || len(strict.String()) > 10 {
		t.Fatalf("strict buffer kept %d bytes, overflow %v", len(strict.String()), strict.overflow)
	}
	tail := &cappedBuffer{limit: 10, truncate: true}
	if _, err := io.Copy(tail, strings.NewReader(strings.Repeat("y", 20))); err != nil {
		t.Fatalf("io.Copy into a truncating buffer = %v", err)
	}
	if tail.String() != strings.Repeat("y", 10) {
		t.Fatalf("truncating buffer kept %q", tail.String())
	}
}

func TestCreateStartsFromTheIssueBaseBranch(t *testing.T) {
	ctx := context.Background()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git := func(dir string, args ...string) string {
		t.Helper()
		out, err := run(ctx, nil, append([]string{"-C", dir, "-c", "user.name=Fixture", "-c", "user.email=test@localhost"}, args...)...)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(out)
	}
	git(dir, "init", "--quiet", "--initial-branch=main")
	git(dir, "commit", "--quiet", "--allow-empty", "-m", "main")
	main := git(dir, "rev-parse", "HEAD")
	git(dir, "switch", "--quiet", "-c", "release/1.4")
	git(dir, "commit", "--quiet", "--allow-empty", "-m", "release")
	release := git(dir, "rev-parse", "HEAD")
	git(dir, "switch", "--quiet", "main")

	repo := Repository{ID: 1, Name: "api", Path: dir}
	current, err := Create(ctx, repo, "head")
	if err != nil || current.Base != main {
		t.Fatalf("no base branch should start from HEAD %s, got %s %v", main, current.Base, err)
	}
	if current.StartBranch != "main" {
		t.Fatalf("no base branch should record the checked-out branch as the start, got %q", current.StartBranch)
	}
	repo.BaseBranch = "release/1.4"
	based, err := Create(ctx, repo, "base")
	if err != nil || based.Base != release {
		t.Fatalf("base branch should start from %s, got %s %v", release, based.Base, err)
	}
	if based.StartBranch != "release/1.4" {
		t.Fatalf("a base branch is the start branch, got %q", based.StartBranch)
	}
	if head := git(based.Dir, "rev-parse", "HEAD"); head != release {
		t.Fatalf("worktree HEAD = %s, want %s", head, release)
	}
	if branch := git(dir, "branch", "--show-current"); branch != "main" {
		t.Fatalf("the canonical checkout moved to %s", branch)
	}

	clone, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git(clone, "clone", "--quiet", "--branch", "main", dir, ".")
	remote, err := Create(ctx, Repository{ID: 2, Name: "clone", Path: clone, BaseBranch: "release/1.4"}, "remote")
	if err != nil || remote.Base != release {
		t.Fatalf("a branch known only as origin/release/1.4 should start from %s, got %s %v", release, remote.Base, err)
	}

	git(clone, "switch", "--quiet", "--detach")
	detached, err := Create(ctx, Repository{ID: 2, Name: "clone", Path: clone}, "detached")
	if err != nil || detached.StartBranch != "" {
		t.Fatalf("a detached checkout has no start branch, got %q %v", detached.StartBranch, err)
	}

	_, err = Create(ctx, Repository{ID: 1, Name: "api", Path: dir, BaseBranch: "release/9.9"}, "missing")
	if !errors.Is(err, ErrBaseMissing) || !strings.Contains(err.Error(), "fetch it or choose another base branch") {
		t.Fatalf("missing base branch error = %v", err)
	}
	if _, err := Create(ctx, Repository{ID: 1, Name: "api", Path: dir, BaseBranch: "-bad..name"}, "unsafe"); !errors.Is(err, ErrUnsafeName) {
		t.Fatalf("unsafe base branch error = %v", err)
	}
	if ValidBranch("release/1.4") != true || ValidBranch("a..b") || ValidBranch("-x") || ValidBranch("a b") {
		t.Fatal("ValidBranch accepted or refused the wrong names")
	}
}

func TestRetireRemovesOnlyAWorktreeThatMatchesTheReviewedSnapshot(t *testing.T) {
	ctx := context.Background()
	repo, git := fixtureRepository(t, map[string]string{".gitignore": "node_modules/\n", "README.md": "v1\n"})
	checkout, err := Create(ctx, repo, "retire")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, checkout.Dir, "feature.txt", "reviewed\n")
	snapshot, err := checkout.Capture(ctx, "reviewed")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, checkout.Dir, "feature.txt", "edited after review\n")
	if err := Retire(ctx, checkout, snapshot.Commit); !errors.Is(err, ErrDirty) {
		t.Fatalf("a worktree with undelivered changes must be kept, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(checkout.Dir, "feature.txt")); err != nil {
		t.Fatalf("the undelivered change is gone: %v", err)
	}
	writeFile(t, checkout.Dir, "feature.txt", "reviewed\n")
	writeFile(t, checkout.Dir, "node_modules/dep/index.js", "installed\n")
	if err := Retire(ctx, checkout, snapshot.Commit); err != nil {
		t.Fatalf("a worktree that matches the reviewed snapshot must be removed: %v", err)
	}
	if _, err := os.Stat(checkout.Dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("worktree still on disk: %v", err)
	}
	if strings.Contains(git("worktree", "list", "--porcelain"), checkout.Dir) {
		t.Fatal("Git still lists the retired worktree")
	}
	git("cat-file", "-e", snapshot.Commit+"^{commit}")
	if err := Retire(ctx, checkout, snapshot.Commit); err != nil {
		t.Fatalf("retiring an already removed worktree must be a no-op: %v", err)
	}
	if err := Retire(ctx, Checkout{Repository: repo, Dir: repo.Path}, snapshot.Commit); err == nil {
		t.Fatal("the canonical checkout must never be retired")
	}
}

func TestUncommittedListsTrackedChangesOnly(t *testing.T) {
	ctx := context.Background()
	repo, git := fixtureRepository(t, map[string]string{"a.txt": "a\n", "b.txt": "b\n", "c.txt": "c\n"})
	if files, err := Uncommitted(ctx, repo.Path); err != nil || len(files) != 0 {
		t.Fatalf("a clean checkout = %q, %v", files, err)
	}
	if _, err := Create(ctx, repo, "uncommitted"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, repo.Path, "a.txt", "edited\n")
	writeFile(t, repo.Path, "untracked.txt", "new\n")
	git("mv", "b.txt", "renamed.txt")
	// A changed time makes git status want to refresh the index, which would
	// take the lock a person's own git command needs.
	touched := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(repo.Path, "c.txt"), touched, touched); err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(repo.Path, ".git", "index")
	before, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	files, err := Uncommitted(ctx, repo.Path)
	if err != nil || !slices.Equal(files, []string{"a.txt", "renamed.txt"}) {
		t.Fatalf("Uncommitted = %q, %v", files, err)
	}
	if after, err := os.ReadFile(index); err != nil || !bytes.Equal(before, after) {
		t.Fatalf("looking at the checkout rewrote its index (%v)", err)
	}
}

func TestSiblingLinksReachEachIssueWorktreeAndGoWithIt(t *testing.T) {
	ctx := context.Background()
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var checkouts []Checkout
	for _, name := range []string{"app", "lib"} {
		repo, _ := fixtureRepository(t, map[string]string{"README.md": name + "\n"})
		path := filepath.Join(parent, name)
		if err := os.Rename(repo.Path, path); err != nil {
			t.Fatal(err)
		}
		checkout, err := Create(ctx, Repository{Name: name, Path: path}, "ae-fix")
		if err != nil {
			t.Fatal(err)
		}
		if filepath.Base(checkout.Dir) != name || filepath.Base(filepath.Dir(filepath.Dir(checkout.Dir))) != ".worktrees" {
			t.Fatalf("worktree %s is not <repo>/.worktrees/<label>/%s", checkout.Dir, name)
		}
		checkouts = append(checkouts, checkout)
	}
	if err := LinkSiblings(checkouts); err != nil {
		t.Fatal(err)
	}
	if err := LinkSiblings(checkouts); err != nil {
		t.Fatalf("linking again must be a no-op: %v", err)
	}
	for i, c := range checkouts {
		other := checkouts[1-i]
		got, err := os.ReadFile(filepath.Join(c.Dir, "..", other.Repository.Name, "README.md"))
		if err != nil || string(got) != other.Repository.Name+"\n" {
			t.Fatalf("../%s from %s reads %q, %v", other.Repository.Name, c.Repository.Name, got, err)
		}
	}
	container := filepath.Dir(checkouts[0].Dir)
	if err := Discard(ctx, checkouts[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(container); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the worktree's folder and its links stay after Discard: %v", err)
	}
	if _, err := os.Stat(filepath.Join(checkouts[1].Dir, "README.md")); err != nil {
		t.Fatalf("discarding one worktree touched its sibling: %v", err)
	}
}
