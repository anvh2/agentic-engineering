package execution_test

import (
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

func TestRetryAfterExhaustedReviewRoundsGetsFreshRounds(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	for _, content := range []string{"one\n", "two\n", "three\n"} {
		f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": content}))
		f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, `[]`, nil))
	}
	f.Start(t)
	exhausted := f.Wait(t, models.ExecutionPhaseFailed)
	if exhausted.Metadata.ReviewRounds != 3 {
		t.Fatalf("rounds before retry = %d", exhausted.Metadata.ReviewRounds)
	}

	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, `[]`, nil))
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(execfixture.KindOf(f.Harnesses.ReviewerHarness))))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseInReview)
	if view.Attempt != 2 || view.Metadata.ReviewRounds != 2 {
		t.Fatalf("attempt=%d rounds=%d", view.Attempt, view.Metadata.ReviewRounds)
	}
	if len(f.Reviews(t, view.IssueID)) < 4 {
		t.Fatalf("historical reviews were not kept: %d", len(f.Reviews(t, view.IssueID)))
	}
}
