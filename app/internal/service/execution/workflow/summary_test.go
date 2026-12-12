package workflow

import (
	"strings"
	"testing"

	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
)

// The runtime reads progress from structured verification only: it never
// decides who is right, and it calls a rejection a dispute only when the
// assignee wrote one.
func TestOnlyMarkedLinesAreDisputes(t *testing.T) {
	body := "Handoff: kept the change.\n- DISPUTE: AC-1 lib.txt already says v2; `cat lib.txt` prints v2\nI disagree with the style note.\ndispute: AC-2 the suite passed"
	got := disputeLines(body)
	if len(got) != 2 || !strings.HasPrefix(got[0], "DISPUTE: AC-1") || !strings.HasPrefix(got[1], "dispute: AC-2") {
		t.Fatalf("disputes = %q", got)
	}
	if got := disputeLines("I think the finding is wrong."); got != nil {
		t.Fatalf("prose is not a dispute: %q", got)
	}
}

func TestExecutionSummaryExplainsAnEscalatedDispute(t *testing.T) {
	tokens := func(n int64) *int64 { return &n }
	view := workflowapi.Execution{
		Attempt:      1,
		Phase:        workflowapi.PhaseFailed,
		ReviewRounds: 2,
		Error:        "the reviewer rejected the same unchanged change again",
		Runs: []workflowapi.Run{
			{
				Attempt: 1,
				Purpose: purposeImplement,
				Duty:    runtimemodel.DutyAssignee,
				State:   "succeeded",
				Usage:   []workflowapi.Usage{{InputTokens: tokens(100), CacheRead: tokens(60), CacheWrite: tokens(10), Output: tokens(5)}},
			},
			{Attempt: 1, Purpose: purposeReview, Duty: runtimemodel.DutyReviewer, State: "succeeded"},
		},
		Repositories: []workflowapi.RepositoryState{{Name: "app"}},
	}
	last := &rejection{Escalated: EscalationDisputed}
	in := summaryInputs{
		usage:    usageSummary(view.Runs),
		findings: "lib.txt must say v2.",
		dispute:  []string{"DISPUTE: AC-1 v2 is already there"},
	}
	got := executionSummary(view, last, 3, in)
	for _, want := range []string{
		"Outcome: FAILED: the reviewer rejected the same unchanged change again.",
		"Review rounds: 2 of 3.",
		"Completed: 2 turns (implement 1, review 1)",
		"Unresolved findings (latest review requesting changes): lib.txt must say v2.",
		"Disagreement. Assignee: DISPUTE: AC-1 v2 is already there. Reviewer, keeping its findings after weighing the dispute: lib.txt must say v2.",
		"Director: the reviewer rejected the same unchanged change again.",
		"input 100 tokens (cache read 60, cache write 10), output 5 tokens, reported by 1 of 2 turns; partial, so the totals are a lower bound.",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("summary lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "\n") {
		t.Fatalf("the Activity view shows one line: %q", got)
	}
}

func TestStalledSummaryDoesNotClaimADispute(t *testing.T) {
	got := positions(rejection{Escalated: EscalationStalled, Evidence: 2}, summaryInputs{handoff: "Resubmitted."})
	if strings.Contains(got, "Disagreement") || !strings.Contains(got, "disputes no finding") ||
		!strings.Contains(got, "ran 2 passing test commands without changing the code") || !strings.Contains(got, "Assignee's latest handoff: Resubmitted.") {
		t.Fatalf("stalled positions = %q", got)
	}
}

func TestRepeatedRejectionEscalatesWithoutReadingReviewContent(t *testing.T) {
	if repeatedRejection(false) != EscalationStalled || repeatedRejection(true) != EscalationDisputed {
		t.Fatal("unchanged rejection must escalate")
	}
}
