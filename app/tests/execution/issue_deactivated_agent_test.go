package execution_test

import (
	"context"
	"errors"
	"testing"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

func TestDeactivatedAgentCannotStartAnExecution(t *testing.T) {
	ctx := context.Background()
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	issue, err := f.DB.Issue(ctx, f.IssueID)
	if err != nil {
		t.Fatal(err)
	}
	for _, agentID := range []int64{*issue.AssigneeID, *issue.ReviewerID} {
		if err := f.Agents.SetAgentStatus(ctx, agentID, models.AgentStatusInactive); err != nil {
			t.Fatal(err)
		}
		if _, err := f.Service.Start(ctx, executionapi.StartRequest{IssueID: f.IssueID}); !errors.Is(err, erp.IssueAssignmentRequired) {
			t.Fatalf("start with deactivated agent %d: %v", agentID, err)
		}
		if n := len(f.AssigneeAdapter().Specs()) + len(f.ReviewerAdapter().Specs()); n != 0 {
			t.Fatalf("%d native turns ran for a refused start", n)
		}
		stored, err := f.DB.Issue(ctx, f.IssueID)
		if err != nil || *stored.AssigneeID != *issue.AssigneeID || *stored.ReviewerID != *issue.ReviewerID {
			t.Fatalf("refused start changed the assignment: %+v %v", stored, err)
		}
		if err := f.Agents.SetAgentStatus(ctx, agentID, models.AgentStatusActive); err != nil {
			t.Fatal(err)
		}
	}
}
