package execution_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
	"github.com/google/uuid"
)

const (
	ac1Failed = `[{"id":"AC-1","status":"FAILED","evidence":"lib.txt still holds the old version"},` +
		`{"id":"AC-2","status":"PASSED","evidence":"go test passed","command":"go test ./..."}]`
	bothFailed = `[{"id":"AC-1","status":"FAILED","evidence":"lib.txt still holds the old version"},` +
		`{"id":"AC-2","status":"FAILED","evidence":"the test command runs no package"}]`
	ac2MissingEvidence = `[{"id":"AC-1","status":"FAILED","evidence":"lib.txt still holds the old version"},` +
		`{"id":"AC-2","status":"BLOCKED","blocker":"MISSING_EVIDENCE","evidence":"the handoff cites no test run"}]`
	disputeHandoff = "Kept the change.\nDISPUTE: AC-1 lib.txt already holds v2; `cat 1/lib.txt` prints v2."
	unchangedNote  = "The content is unchanged since your last request for changes"
)

func resubmit(handoff string, events []agent.Event) agentmock.Response {
	return agentmock.Response{
		Events: events,
		Result: agent.TurnResult{FinalText: handoff},
		Do: func(_ context.Context, spec agent.TurnSpec) error {
			return execfixture.WriteFiles(spec, change)
		},
	}
}

func summaries(t *testing.T, f *execfixture.Fixture, issueID int64) []string {
	t.Helper()
	var out []string
	for _, note := range f.Notes(t, issueID) {
		if note.Kind == "summary" {
			out = append(out, note.Text)
		}
	}
	return out
}

func onlySummary(t *testing.T, f *execfixture.Fixture, view executionapi.Execution) string {
	t.Helper()
	got := summaries(t, f, view.IssueID)
	if len(got) != 1 {
		t.Fatalf("one summary per outcome, got %d: %q", len(got), got)
	}
	return got[0]
}

func requireContains(t *testing.T, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in:\n%s", want, text)
		}
	}
}

func TestS1DisputeTheReviewerAcceptsEndsInApproval(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	reviewer := execfixture.KindOf(f.Harnesses.ReviewerHarness)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, ac1Failed, passingTests(reviewer)))
	f.AssigneeAdapter().Queue(resubmit(disputeHandoff, nil))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(reviewer)))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseInReview)

	if got := purposesOf(view); !slices.Equal(got, []string{"implement", "review", "revise", "review"}) {
		t.Fatalf("runs = %v", got)
	}
	if view.Metadata.ReviewRounds != 2 || view.Metadata.ApprovedReview == "" {
		t.Fatalf("rounds=%d approved=%q", view.Metadata.ReviewRounds, view.Metadata.ApprovedReview)
	}
	if revise := f.AssigneeAdapter().Specs()[1].Prompt; !strings.Contains(revise, `"DISPUTE:"`) || !strings.Contains(revise, "need not change code only to satisfy a preference") {
		t.Fatalf("the assignee must be told it may dispute: %s", revise)
	}
	if review := f.ReviewerAdapter().Specs()[1].Prompt; !strings.Contains(review, unchangedNote) || !strings.Contains(review, "withdraw the finding") {
		t.Fatalf("the reviewer must be told to weigh the dispute: %s", review)
	}
	requireContains(t, onlySummary(t, f, view), "Outcome: IN_REVIEW", "Review rounds: 2 of 3",
		"Director: review the approved change, then accept it or comment with guidance")
}

func TestS2DisputeTheReviewerKeepsEscalatesAfterOneExchange(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	reviewer := execfixture.KindOf(f.Harnesses.ReviewerHarness)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, ac1Failed, passingTests(reviewer)))
	f.AssigneeAdapter().Queue(resubmit(disputeHandoff, nil))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, ac1Failed, passingTests(reviewer)))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseFailed)

	if view.Metadata.Error != erp.IssueReviewUnresolved.Error() || view.Metadata.ReviewRounds != 2 {
		t.Fatalf("error=%q rounds=%d", view.Metadata.Error, view.Metadata.ReviewRounds)
	}
	if got := purposesOf(view); !slices.Equal(got, []string{"implement", "review", "revise", "review"}) {
		t.Fatalf("no further turn may continue the argument: %v", got)
	}
	if !slices.ContainsFunc(f.Notes(t, view.IssueID), func(a execfixture.Note) bool {
		return strings.HasPrefix(a.Text, "Escalated to the Director: the assignee disputed the findings")
	}) {
		t.Fatalf("the escalation must be logged: %+v", f.Notes(t, view.IssueID))
	}
	requireContains(t, onlySummary(t, f, view),
		"Outcome: FAILED: "+erp.IssueReviewUnresolved.Error(), "Review rounds: 2 of 3",
		"Completed: 4 turns (implement 1, review 2, revise 1)", "changed 1 files: hello.txt",
		"Unresolved findings (latest review requesting changes): Findings for CHANGES_REQUESTED.",
		"Disagreement. Assignee: DISPUTE: AC-1 lib.txt already holds v2",
		"Reviewer, keeping its findings after weighing the dispute: Findings for CHANGES_REQUESTED.",
		"Director: "+erp.IssueReviewUnresolved.Error(), "Usage:")
}

func TestS3UnchangedResubmissionWithoutADisputeIsNoProgress(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	reviewer := execfixture.KindOf(f.Harnesses.ReviewerHarness)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, ac1Failed, passingTests(reviewer)))
	f.AssigneeAdapter().Queue(resubmit("Resubmitted.", nil))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, ac1Failed, passingTests(reviewer)))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseFailed)

	if view.Metadata.Error != erp.IssueReviewUnresolved.Error() || len(view.Runs) != 4 {
		t.Fatalf("error=%q runs=%d", view.Metadata.Error, len(view.Runs))
	}
	summary := onlySummary(t, f, view)
	requireContains(t, summary, "No progress: the content is unchanged", "disputes no finding", "Assignee's latest handoff: Handoff: snapshot ", "Resubmitted.")
	if strings.Contains(summary, "Disagreement") {
		t.Fatalf("no dispute was written, so none may be reported: %s", summary)
	}
}

func TestS4NewFindingOnUnchangedContentEscalates(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	reviewer := execfixture.KindOf(f.Harnesses.ReviewerHarness)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, ac1Failed, passingTests(reviewer)))
	f.AssigneeAdapter().Queue(resubmit("Resubmitted.", nil))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, bothFailed, nil))
	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "fixed\n"}))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(reviewer)))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseFailed)

	if got := purposesOf(view); !slices.Equal(got, []string{"implement", "review", "revise", "review"}) {
		t.Fatalf("a new finding must go back to the assignee: %v", got)
	}
}

func TestNewEvidenceWithoutACodeChangeStillEscalates(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	reviewer, assignee := execfixture.KindOf(f.Harnesses.ReviewerHarness), execfixture.KindOf(f.Harnesses.AssigneeHarness)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, ac2MissingEvidence, nil))
	f.AssigneeAdapter().Queue(resubmit("Ran go test ./...: ok.", passingTests(assignee)))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, ac1Failed, passingTests(reviewer)))
	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "fixed\n"}))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(reviewer)))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseFailed)

	if got := purposesOf(view); !slices.Equal(got, []string{"implement", "review", "revise", "review"}) {
		t.Fatalf("resolved evidence is progress: %v", got)
	}
}

func TestNewEvidenceThatResolvesNothingIsReportedAndEscalated(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	reviewer, assignee := execfixture.KindOf(f.Harnesses.ReviewerHarness), execfixture.KindOf(f.Harnesses.AssigneeHarness)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, ac1Failed, passingTests(reviewer)))
	f.AssigneeAdapter().Queue(resubmit("Ran go test ./...: ok.", passingTests(assignee)))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, ac1Failed, passingTests(reviewer)))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseFailed)

	if view.Metadata.Error != erp.IssueReviewUnresolved.Error() {
		t.Fatalf("error = %q", view.Metadata.Error)
	}
	requireContains(t, onlySummary(t, f, view), "No progress", "The assignee ran 1 passing test commands without changing the code; the reviewer still requested changes.")
}

func TestS5ExhaustedRoundsEndWithAnActionableSummary(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	reviewer := execfixture.KindOf(f.Harnesses.ReviewerHarness)
	for _, content := range []string{"one\n", "two\n", "three\n"} {
		f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": content}))
		f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, ac1Failed, passingTests(reviewer)))
	}
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseFailed)

	if view.Metadata.Error != erp.IssueReviewRounds.Error() {
		t.Fatalf("error = %q", view.Metadata.Error)
	}
	requireContains(t, onlySummary(t, f, view), "Review rounds: 3 of 3",
		"Unresolved findings (latest review requesting changes): Findings for CHANGES_REQUESTED.",
		"Director: "+erp.IssueReviewRounds.Error())
}

func TestS6PausesAndBudgetStopsEndWithASummary(t *testing.T) {
	t.Run("hard budget", func(t *testing.T) {
		f := execfixture.New(t, execfixture.Options{Description: testCriteria})
		f.SetBudget(t, 4, "HARD")
		f.AssigneeAdapter().Queue(f.Implement(change, cumulativeUsage(execfixture.KindOf(f.Harnesses.AssigneeHarness), 100, 10, ptr(0.05))))
		f.Start(t)
		view := f.Wait(t, models.ExecutionPhaseFailed)
		if view.Metadata.Error != erp.IssueBudgetReached.Error() {
			t.Fatalf("error = %q, want the budget code", view.Metadata.Error)
		}
		requireContains(t, onlySummary(t, f, view),
			"Director: "+erp.IssueBudgetReached.Error(), "input 100 tokens", "reported by 1 of 1 turns.")
	})
}

func TestRetryAfterNoProgressIsNotJudgedByTheStaleRejection(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	reviewer := execfixture.KindOf(f.Harnesses.ReviewerHarness)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, ac1Failed, passingTests(reviewer)))
	f.AssigneeAdapter().Queue(resubmit("Resubmitted.", nil))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, ac1Failed, passingTests(reviewer)))
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseFailed)

	f.AssigneeAdapter().Queue(resubmit("Resubmitted after the Director's guidance.", nil))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, ac1Failed, passingTests(reviewer)))
	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "fixed\n"}))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(reviewer)))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseInReview)

	if got := purposesOf(view)[4:]; view.Attempt != 2 || !slices.Equal(got, []string{"revise", "review", "revise", "review"}) {
		t.Fatalf("attempt=%d runs after retry=%v", view.Attempt, got)
	}
	got := summaries(t, f, view.IssueID)
	if len(got) != 2 || !strings.Contains(got[0], "attempt 1. Outcome: FAILED") || !strings.Contains(got[1], "attempt 2. Outcome: IN_REVIEW") {
		t.Fatalf("one summary per outcome: %q", got)
	}
}

func TestEscalationResumeKeepsItsRoundsAndDropsTheStaleRejection(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	reviewer := execfixture.KindOf(f.Harnesses.ReviewerHarness)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, ac1Failed, passingTests(reviewer)))
	f.AssigneeAdapter().Queue(resubmit(disputeHandoff, nil))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, ac1Failed, passingTests(reviewer)))
	f.Start(t)
	if view := f.Wait(t, models.ExecutionPhaseFailed); view.Metadata.Cause != models.ExecutionCauseEscalation || view.Metadata.ReviewRounds != 2 {
		t.Fatalf("cause %q, rounds %d", view.Metadata.Cause, view.Metadata.ReviewRounds)
	}

	if _, err := f.Service.Comment(context.Background(), f.IssueID, uuid.NewString(), "@dev explain why lib.txt is right, with the command output"); err != nil {
		t.Fatal(err)
	}
	f.AssigneeAdapter().Queue(resubmit("Resubmitted after the Director's guidance.", nil))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, ac1Failed, passingTests(reviewer)))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseFailed)

	if got := purposesOf(view)[4:]; view.Attempt != 2 || !slices.Equal(got, []string{"revise", "review"}) {
		t.Fatalf("attempt=%d runs after the resume=%v", view.Attempt, got)
	}
	if view.Metadata.Error != erp.IssueReviewRounds.Error() || view.Metadata.ReviewRounds != 3 || view.Metadata.Cause != "" {
		t.Fatalf("error %q, rounds %d, cause %q", view.Metadata.Error, view.Metadata.ReviewRounds, view.Metadata.Cause)
	}
	got := summaries(t, f, view.IssueID)
	if len(got) != 2 || !strings.Contains(got[0], "attempt 1. Outcome: FAILED") || !strings.Contains(got[1], "attempt 2. Outcome: FAILED") {
		t.Fatalf("one summary per outcome: %q", got)
	}
}

func TestSummaryIsNotRepeatedByAnAnswerOrARecovery(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	runToReview(t, f)
	f.AssigneeAdapter().Queue(f.Reply("It only changes the greeting."))
	if _, err := f.Service.Comment(context.Background(), f.IssueID, uuid.NewString(), "@dev what does this change?"); err != nil {
		t.Fatal(err)
	}
	answered := f.Wait(t, models.ExecutionPhaseInReview)
	if len(answered.Runs) != 3 {
		t.Fatalf("runs = %d", len(answered.Runs))
	}
	onlySummary(t, f, answered)

	f.Restart(t)
	onlySummary(t, f, f.Wait(t, models.ExecutionPhaseInReview))
}

func TestRuntimeReadsStoredFindingsForTheRevisionAndTheSummary(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	reviewer := execfixture.KindOf(f.Harnesses.ReviewerHarness)
	for _, content := range []string{"one\n", "two\n", "three\n"} {
		f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": content}))
		f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, ac1Failed, passingTests(reviewer)))
	}
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseFailed)

	for _, spec := range f.AssigneeAdapter().Specs()[1:] {
		requireContains(t, spec.Prompt, "Latest independent review findings", "Findings for CHANGES_REQUESTED",
			"Reviewer verification:", ac1Failed)

	}
	requireContains(t, onlySummary(t, f, view), "Unresolved findings (latest review requesting changes): Findings for CHANGES_REQUESTED.")
}

func TestBothAgentsAreAskedToCheckTheirOwnPositionFirst(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	reviewer := execfixture.KindOf(f.Harnesses.ReviewerHarness)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, ac1Failed, passingTests(reviewer)))
	f.AssigneeAdapter().Queue(resubmit(disputeHandoff, nil))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(reviewer)))
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseInReview)

	for _, prompt := range []string{f.AssigneeAdapter().Specs()[1].Prompt, f.ReviewerAdapter().Specs()[1].Prompt} {
		requireContains(t, prompt, "Before you keep a disputed technical position", "open only the on-demand documents relevant to the finding",
			"do not reread what is already in your context", "Correct your own position when the evidence supports it")
		if n := strings.Count(prompt, "Before you keep a disputed technical position"); n != 1 {
			t.Fatalf("the rule must appear once, not %d times: %s", n, prompt)
		}
	}
}
