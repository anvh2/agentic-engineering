//go:build qarepro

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

// QA-003: the issue's base is whatever the canonical checkout had checked
// out when it started, but the delivery target is whatever it has checked
// out at delivery time. Nothing ties the two together, so switching branch
// in the canonical checkout while an issue runs points delivery at a branch
// that does not contain the base: the pull request would carry every commit
// of the other branch.
func TestQA003DeliveryTargetMatchesTheIssueBase(t *testing.T) {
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
	ancestor := exec.Command("git", "-C", repo, "merge-base", "--is-ancestor", checkout.Base, "refs/heads/"+target).Run() == nil
	if !ancestor {
		t.Fatalf("delivery would target %q, which does not contain the issue base %s (from feature/payments); "+
			"the target must be the branch the issue started from, or delivery must be blocked", target, strings.TrimSpace(checkout.Base)[:8])
	}
}
