package execution_test

import (
	"context"
	"errors"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// Checklist "deactivated agent assigned to an issue": a deactivated agent keeps
// its assignment on record, but an execution never starts with it; the start is
// refused before any turn runs.
func TestDeactivatedAgentCannotStartAnExecution(t *testing.T) {
	ctx := context.Background()
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	issue, err := f.DB.WorkingIssue(ctx, f.IssueID)
	if err != nil {
		t.Fatal(err)
	}
	for _, agent := range []string{issue.Assignee, issue.Reviewer} {
		if err := f.DB.SetTeamAgentActive(ctx, agent, false); err != nil {
			t.Fatal(err)
		}
		if _, err := f.Service.Start(ctx, workflowapi.StartRequest{IssueID: f.IssueID}); !errors.Is(err, erp.IssueAssignmentRequired) {
			t.Fatalf("start with deactivated agent %s: %v", agent, err)
		}
		if n := len(f.AssigneeAdapter().Specs()) + len(f.ReviewerAdapter().Specs()); n != 0 {
			t.Fatalf("%d native turns ran for a refused start", n)
		}
		stored, err := f.DB.WorkingIssue(ctx, f.IssueID)
		if err != nil || stored.Assignee != issue.Assignee || stored.Reviewer != issue.Reviewer {
			t.Fatalf("refused start changed the assignment: %+v %v", stored, err)
		}
		if err := f.DB.SetTeamAgentActive(ctx, agent, true); err != nil {
			t.Fatal(err)
		}
	}
}
