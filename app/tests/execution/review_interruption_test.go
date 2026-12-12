package execution_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// Checklist "Stop during review" and "restart recovery while Reviewing": the
// submitted change survives a halted review, and Retry reviews that change
// instead of losing it. Quitting the application stops a running execution
// the same way the Director's Stop does; a crash is covered by the recovery
// tests.
func TestStopOrRestartDuringReviewKeepsTheChangeForRetry(t *testing.T) {
	for _, tc := range []struct {
		name    string
		restart bool
		halted  workflowapi.Phase
	}{
		{name: "stop", halted: workflowapi.PhaseStopped},
		{name: "restart", restart: true, halted: workflowapi.PhaseStopped},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := execfixture.New(t, execfixture.Options{Description: testCriteria, Heartbeat: 10 * time.Millisecond})
			started := make(chan agent.TurnSpec, 1)
			f.AssigneeAdapter().Queue(f.Implement(change))
			f.ReviewerAdapter().Queue(f.Hang(nil, started))
			f.Start(t)
			<-started
			implemented := f.AssigneeAdapter().Specs()[0]

			if tc.restart {
				f.Restart(t)
			} else if _, err := f.Service.Stop(f.IssueID); err != nil {
				t.Fatal(err)
			}
			halted := f.Wait(t, tc.halted)
			if len(halted.Runs) != 2 || halted.Runs[0].State != "SUCCEEDED" || halted.Runs[1].Duty != "REVIEWER" || halted.Runs[1].State != "INTERRUPTED" {
				t.Fatalf("halted runs: %+v", halted.Runs)
			}
			if got, err := os.ReadFile(filepath.Join(implemented.Workdir, "hello.txt")); err != nil || string(got) != change["0/hello.txt"] {
				t.Fatalf("the submitted change was lost: %q %v", got, err)
			}

			// Retry goes back to the review of the submitted change; the
			// assignee is not asked to implement it again.
			f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(agent.Codex)))
			f.Start(t)
			view := f.Wait(t, workflowapi.PhaseInReview)
			reviews := f.ReviewerAdapter().Specs()
			if view.Attempt != 2 || len(f.AssigneeAdapter().Specs()) != 1 || len(reviews) != 2 || reviews[1].Workdir != reviews[0].Workdir {
				t.Fatalf("retry: attempt=%d assignee turns=%d reviewer turns=%d", view.Attempt, len(f.AssigneeAdapter().Specs()), len(reviews))
			}
		})
	}
}
