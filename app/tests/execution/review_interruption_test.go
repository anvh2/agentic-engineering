package execution_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

func TestStopOrRestartDuringReviewKeepsTheChangeForRetry(t *testing.T) {
	for _, tc := range []struct {
		name    string
		restart bool
		halted  models.ExecutionPhase
	}{
		{name: "stop", halted: models.ExecutionPhaseStopped},
		{name: "restart", restart: true, halted: models.ExecutionPhaseStopped},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := execfixture.New(t, execfixture.Options{Description: testCriteria})
			started := make(chan agent.TurnSpec, 1)
			f.AssigneeAdapter().Queue(f.Implement(change))
			f.ReviewerAdapter().Queue(f.Hang(nil, started))
			f.Start(t)
			<-started
			implemented := f.AssigneeAdapter().Specs()[0]

			if tc.restart {
				f.Restart(t)
			} else if _, err := f.Service.Stop(context.Background(), f.IssueID); err != nil {
				t.Fatal(err)
			}
			halted := f.Wait(t, tc.halted)
			if len(halted.Runs) != 2 || halted.Runs[0].Status != "SUCCEEDED" || halted.Runs[1].Participant.Duty != "REVIEWER" || halted.Runs[1].Status != "INTERRUPTED" {
				t.Fatalf("halted runs: %+v", halted.Runs)
			}
			if got, err := os.ReadFile(filepath.Join(implemented.Workdir, "hello.txt")); err != nil || string(got) != change["0/hello.txt"] {
				t.Fatalf("the submitted change was lost: %q %v", got, err)
			}

			f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
			f.Start(t)
			view := f.Wait(t, models.ExecutionPhaseInReview)
			reviews := f.ReviewerAdapter().Specs()
			if view.Attempt != 2 || len(f.AssigneeAdapter().Specs()) != 1 || len(reviews) != 2 || reviews[1].Workdir != reviews[0].Workdir {
				t.Fatalf("retry: attempt=%d assignee turns=%d reviewer turns=%d", view.Attempt, len(f.AssigneeAdapter().Specs()), len(reviews))
			}
		})
	}
}
