package execution_test

import (
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/service/core"
	"github.com/anvh2/agentic-engineering/app/internal/service/issues"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// withExtraCheck appends a reviewer's own standards check, which is not one of
// the issue's criteria, to a verification array.
func withExtraCheck(verification, status string) string {
	return strings.TrimSuffix(verification, "]") +
		`,{"id":"TST-12","status":"` + status + `","evidence":"race run","command":"go test ./..."}]`
}

// D-04: an approval whose criteria all passed settles in review even when the
// reviewer adds a passed check of its own, as the native Codex reviewer did in
// NT1-01. A failed extra check blocks the approval, and the reason names it.
func TestSettlementFollowsCriteriaAndReviewWithSupplementaryChecks(t *testing.T) {
	t.Run("a passed extra check settles in review", func(t *testing.T) {
		f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})
		f.AssigneeAdapter().Queue(f.Implement(change))
		f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, withExtraCheck(verification(), "PASSED"),
			passingTests(kindOf(f.Harnesses.ReviewerHarness))))
		f.Start(t)
		view := f.Wait(t, issues.PhaseInReview)
		if view.ApprovedReview == "" || len(view.Verification) != 2 {
			t.Fatalf("approved review %q, verification %+v", view.ApprovedReview, view.Verification)
		}
		for _, r := range view.Verification {
			if r.Status != "PASSED" {
				t.Fatalf("criterion %s = %s", r.ID, r.Status)
			}
		}
	})

	t.Run("a failed extra check fails with the reason shown", func(t *testing.T) {
		f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})
		f.AssigneeAdapter().Queue(f.Implement(change))
		failing := withExtraCheck(verification(), "FAILED")
		tests := passingTests(kindOf(f.Harnesses.ReviewerHarness))
		// The first approval and the one follow-up both keep the failed check.
		f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, failing, tests))
		f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, failing, tests))
		f.Start(t)
		view := f.Wait(t, issues.PhaseFailed)
		if view.ApprovedReview != "" {
			t.Fatal("a failed execution still shows an approved review")
		}
		shown := false
		for _, r := range view.Verification {
			shown = shown || r.ID == "TST-12" && r.Status == "FAILED"
		}
		if !shown {
			t.Fatalf("the blocking check is not in the verification: %+v", view.Verification)
		}
		reason := false
		for _, a := range view.Activity {
			reason = reason || strings.Contains(a.Text, "did not establish TST-12")
		}
		if !reason {
			t.Fatalf("no activity names the blocking check: %+v", view.Activity)
		}
	})
}
