package execution_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
	"github.com/anvh2/agentic-engineering/app/internal/service/issues"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// Regression scenarios for AEP-08 Attempt 2, where criteria only the Director
// could verify kept the reviewer and the assignee in a revision loop until the
// rounds ran out (7 turns for a 35-line Markdown file). AgentMock only: these
// prove the runtime's decisions, not any native harness behaviour.

// A list of criteria with a Director note beside it, as AEP-08 wrote them. The
// note is context; AC-3 needs the owner's own evidence.
const ownerCriteria = "- [ ] Both files are updated.\n- [ ] The test command passes.\n- [ ] The live run used exactly 4 turns.\n\nRuntime criteria are verified by the owner after execution."

const ownerPendingEntry = `{"id":"AC-3","status":"BLOCKED","blocker":"OWNER_VERIFICATION","evidence":"turn counts live in the owner's database, outside the review worktree"}`

func artifactPassed() string {
	return `{"id":"AC-1","status":"PASSED","evidence":"both files changed in the snapshot"},` +
		`{"id":"AC-2","status":"PASSED","evidence":"go test passed","command":"go test ./..."}`
}

func purposesOf(view issues.Execution) []string {
	var out []string
	for _, run := range view.Runs {
		out = append(out, run.Purpose)
	}
	return out
}

// The reviewer approves the artifact and leaves the owner's criterion to the
// Director. No follow-up turn hunts for evidence it cannot reach; the execution
// waits for the Director, the criterion stays BLOCKED (never PASSED), and the
// acceptance record names it as verified by the Director, not the reviewer.
func TestApprovalWithOwnerCriteriaWaitsForTheDirectorWithoutAFollowUp(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Criteria: ownerCriteria})
	kind := kindOf(f.Harnesses.ReviewerHarness)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, "["+artifactPassed()+","+ownerPendingEntry+"]", passingTests(kind)))
	f.Start(t)
	view := f.Wait(t, issues.PhaseInReview)

	if got := purposesOf(view); !slices.Equal(got, []string{"implement", "review"}) {
		t.Fatalf("no follow-up turn may ask for owner evidence: %v", got)
	}
	if view.ApprovedReview == "" || view.ReviewRounds != 1 || len(view.Verification) != 3 {
		t.Fatalf("approved=%q rounds=%d verification=%+v", view.ApprovedReview, view.ReviewRounds, view.Verification)
	}
	if v := view.Verification[2]; v.ID != "AC-3" || v.Status != "BLOCKED" || v.Blocker != issues.BlockerOwner {
		t.Fatalf("the owner's criterion must stay unestablished: %+v", v)
	}
	if !slices.ContainsFunc(view.Activity, func(a issues.Activity) bool {
		return strings.Contains(a.Text, "AC-3 need the Director's own verification")
	}) {
		t.Fatalf("the Director must be told what is left to verify: %+v", view.Activity)
	}

	accepted, err := f.Service.Accept(context.Background(), f.IssueID, "turn count checked in SQLite")
	if err != nil || accepted.Phase != issues.PhaseAccepted {
		t.Fatalf("accept: %v %s", err, accepted.Phase)
	}
	tasks, err := f.Core.ListTasks(context.Background(), accepted.ObjectiveID)
	if err != nil || len(tasks) != 1 || tasks[0].Status != core.TaskAccepted ||
		!strings.Contains(tasks[0].Summary, "Verified by the Director, not the reviewer: AC-3.") {
		t.Fatalf("the acceptance record must say who verified AC-3: %+v %v", tasks, err)
	}
}

// The reviewer requests changes only because the owner's evidence is out of
// its reach. That is not a defect: no round is used, nothing goes back to the
// assignee, and the execution stops with a code that tells the Director what
// to do. Attempt 2 instead revised the Markdown file twice.
func TestRejectionForOwnerEvidenceOnlyPausesInsteadOfRevising(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Criteria: ownerCriteria})
	kind := kindOf(f.Harnesses.ReviewerHarness)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictChangesRequested, "["+artifactPassed()+","+ownerPendingEntry+"]", passingTests(kind)))
	f.Start(t)
	paused := f.Wait(t, issues.PhaseFailed)

	if paused.Error != erp.IssueOwnerVerification.Error() || paused.ReviewRounds != 0 {
		t.Fatalf("error=%q rounds=%d", paused.Error, paused.ReviewRounds)
	}
	if got := purposesOf(paused); !slices.Equal(got, []string{"implement", "review"}) {
		t.Fatalf("no revision may be requested for evidence the agents cannot reach: %v", got)
	}
	if !slices.ContainsFunc(paused.Activity, func(a issues.Activity) bool {
		return strings.Contains(a.Text, "Review blocked, not a defect (OWNER_VERIFICATION): AC-3")
	}) {
		t.Fatalf("the classification must be recorded: %+v", paused.Activity)
	}
}

// A genuine defect still goes back to the assignee, even beside an owner
// criterion: the Director's criterion never shields an actionable finding.
func TestActionableDefectBesideOwnerCriteriaStillRevises(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Criteria: ownerCriteria})
	kind := kindOf(f.Harnesses.ReviewerHarness)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictChangesRequested,
		`[{"id":"AC-1","status":"BLOCKED","blocker":"IMPLEMENTATION_DEFECT","evidence":"the documented command runs no tests"},`+
			`{"id":"AC-2","status":"PASSED","evidence":"go test passed","command":"go test ./..."},`+ownerPendingEntry+`]`, passingTests(kind)))
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, "["+artifactPassed()+","+ownerPendingEntry+"]", passingTests(kind)))
	f.Start(t)
	view := f.Wait(t, issues.PhaseInReview)

	if got := purposesOf(view); !slices.Equal(got, []string{"implement", "review", "revise", "review"}) {
		t.Fatalf("an actionable defect must be revised once, then approved: %v", got)
	}
	if view.ReviewRounds != 2 || view.ApprovedReview == "" {
		t.Fatalf("rounds=%d approved=%q", view.ReviewRounds, view.ApprovedReview)
	}
}

// Mandatory criteria are not bypassed: an approval that leaves a criterion the
// reviewer can check unestablished is still sent back once, asking only for
// that criterion, and still fails if the second approval is incomplete too.
func TestOwnerCriteriaDoNotExcuseAnUnverifiedReviewerCriterion(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Criteria: ownerCriteria})
	unverified := `[{"id":"AC-1","status":"PASSED","evidence":"both files changed"},` +
		`{"id":"AC-2","status":"UNVERIFIED","evidence":"did not run the tests","command":"go test ./..."},` + ownerPendingEntry + `]`
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, unverified, nil))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, unverified, nil))
	f.Start(t)
	failed := f.Wait(t, issues.PhaseFailed)

	if got := purposesOf(failed); !slices.Equal(got, []string{"implement", "review", "complete verification"}) {
		t.Fatalf("the reviewer's own criterion gets one follow-up: %v", got)
	}
	if failed.Error != erp.IssueUnverified.Error() || failed.ApprovedReview != "" {
		t.Fatalf("an unverified reviewer criterion must still fail the approval: %q %q", failed.Error, failed.ApprovedReview)
	}
	prompt := f.ReviewerAdapter().Specs()[1].Prompt
	if !strings.Contains(prompt, "AC-2") || strings.Contains(prompt, "AC-3") {
		t.Fatalf("the follow-up asks only for what the reviewer can establish: %s", prompt)
	}
}
