package execution_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models"
)

func TestKeepIsolatedDeliveryKeepsTheIssueWorktrees(t *testing.T) {
	f := deliveryFixture(t)
	reviewedChange(t, f)
	choice := policyChoice(t, f, models.DeliveryPolicyKeepIsolated)
	if _, err := f.Service.AcceptWithDelivery(context.Background(), f.IssueID, "", choice); err != nil {
		t.Fatal(err)
	}
	f.WaitIdle(t)
	for _, repo := range f.Repos {
		if worktreeCount(t, repo) != 2 {
			t.Fatalf("%s: Keep isolated must keep the issue worktree", filepath.Base(repo))
		}
	}
}
