package execution_test

import (
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
	"github.com/anvh2/agentic-engineering/app/internal/service/issues"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// A review that found no defect but could not verify a criterion is an
// obstacle in the environment. It must not consume a round, must not send the
// change back to the assignee, and must leave the submitted change reviewable
// by a retry once the environment is fixed.
func TestBlockedReviewIsNotADefectAndUsesNoRound(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictChangesRequested,
		`[{"id":"AC-1","status":"PASSED","evidence":"hello.txt and lib.txt are updated"},{"id":"AC-2","status":"BLOCKED","blocker":"ENVIRONMENT_BLOCKER","evidence":"go: toolchain too old to build"}]`, nil))
	f.Start(t)
	blocked := f.Wait(t, issues.PhaseFailed)

	if blocked.Error != erp.IssueReviewBlocked.Error() {
		t.Fatalf("error = %q, want the review-blocked code", blocked.Error)
	}
	if blocked.ReviewRounds != 0 {
		t.Fatalf("a blocked review must not consume a round: %d", blocked.ReviewRounds)
	}
	var purposes []string
	for _, run := range blocked.Runs {
		purposes = append(purposes, run.Purpose)
	}
	if strings.Join(purposes, ",") != "implement,review" {
		t.Fatalf("the change must not be sent back for revision: %v", purposes)
	}
	var noted bool
	for _, a := range blocked.Activity {
		noted = noted || (a.Kind == "review" && strings.Contains(a.Text, "Review blocked, not a defect (ENVIRONMENT_BLOCKER): AC-2"))
	}
	if !noted {
		t.Fatalf("the classification must be recorded: %+v", blocked.Activity)
	}

	// After the environment is fixed a retry reviews the same change again.
	f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, verification(), passingTests(kindOf(f.Harnesses.ReviewerHarness))))
	f.Start(t)
	done := f.Wait(t, issues.PhaseInReview)
	var implements int
	for _, run := range done.Runs {
		if run.Purpose == "implement" {
			implements++
		}
	}
	if implements != 1 || done.ReviewRounds != 1 {
		t.Fatalf("a retry must only re-review: implements=%d rounds=%d", implements, done.ReviewRounds)
	}
}

// A genuine failure is still a defect: it consumes a round and goes back to the
// assignee, even when another criterion is blocked.
func TestFailedCriterionStillCountsAsADefect(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictChangesRequested,
		`[{"id":"AC-1","status":"FAILED","evidence":"lib.txt unchanged"},{"id":"AC-2","status":"BLOCKED","blocker":"ENVIRONMENT_BLOCKER","evidence":"no toolchain"}]`, nil))
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, verification(), passingTests(kindOf(f.Harnesses.ReviewerHarness))))
	f.Start(t)
	view := f.Wait(t, issues.PhaseInReview)
	if view.ReviewRounds != 2 {
		t.Fatalf("a failed criterion must use a round: %d", view.ReviewRounds)
	}
}

// A criterion that cannot be decided as written needs the Director, not another
// model turn: no round is used and no revision is requested, with its own code.
func TestAmbiguousCriterionPausesForTheDirector(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictChangesRequested,
		`[{"id":"AC-1","status":"PASSED","evidence":"updated"},{"id":"AC-2","status":"BLOCKED","blocker":"REQUIREMENT_AMBIGUITY","evidence":"two incompatible readings"}]`, nil))
	f.Start(t)
	paused := f.Wait(t, issues.PhaseFailed)
	if paused.Error != erp.IssueRequirementAmbiguous.Error() || paused.ReviewRounds != 0 || len(paused.Runs) != 2 {
		t.Fatalf("error=%q rounds=%d runs=%d", paused.Error, paused.ReviewRounds, len(paused.Runs))
	}
}

// Missing evidence and an unclassified block are things the assignee can act on:
// they are ordinary rejections that use a round and return to the assignee.
func TestMissingEvidenceAndUnclassifiedBlocksReturnToTheAssignee(t *testing.T) {
	for name, entry := range map[string]string{
		"missing evidence": `"status":"BLOCKED","blocker":"MISSING_EVIDENCE","evidence":"no test covers it"`,
		"unclassified":     `"status":"BLOCKED","evidence":"could not check"`,
	} {
		t.Run(name, func(t *testing.T) {
			f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})
			f.AssigneeAdapter().Queue(f.Implement(change))
			f.ReviewerAdapter().Queue(f.Review(core.VerdictChangesRequested, `[{"id":"AC-1","status":"PASSED","evidence":"ok"},{"id":"AC-2",`+entry+`}]`, nil))
			f.AssigneeAdapter().Queue(f.Implement(change))
			f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, verification(), passingTests(kindOf(f.Harnesses.ReviewerHarness))))
			f.Start(t)
			view := f.Wait(t, issues.PhaseInReview)
			if view.ReviewRounds != 2 {
				t.Fatalf("an actionable block must use a round: %d", view.ReviewRounds)
			}
		})
	}
}
