package workspace

import (
	"context"
	"os"
	"path/filepath"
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
