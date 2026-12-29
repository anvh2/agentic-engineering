package execution_test

import (
	"context"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// QA-003: an issue with no base branch starts from the branch the canonical
// checkout has checked out. Delivery must keep targeting that branch after
// the developer switches the canonical checkout to another one.
func TestDeliveryTargetsTheBranchTheIssueStartedFrom(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria, Delivery: &execfixture.Delivery{Provider: newFakeRemote()}})
	for _, repo := range f.Repos {
		execfixture.Git(t, repo, "checkout", "-q", "-b", "feature/payments")
	}
	view := reviewedChange(t, f)
	for _, r := range view.Repositories {
		if r.Checkout.StartBranch != "feature/payments" {
			t.Fatalf("%s start branch = %q, want feature/payments", r.Name, r.Checkout.StartBranch)
		}
	}
	for _, repo := range f.Repos {
		execfixture.Git(t, repo, "checkout", "-q", "-b", "elsewhere")
	}
	preview, err := f.Service.PreviewDelivery(context.Background(), f.IssueID, models.DeliveryPolicyKeepIsolated)
	if err != nil {
		t.Fatal(err)
	}
	for _, planned := range preview.Repositories {
		if planned.TargetBranch != "feature/payments" {
			t.Fatalf("%s targets %q, want the branch the issue started from", planned.Path, planned.TargetBranch)
		}
	}
}
