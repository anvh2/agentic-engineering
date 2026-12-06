package execution_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
	"github.com/anvh2/agentic-engineering/app/internal/service/issues"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// Developer–Reviewer termination: a finding can be disputed once, the runtime
// escalates when a rejection of unchanged content shows no progress, and every
// outcome ends with one deterministic summary. AgentMock only: these prove the
// runtime's decisions, not how a native agent argues.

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

// resubmit is an assignee turn that leaves the content as it is (rewriting the
// same files) and hands it off with the given text. Events are the commands
// the harness reported.
func resubmit(f *execfixture.Fixture, handoff string, events []agent.Event) agentmock.Response {
	return agentmock.Response{
		Events: events,
		Result: agent.TurnResult{FinalText: "Handed off."},
		Do: func(ctx context.Context, spec agent.TurnSpec) error {
			if err := execfixture.WriteFiles(spec, change); err != nil {
				return err
			}
			return f.Submit(ctx, spec, handoff)
		},
	}
}

func summaries(view issues.Execution) []string {
	var out []string
	for _, a := range view.Activity {
		if a.Kind == "summary" {
			out = append(out, a.Text)
		}
	}
	return out
}

func onlySummary(t *testing.T, view issues.Execution) string {
	t.Helper()
	got := summaries(view)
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

// S1: the assignee disputes a finding with evidence instead of changing code;
// the reviewer weighs it and withdraws the finding.
func TestS1DisputeTheReviewerAcceptsEndsInApproval(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})
	reviewer := kindOf(f.Harnesses.ReviewerHarness)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictChangesRequested, ac1Failed, passingTests(reviewer)))
	f.AssigneeAdapter().Queue(resubmit(f, disputeHandoff, nil))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, verification(), passingTests(reviewer)))
	f.Start(t)
	view := f.Wait(t, issues.PhaseInReview)

	if got := purposesOf(view); !slices.Equal(got, []string{"implement", "review", "revise", "review"}) {
		t.Fatalf("runs = %v", got)
	}
	if view.ReviewRounds != 2 || view.ApprovedReview == "" {
		t.Fatalf("rounds=%d approved=%q", view.ReviewRounds, view.ApprovedReview)
	}
	if revise := f.AssigneeAdapter().Specs()[1].Prompt; !strings.Contains(revise, `"DISPUTE:"`) || !strings.Contains(revise, "need not change code only to satisfy a preference") {
		t.Fatalf("the assignee must be told it may dispute: %s", revise)
	}
	if review := f.ReviewerAdapter().Specs()[1].Prompt; !strings.Contains(review, unchangedNote) || !strings.Contains(review, "withdraw the finding") {
		t.Fatalf("the reviewer must be told to weigh the dispute: %s", review)
	}
	requireContains(t, onlySummary(t, view), "Outcome: IN_REVIEW", "Review rounds: 2 of 3", "passed AC-1, AC-2",
		"Director: review the approved change, then accept it or comment with guidance")
}

// S2: the reviewer keeps the disputed finding on the unchanged content. One
// exchange is enough: the runtime escalates with both positions instead of
// sending the assignee back to argue.
func TestS2DisputeTheReviewerKeepsEscalatesAfterOneExchange(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})
	reviewer := kindOf(f.Harnesses.ReviewerHarness)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictChangesRequested, ac1Failed, passingTests(reviewer)))
	f.AssigneeAdapter().Queue(resubmit(f, disputeHandoff, nil))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictChangesRequested, ac1Failed, passingTests(reviewer)))
	f.Start(t)
	view := f.Wait(t, issues.PhaseFailed)

	if view.Error != erp.IssueReviewUnresolved.Error() || view.ReviewRounds != 2 {
		t.Fatalf("error=%q rounds=%d", view.Error, view.ReviewRounds)
	}
	if got := purposesOf(view); !slices.Equal(got, []string{"implement", "review", "revise", "review"}) {
		t.Fatalf("no further turn may continue the argument: %v", got)
	}
	if !slices.ContainsFunc(view.Activity, func(a issues.Activity) bool {
		return strings.HasPrefix(a.Text, "Escalated to the Director: the assignee disputed the findings on AC-1")
	}) {
		t.Fatalf("the escalation must be logged: %+v", view.Activity)
	}
	requireContains(t, onlySummary(t, view),
		"Outcome: FAILED: "+erp.IssueReviewUnresolved.Error(), "Review rounds: 2 of 3",
		"Completed: 4 turns (implement 1, review 2, revise 1)", "changed 1 files: hello.txt",
		"passed AC-2; unresolved AC-1 FAILED (lib.txt still holds the old version)",
		"Unresolved findings (latest review requesting changes): Findings for CHANGES_REQUESTED.",
		"Disagreement. Assignee: DISPUTE: AC-1 lib.txt already holds v2",
		"Reviewer, keeping its findings after weighing the dispute: Findings for CHANGES_REQUESTED.",
		"Director: "+erp.IssueReviewUnresolved.Error(), "Usage:")
}

// S3: an unchanged resubmission without a dispute is no progress, not a
// disagreement: it is escalated, and the summary does not invent a dispute.
func TestS3UnchangedResubmissionWithoutADisputeIsNoProgress(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})
	reviewer := kindOf(f.Harnesses.ReviewerHarness)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictChangesRequested, ac1Failed, passingTests(reviewer)))
	f.AssigneeAdapter().Queue(resubmit(f, "Resubmitted.", nil))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictChangesRequested, ac1Failed, passingTests(reviewer)))
	f.Start(t)
	view := f.Wait(t, issues.PhaseFailed)

	if view.Error != erp.IssueReviewUnresolved.Error() || len(view.Runs) != 4 {
		t.Fatalf("error=%q runs=%d", view.Error, len(view.Runs))
	}
	summary := onlySummary(t, view)
	requireContains(t, summary, "No progress: the content is unchanged", "disputes no finding", "Assignee's latest handoff: Handoff: Resubmitted.")
	if strings.Contains(summary, "Disagreement") {
		t.Fatalf("no dispute was written, so none may be reported: %s", summary)
	}
}

// S4: a reviewer that raises a new actionable finding on unchanged content
// keeps the loop going: the assignee can act on it.
func TestS4NewFindingOnUnchangedContentStillRevises(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})
	reviewer := kindOf(f.Harnesses.ReviewerHarness)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictChangesRequested, ac1Failed, passingTests(reviewer)))
	f.AssigneeAdapter().Queue(resubmit(f, "Resubmitted.", nil))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictChangesRequested, bothFailed, nil))
	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "fixed\n"}))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, verification(), passingTests(reviewer)))
	f.Start(t)
	view := f.Wait(t, issues.PhaseInReview)

	if got := purposesOf(view); !slices.Equal(got, []string{"implement", "review", "revise", "review", "revise", "review"}) {
		t.Fatalf("a new finding must go back to the assignee: %v", got)
	}
}

// New verification evidence without a code change resolves a criterion: that
// is progress, so the loop continues.
func TestNewEvidenceWithoutACodeChangeThatResolvesACriterionContinues(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})
	reviewer, assignee := kindOf(f.Harnesses.ReviewerHarness), kindOf(f.Harnesses.AssigneeHarness)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictChangesRequested, ac2MissingEvidence, nil))
	f.AssigneeAdapter().Queue(resubmit(f, "Ran go test ./...: ok.", passingTests(assignee)))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictChangesRequested, ac1Failed, passingTests(reviewer)))
	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "fixed\n"}))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, verification(), passingTests(reviewer)))
	f.Start(t)
	view := f.Wait(t, issues.PhaseInReview)

	if got := purposesOf(view); !slices.Equal(got, []string{"implement", "review", "revise", "review", "revise", "review"}) {
		t.Fatalf("resolved evidence is progress: %v", got)
	}
}

// New verification evidence that resolves nothing is reported as such, and the
// rejection is still escalated as no progress, not as a dispute.
func TestNewEvidenceThatResolvesNothingIsReportedAndEscalated(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})
	reviewer, assignee := kindOf(f.Harnesses.ReviewerHarness), kindOf(f.Harnesses.AssigneeHarness)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictChangesRequested, ac1Failed, passingTests(reviewer)))
	f.AssigneeAdapter().Queue(resubmit(f, "Ran go test ./...: ok.", passingTests(assignee)))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictChangesRequested, ac1Failed, passingTests(reviewer)))
	f.Start(t)
	view := f.Wait(t, issues.PhaseFailed)

	if view.Error != erp.IssueReviewUnresolved.Error() {
		t.Fatalf("error = %q", view.Error)
	}
	requireContains(t, onlySummary(t, view), "No progress", "The assignee ran 1 passing test commands without changing the code; they did not resolve the criteria.")
}

// S5: the round limit is a guardrail, and reaching it still ends with an
// actionable report of what is unresolved.
func TestS5ExhaustedRoundsEndWithAnActionableSummary(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})
	reviewer := kindOf(f.Harnesses.ReviewerHarness)
	for _, content := range []string{"one\n", "two\n", "three\n"} {
		f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": content}))
		f.ReviewerAdapter().Queue(f.Review(core.VerdictChangesRequested, ac1Failed, passingTests(reviewer)))
	}
	f.Start(t)
	view := f.Wait(t, issues.PhaseFailed)

	if view.Error != erp.IssueReviewRounds.Error() {
		t.Fatalf("error = %q", view.Error)
	}
	requireContains(t, onlySummary(t, view), "Review rounds: 3 of 3", "unresolved AC-1 FAILED",
		"Unresolved findings (latest review requesting changes): Findings for CHANGES_REQUESTED.",
		"Director: "+erp.IssueReviewRounds.Error())
}

// S6: a pause for the Director's own evidence and a budget stop explain
// themselves the same way, with usage and its coverage.
func TestS6PausesAndBudgetStopsEndWithASummary(t *testing.T) {
	t.Run("owner verification", func(t *testing.T) {
		f := execfixture.New(t, execfixture.Options{Criteria: ownerCriteria})
		kind := kindOf(f.Harnesses.ReviewerHarness)
		f.AssigneeAdapter().Queue(f.Implement(change))
		f.ReviewerAdapter().Queue(f.Review(core.VerdictChangesRequested, "["+artifactPassed()+","+ownerPendingEntry+"]", passingTests(kind)))
		f.Start(t)
		view := f.Wait(t, issues.PhaseFailed)
		requireContains(t, onlySummary(t, view), "Review rounds: 0 of 3", "left to the Director's own verification AC-3",
			"Director: "+erp.IssueOwnerVerification.Error())
	})
	t.Run("hard budget", func(t *testing.T) {
		f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})
		f.SetBudget(t, 4, "HARD")
		f.AssigneeAdapter().Queue(f.Implement(change, cumulativeUsage(kindOf(f.Harnesses.AssigneeHarness), 100, 10, ptr(0.05))))
		f.Start(t)
		view := f.Wait(t, issues.PhaseFailed)
		if view.Error != erp.IssueBudgetReached.Error() {
			t.Fatalf("error = %q, want the budget code", view.Error)
		}
		requireContains(t, onlySummary(t, view), "Acceptance criteria: no review verdict was recorded",
			"Director: "+erp.IssueBudgetReached.Error(), "input 100 tokens", "reported by 1 of 1 turns.")
	})
}

// A retry after an escalation starts without the earlier rejection: the
// Director's guidance is new input, so the same content gets a normal round.
// Each outcome has its own summary.
func TestRetryAfterEscalationIsNotJudgedByTheStaleRejection(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})
	reviewer := kindOf(f.Harnesses.ReviewerHarness)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictChangesRequested, ac1Failed, passingTests(reviewer)))
	f.AssigneeAdapter().Queue(resubmit(f, disputeHandoff, nil))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictChangesRequested, ac1Failed, passingTests(reviewer)))
	f.Start(t)
	f.Wait(t, issues.PhaseFailed)

	f.AssigneeAdapter().Queue(resubmit(f, "Resubmitted after the Director's guidance.", nil))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictChangesRequested, ac1Failed, passingTests(reviewer)))
	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "fixed\n"}))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, verification(), passingTests(reviewer)))
	f.Start(t)
	view := f.Wait(t, issues.PhaseInReview)

	if got := purposesOf(view)[4:]; view.Attempt != 2 || !slices.Equal(got, []string{"revise", "review", "revise", "review"}) {
		t.Fatalf("attempt=%d runs after retry=%v", view.Attempt, got)
	}
	got := summaries(view)
	if len(got) != 2 || !strings.Contains(got[0], "attempt 1. Outcome: FAILED") || !strings.Contains(got[1], "attempt 2. Outcome: IN_REVIEW") {
		t.Fatalf("one summary per outcome: %q", got)
	}
}

// S7 part: the summary is written once per outcome. Answering the Director
// without changing the approved result, and recovering after a restart, do
// not repeat it.
func TestSummaryIsNotRepeatedByAnAnswerOrARecovery(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})
	runToReview(t, f)
	f.AssigneeAdapter().Queue(f.Reply("It only changes the greeting."))
	if _, err := f.Service.Comment(context.Background(), f.IssueID, uuid.NewString(), "@dev what does this change?"); err != nil {
		t.Fatal(err)
	}
	answered := f.Wait(t, issues.PhaseInReview)
	if len(answered.Runs) != 3 {
		t.Fatalf("runs = %d", len(answered.Runs))
	}
	onlySummary(t, answered)

	f.Restart(t)
	onlySummary(t, f.Wait(t, issues.PhaseInReview))
}

// Findings reach the runtime from the stored reviews, the record of truth: the
// revision prompt carries the latest request for changes with its unresolved
// criteria, and the termination summary names the same findings. Before this
// fix the runtime read reviews from its in-memory view, which never holds
// them, so both were empty.
func TestRuntimeReadsStoredFindingsForTheRevisionAndTheSummary(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})
	reviewer := kindOf(f.Harnesses.ReviewerHarness)
	for _, content := range []string{"one\n", "two\n", "three\n"} {
		f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": content}))
		f.ReviewerAdapter().Queue(f.Review(core.VerdictChangesRequested, ac1Failed, passingTests(reviewer)))
	}
	f.Start(t)
	view := f.Wait(t, issues.PhaseFailed)

	for _, spec := range f.AssigneeAdapter().Specs()[1:] {
		requireContains(t, spec.Prompt, "Latest independent review findings", "Findings for CHANGES_REQUESTED",
			"- AC-1 FAILED: lib.txt still holds the old version")
		if strings.Contains(spec.Prompt, "AC-2") {
			t.Fatalf("a passed criterion is not a finding: %s", spec.Prompt)
		}
	}
	requireContains(t, onlySummary(t, view), "Unresolved findings (latest review requesting changes): Findings for CHANGES_REQUESTED.",
		"unresolved AC-1 FAILED (lib.txt still holds the old version)")
}

// Both agents are asked to settle a disagreement from evidence, pulling only
// the knowledge that applies, before keeping a disputed position.
func TestBothAgentsAreAskedToCheckTheirOwnPositionFirst(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Criteria: testCriteria})
	reviewer := kindOf(f.Harnesses.ReviewerHarness)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictChangesRequested, ac1Failed, passingTests(reviewer)))
	f.AssigneeAdapter().Queue(resubmit(f, disputeHandoff, nil))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, verification(), passingTests(reviewer)))
	f.Start(t)
	f.Wait(t, issues.PhaseInReview)

	for _, prompt := range []string{f.AssigneeAdapter().Specs()[1].Prompt, f.ReviewerAdapter().Specs()[1].Prompt} {
		requireContains(t, prompt, "Before you keep a disputed technical position", "open only the on-demand documents relevant to the finding",
			"do not reread what is already in your context", "Correct your own position when the evidence supports it")
		if n := strings.Count(prompt, "Before you keep a disputed technical position"); n != 1 {
			t.Fatalf("the rule must appear once, not %d times: %s", n, prompt)
		}
	}
}
