package issues

import (
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/service/core"
)

func tokenCount(n int64) *int64 { return &n }

// attemptHistory is the AEP-08 shape: attempt 1 ran one turn, attempt 2 seven
// (four with usage) and attempt 3 two, both with usage.
func attemptHistory() Execution {
	usage := func(in, out int64) []Usage {
		return []Usage{{InputTokens: tokenCount(in), CacheRead: tokenCount(in / 2), Output: tokenCount(out)}}
	}
	runs := []Run{{TurnID: "a1", Attempt: 1, Purpose: purposeImplement, State: "SUCCEEDED"}}
	for i, purpose := range []string{purposeImplement, purposeReview, "complete verification", "revise", purposeReview, "revise", purposeReview} {
		run := Run{TurnID: "a2-" + string(rune('a'+i)), Attempt: 2, Purpose: purpose, State: "SUCCEEDED"}
		if purpose == purposeReview || purpose == "complete verification" {
			run.Usage = usage(1000, 100)
		}
		runs = append(runs, run)
	}
	runs = append(runs,
		Run{TurnID: "a3-1", Attempt: 3, Purpose: purposeImplement, State: "SUCCEEDED", Usage: usage(300, 10)},
		Run{TurnID: "a3-2", Attempt: 3, Purpose: purposeReview, State: "SUCCEEDED", Usage: usage(900, 20)},
	)
	return Execution{Attempt: 3, FirstAttempt: 3, Phase: PhaseInReview, ReviewRounds: 1, Runs: runs}
}

func TestAttemptMetricsDoNotAccumulateEarlierAttempts(t *testing.T) {
	view := attemptHistory()
	applyScope(&view)
	if got := view.Metrics.Current; got.Turns != 2 || got.Finished != 2 || got.Reported != 2 || got.Input != 1200 || got.Output != 30 {
		t.Fatalf("current attempt = %+v, want 2 turns, coverage 2/2, input 1200, output 30", got)
	}
	if got := view.Metrics.Historical; got.Turns != 8 || got.Reported != 4 {
		t.Fatalf("historical = %+v, want 8 turns and 4 reporting", got)
	}
	if len(view.Runs) != 10 {
		t.Fatalf("history must be kept whole: %d runs", len(view.Runs))
	}
	for _, run := range view.Runs {
		if want := run.Attempt == 3; run.Current != want {
			t.Fatalf("run %s attempt %d current=%v", run.TurnID, run.Attempt, run.Current)
		}
	}
}

func TestSummaryCountsOnlyTheCurrentAttempt(t *testing.T) {
	view := attemptHistory()
	summary := executionSummary(view, nil, 3, summaryInputs{usage: usageSummary(currentRuns(view))})
	for _, want := range []string{
		"Completed: 2 turns (implement 1, review 1)",
		"Earlier attempts: 8 turns, kept as history and not counted here.",
		"input 1200 tokens (cache read 600, cache write 0), output 30 tokens, reported by 2 of 2 turns.",
	} {
		if !strings.Contains(summary, want) {
			t.Fatalf("summary lacks %q:\n%s", want, summary)
		}
	}
	if strings.Contains(summary, "10 turns") || strings.Contains(summary, "of 10") {
		t.Fatalf("summary counts earlier attempts:\n%s", summary)
	}
}

// Checkpoints written before runs carried an attempt: the runs before the
// current worktrees are earlier history, the others stay current.
func TestLegacyRunsAreAttributedByPriorRuns(t *testing.T) {
	view := Execution{Attempt: 3, FirstAttempt: 3}
	for i := 0; i < 10; i++ {
		view.Runs = append(view.Runs, Run{TurnID: string(rune('a' + i)), Purpose: purposeReview, Duty: core.DutyReviewer})
	}
	attributeLegacyRuns(&view, 8)
	applyScope(&view)
	if view.Metrics.Current.Turns != 2 || view.Metrics.Historical.Turns != 8 {
		t.Fatalf("metrics = %+v", view.Metrics)
	}
	attributeLegacyRuns(&view, 0) // idempotent: attributed runs are not moved
	applyScope(&view)
	if view.Metrics.Current.Turns != 2 {
		t.Fatalf("attribution is not stable: %+v", view.Metrics)
	}
}

func TestRetryWithinWorktreesScopesTheNewAttempt(t *testing.T) {
	view := Execution{Attempt: 2, FirstAttempt: 1, Runs: []Run{
		{TurnID: "t1", Attempt: 1, Purpose: purposeImplement, State: "SUCCEEDED"},
		{TurnID: "t2", Attempt: 2, Purpose: purposeImplement, State: "RUNNING"},
	}}
	applyScope(&view)
	if view.Metrics.Current.Turns != 1 || view.Metrics.Current.Finished != 0 || view.Metrics.Historical.Turns != 1 {
		t.Fatalf("metrics = %+v", view.Metrics)
	}
}
