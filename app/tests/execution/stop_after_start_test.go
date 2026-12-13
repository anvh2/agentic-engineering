package execution_test

import (
	"context"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

func TestStopRightAfterStartDoesNotRaceTheWorker(t *testing.T) {
	for range 30 {
		f := execfixture.New(t, execfixture.Options{Description: testCriteria})
		f.AssigneeAdapter().Queue(f.Implement(change))
		f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(execfixture.KindOf(f.Harnesses.ReviewerHarness))))
		f.Start(t)
		if _, err := f.Service.Stop(context.Background(), f.IssueID); err != nil {
			t.Fatalf("stop: %v", err)
		}
		f.WaitIdle(t)
		f.Close(t)
		f.CheckInvariants(t)
	}
}
