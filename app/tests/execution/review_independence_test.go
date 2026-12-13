package execution_test

import (
	"context"
	"errors"
	"testing"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

func TestAssigneeAndReviewerMustBeDifferentAgents(t *testing.T) {
	ctx := context.Background()
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	issue, err := f.DB.Issue(ctx, f.IssueID)
	if err != nil {
		t.Fatal(err)
	}
	if issue.AssigneeID == nil || issue.ReviewerID == nil || *issue.AssigneeID == *issue.ReviewerID {
		t.Fatalf("fixture assignment: %+v", issue.Issue)
	}

	same := issue.Issue
	same.ReviewerID = issue.AssigneeID
	if _, err := f.Work.Save(ctx, same); !errors.Is(err, erp.IssueAssignmentRequired) {
		t.Fatalf("save with one agent in both roles: %v", err)
	}
	stored, err := f.DB.Issue(ctx, f.IssueID)
	if err != nil || stored.ReviewerID == nil || *stored.ReviewerID != *issue.ReviewerID {
		t.Fatalf("refused save changed the reviewer: %+v (%v)", stored.Issue, err)
	}

	if err := f.DB.UpdateIssue(ctx, same); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Service.Start(ctx, executionapi.StartRequest{IssueID: f.IssueID}); !errors.Is(err, erp.IssueAssignmentRequired) {
		t.Fatalf("start with one agent in both roles: %v", err)
	}
	if n := len(f.AssigneeAdapter().Specs()) + len(f.ReviewerAdapter().Specs()); n != 0 {
		t.Fatalf("%d native turns ran for a refused start", n)
	}
}
