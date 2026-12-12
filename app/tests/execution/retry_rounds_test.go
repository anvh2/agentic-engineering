package execution_test

import (
	"testing"

	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// A retry after exhausted review rounds must get a full set of rounds again.
// Before the fix the counter survived the retry, so the first rejection of the
// new attempt failed the execution immediately (audit finding F-01).
func TestRetryAfterExhaustedReviewRoundsGetsFreshRounds(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	for _, content := range []string{"one\n", "two\n", "three\n"} {
		f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": content}))
		f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictChangesRequested, `[]`, nil))
	}
	f.Start(t)
	exhausted := f.Wait(t, workflowapi.PhaseFailed)
	if exhausted.ReviewRounds != 3 {
		t.Fatalf("rounds before retry = %d", exhausted.ReviewRounds)
	}

	// Attempt 2: one rejection must still leave room for a revision and approval.
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictChangesRequested, `[]`, nil))
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(kindOf(f.Harnesses.ReviewerHarness))))
	f.Start(t)
	view := f.Wait(t, workflowapi.PhaseInReview)
	if view.Attempt != 2 || view.ReviewRounds != 2 {
		t.Fatalf("attempt=%d rounds=%d", view.Attempt, view.ReviewRounds)
	}
	if len(view.Reviews) < 4 {
		t.Fatalf("historical reviews were not kept: %d", len(view.Reviews))
	}
}
