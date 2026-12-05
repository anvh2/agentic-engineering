package issues

import (
	"slices"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/service/core"
)

// The runtime reads progress from structured verification only: it never
// decides who is right, and it calls a rejection a dispute only when the
// assignee wrote one.
func TestRepeatedRejectionReadsOnlyStructuredProgress(t *testing.T) {
	cases := []struct {
		name              string
		previous, current []string
		disputed          bool
		want              string
	}{
		{"a dispute the reviewer kept", []string{"AC-1"}, []string{"AC-1"}, true, EscalationDisputed},
		{"no revision and no dispute", []string{"AC-1"}, []string{"AC-1"}, false, EscalationStalled},
		{"findings outside the criteria, unchanged", []string{}, []string{}, false, EscalationStalled},
		{"new evidence resolved a criterion", []string{"AC-1", "AC-2"}, []string{"AC-1"}, false, ""},
		{"a dispute that resolved a criterion", []string{"AC-1", "AC-2"}, []string{"AC-2"}, true, ""},
		{"a new actionable finding", []string{"AC-1"}, []string{"AC-1", "AC-2"}, true, ""},
		{"a different finding", []string{"AC-1"}, []string{"AC-2"}, false, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := repeatedRejection(c.previous, c.current, c.disputed); got != c.want {
				t.Fatalf("repeatedRejection = %q, want %q", got, c.want)
			}
		})
	}
}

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

func TestUnresolvedCriteriaAreDistinctAndSorted(t *testing.T) {
	got := unresolvedCriteria([]CriterionResult{{ID: "AC-2", Status: "FAILED"}, {ID: "AC-1", Status: "PASSED"},
		{ID: "AC-3", Status: "BLOCKED"}, {ID: "AC-2", Status: "FAILED"}})
	if !slices.Equal(got, []string{"AC-2", "AC-3"}) {
		t.Fatalf("unresolved = %v", got)
	}
}

// The summary is built from persisted data and names everything the Director
// needs to decide: outcome, rounds, work, criteria, both positions, the next
// action and usage with its coverage.
func TestExecutionSummaryExplainsAnEscalatedDispute(t *testing.T) {
	tokens := func(n int64) *int64 { return &n }
	view := Execution{
		Attempt: 1, Phase: PhaseFailed, ReviewRounds: 2,
		Error: "the reviewer rejected the same unchanged change again",
		Runs: []Run{
			{Attempt: 1, Purpose: purposeImplement, Duty: core.DutyAssignee, State: "succeeded", Usage: []Usage{{InputTokens: tokens(100), CacheRead: tokens(60), CacheWrite: tokens(10), Output: tokens(5)}}},
			{Attempt: 1, Purpose: purposeReview, Duty: core.DutyReviewer, State: "succeeded"},
		},
		Repositories: []RepositoryState{{Name: "app"}},
		Verification: []CriterionResult{
			{ID: "AC-1", Status: "FAILED", Evidence: "lib.txt keeps v1"},
			{ID: "AC-2", Status: "PASSED"},
			{ID: "AC-3", Status: "BLOCKED", Blocker: BlockerEnvironment, Evidence: "no network"},
		},
	}
	last := &rejection{Unresolved: []string{"AC-1", "AC-3"}, Escalated: EscalationDisputed}
	in := summaryInputs{
		usage: usageSummary(view.Runs), findings: "lib.txt must say v2.",
		dispute: []string{"DISPUTE: AC-1 v2 is already there"},
	}
	got := executionSummary(view, last, 3, in)
	for _, want := range []string{
		"Outcome: FAILED: the reviewer rejected the same unchanged change again.",
		"Review rounds: 2 of 3.",
		"Completed: 2 turns (implement 1, review 1)",
		"passed AC-2; unresolved AC-1 FAILED (lib.txt keeps v1), AC-3 BLOCKED (no network)",
		"Unresolved findings (latest review requesting changes): lib.txt must say v2.",
		"Disagreement. Assignee: DISPUTE: AC-1 v2 is already there. Reviewer, keeping its findings after weighing the dispute: lib.txt must say v2.",
		"Blockers: AC-3 ENVIRONMENT_BLOCKER (no network).",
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

// Findings come from stored reviews: the latest request for changes, bounded,
// with the criteria it left unresolved. An approval after it is not a finding.
func TestLatestFindingsReadTheLatestRequestForChanges(t *testing.T) {
	reviews := []core.Review{
		{Verdict: core.VerdictChangesRequested, Summary: "old finding"},
		{Verdict: core.VerdictChangesRequested, Summary: strings.Repeat("x", 5000),
			Verification: `[{"id":"AC-1","status":"FAILED","evidence":"lib.txt keeps v1"},{"id":"AC-2","status":"PASSED"}]`},
		{Verdict: core.VerdictApproved, Summary: "looks good"},
	}
	got := latestFindings(reviews)
	if strings.Contains(got, "old finding") || strings.Contains(got, "looks good") || !strings.Contains(got, "- AC-1 FAILED: lib.txt keeps v1") ||
		strings.Contains(got, "AC-2") || len(got) > maxQuotedFindings+300 {
		t.Fatalf("findings = %q (%d bytes)", got, len(got))
	}
	if latestFindings(nil) != "" || latestFindings(reviews[2:]) != "" {
		t.Fatal("no request for changes, no findings")
	}
}
