package execution_test

import (
	"context"
	"errors"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// D-06: one agent cannot review its own work. Saving such an issue is refused,
// and a record that reached the store another way is refused at start, before
// any turn runs.
func TestAssigneeAndReviewerMustBeDifferentAgents(t *testing.T) {
	ctx := context.Background()
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	issue, err := f.DB.WorkingIssue(ctx, f.IssueID)
	if err != nil {
		t.Fatal(err)
	}
	if issue.Assignee == "" || issue.Assignee == issue.Reviewer {
		t.Fatalf("fixture assignment: %q / %q", issue.Assignee, issue.Reviewer)
	}

	same := issue
	same.Reviewer = issue.Assignee
	if _, err := f.Work.Save(ctx, same); !errors.Is(err, erp.IssueAssignmentRequired) {
		t.Fatalf("save with one agent in both roles: %v", err)
	}
	stored, err := f.DB.WorkingIssue(ctx, f.IssueID)
	if err != nil || stored.Reviewer != issue.Reviewer {
		t.Fatalf("refused save changed the reviewer to %q (%v)", stored.Reviewer, err)
	}

	// The record is changed directly in the store, as the dev bridge could.
	if err := f.DB.SaveWorkingIssue(ctx, same); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Service.Start(ctx, workflowapi.StartRequest{IssueID: f.IssueID}); !errors.Is(err, erp.IssueAssignmentRequired) {
		t.Fatalf("start with one agent in both roles: %v", err)
	}
	if n := len(f.AssigneeAdapter().Specs()) + len(f.ReviewerAdapter().Specs()); n != 0 {
		t.Fatalf("%d native turns ran for a refused start", n)
	}
}
