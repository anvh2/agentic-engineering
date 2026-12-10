package workspace

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestShowPreservesDirtyReviewerAndRetainsSnapshot(t *testing.T) {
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
	reviewer, err := Create(ctx, repo, "reviewer")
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

	dirty := filepath.Join(reviewer.Dir, "untracked.txt")
	if err := os.WriteFile(dirty, []byte("review work"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := reviewer.Show(ctx, snapshot.Commit); err == nil {
		t.Fatal("expected snapshot switch to refuse a dirty worktree")
	}
	data, err := os.ReadFile(dirty)
	if err != nil || string(data) != "review work" {
		t.Fatalf("expected reviewer content to survive, got %q (%v)", data, err)
	}
	if err := os.Remove(dirty); err != nil {
		t.Fatal(err)
	}
	if err := reviewer.Show(ctx, snapshot.Commit); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(reviewer.Dir, "feature.txt"), []byte("modified in review"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := reviewer.VerifyReview(ctx, snapshot.Commit); err == nil {
		t.Fatal("dirty worktree must not pass snapshot verification")
	}
}

// fixtureRepository returns a committed repository and a Git runner for it.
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
		{name: "harness settings tracked", files: map[string]string{".gitignore": ".worktrees/\n", ".claude/settings.local.json": "{}"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			repo, _ := fixtureRepository(t, tc.files)
			current, err := BindCurrent(ctx, repo)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := CreateAt(ctx, repo, "reviewer", current.Base); err != nil {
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

// What a review and a delivery check read must be what the snapshot stores,
// whatever the repository tells Git to show in its place.
func TestSnapshotsShowWhatIsStored(t *testing.T) {
	f := newSubmoduleFixture(t)
	ctx := t.Context()
	f.sh(f.checkout.Dir, "echo stored > a; git replace -f $(git hash-object -w a) $(echo shown | git hash-object -w --stdin)")
	snapshot, err := f.checkout.Capture(ctx, "snapshot")
	if err != nil {
		t.Fatal(err)
	}
	reviewer, err := CreateAt(ctx, f.checkout.Repository, "review", f.checkout.Base)
	if err != nil {
		t.Fatal(err)
	}
	if err := reviewer.Show(ctx, snapshot.Commit); err != nil {
		t.Fatal(err)
	}
	onDisk, err := os.ReadFile(filepath.Join(reviewer.Dir, "a"))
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
