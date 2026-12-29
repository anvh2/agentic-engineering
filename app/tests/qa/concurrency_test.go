package qa_test

import (
	"context"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// Two issues that both work in the current checkout of the same
// repositories must never run agents in the same directory at once.
func TestTwoCurrentCheckoutIssuesNeverShareTheCheckout(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Policy: models.WorkspacePolicyCurrent})
	second := f.AddIssue(t, f.Project, "SECOND")
	if _, err := f.SQL(t).Exec(`UPDATE issues SET workspace_policy = ? WHERE id = ?`, string(models.WorkspacePolicyCurrent), second); err != nil {
		t.Fatal(err)
	}
	started := make(chan agent.TurnSpec, 1)
	f.AssigneeAdapter().Queue(f.Hang(nil, started))
	f.Start(t)
	select {
	case <-started:
	case <-time.After(60 * time.Second):
		t.Fatal("first issue never started")
	}

	f.StartIssue(t, second, false)
	view := f.WaitIssueIdle(t, second)
	if view.Phase == models.ExecutionPhaseInReview || view.Phase == models.ExecutionPhaseRunning {
		t.Fatalf("second issue ran in the checkout the first issue is using: %s", view.Phase)
	}
	if got := len(f.AssigneeAdapter().Specs()); got != 1 {
		t.Fatalf("%d assignee turns launched, want only the first issue's", got)
	}
	t.Logf("second issue: phase %s, error %q", view.Phase, view.Metadata.Error)
	if _, err := f.Service.Stop(context.Background(), f.IssueID); err != nil {
		t.Fatal(err)
	}
	f.WaitIdle(t)
}
