package qa_test

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// Regression for QA-003 (fixed in 54989aa by blocking): an issue with no
// base branch starts from whatever the canonical checkout had checked out,
// and delivery targets whatever is checked out at delivery time. If the
// Owner switched branch in between, a pull request would carry every commit
// of the other branch. The delivery plan now blocks a pull request when the
// target does not hold the issue's base, using workspace.Contains; this
// checks Contains against real Git in exactly that situation.
func TestQA003PullRequestTargetWithoutTheIssueBaseIsDetected(t *testing.T) {
	ctx := context.Background()
	repo := filepath.Join(t.TempDir(), "api")
	execfixture.InitRepository(t, repo, map[string]string{"README.md": "v1\n"})
	execfixture.Git(t, repo, "branch", "-M", "main")
	execfixture.Git(t, repo, "checkout", "-q", "-b", "feature/payments")
	writeTree(t, repo, map[string]string{"payments.go": "package api\n"})
	execfixture.Git(t, repo, "add", ".")
	execfixture.Git(t, repo, "-c", "user.name=Dev", "-c", "user.email=dev@localhost", "commit", "-q", "-m", "wip payments")

	checkout, err := workspace.Create(ctx, workspace.Repository{ID: 1, Name: "api", Path: repo}, "ae-qa")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = workspace.Discard(context.Background(), checkout) })

	// The developer switches the main checkout back to main while the issue runs.
	execfixture.Git(t, repo, "checkout", "-q", "main")

	target, err := workspace.TargetBranch(ctx, repo)
	if err != nil {
		t.Fatal(err)
	}
	holds, err := workspace.Contains(ctx, repo, checkout.Base, target)
	if err != nil {
		t.Fatal(err)
	}
	if holds {
		t.Fatalf("Contains says %q holds the issue base %s from feature/payments; the pull request would not be blocked", target, strings.TrimSpace(checkout.Base)[:8])
	}
	if holds, err := workspace.Contains(ctx, repo, checkout.Base, "feature/payments"); err != nil || !holds {
		t.Fatalf("Contains(feature/payments) = %v, %v; the branch the issue started from holds its base", holds, err)
	}
	if exec.Command("git", "-C", repo, "merge-base", "--is-ancestor", checkout.Base, "refs/heads/feature/payments").Run() != nil {
		t.Fatal("test setup: feature/payments must hold the base")
	}
}
