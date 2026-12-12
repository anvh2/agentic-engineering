package workflow

import (
	"strings"
	"testing"

	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
)

func tokenCount(n int64) *int64 { return &n }

// attemptHistory is the AEP-08 shape: attempt 1 ran one turn, attempt 2 seven
// (four with usage) and attempt 3 two, both with usage.
func attemptHistory() workflowapi.Execution {
	usage := func(in, out int64) []workflowapi.Usage {
		return []workflowapi.Usage{{InputTokens: tokenCount(in), CacheRead: tokenCount(in / 2), Output: tokenCount(out)}}
	}
	runs := []workflowapi.Run{{TurnID: "a1", Attempt: 1, Purpose: purposeImplement, State: "SUCCEEDED"}}
	for i, purpose := range []string{purposeImplement, purposeReview, "complete verification", "revise", purposeReview, "revise", purposeReview} {
		run := workflowapi.Run{
			TurnID:  "a2-" + string(rune('a'+i)),
			Attempt: 2,
			Purpose: purpose,
			State:   "SUCCEEDED",
		}
		if purpose == purposeReview || purpose == "complete verification" {
			run.Usage = usage(1000, 100)
		}
		runs = append(runs, run)
	}
	implemented := workflowapi.Run{
		TurnID:  "a3-1",
		Attempt: 3,
		Purpose: purposeImplement,
		State:   "SUCCEEDED",
		Usage:   usage(300, 10),
	}
	reviewed := workflowapi.Run{
		TurnID:  "a3-2",
		Attempt: 3,
		Purpose: purposeReview,
		State:   "SUCCEEDED",
		Usage:   usage(900, 20),
	}
	runs = append(runs, implemented, reviewed)
	return workflowapi.Execution{
		Attempt:      3,
		FirstAttempt: 3,
		Phase:        workflowapi.PhaseInReview,
		ReviewRounds: 1,
		Runs:         runs,
	}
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

// The persisted execution_runs relation distinguishes attempts even across
// retries and fresh starts. Missing evidence remains unknown.
func TestLegacyRunsUseDurableAttemptProvenance(t *testing.T) {
	view := workflowapi.Execution{Attempt: 3, FirstAttempt: 3}
	for i := 0; i < 10; i++ {
		view.Runs = append(view.Runs, workflowapi.Run{
			TurnID:  string(rune('a' + i)),
			Purpose: purposeReview,
			Duty:    runtimemodel.DutyReviewer,
		})
	}
	attempts := map[string]int{}
	for i := 0; i < 9; i++ {
		id := string(rune('a' + i))
		if i == 0 {
			attempts[id] = 1
		} else if i < 8 {
			attempts[id] = 2
		} else {
			attempts[id] = 3
		}
	}
	attributeLegacyRuns(&view, attempts)
	applyScope(&view)
	if view.Metrics.Current.Turns != 1 || view.Metrics.Historical.Turns != 9 || view.Runs[0].Attempt != 1 || view.Runs[1].Attempt != 2 || view.Runs[8].Attempt != 3 || view.Runs[9].Attempt != 0 || view.Runs[9].Current {
		t.Fatalf("metrics = %+v", view.Metrics)
	}
	if summary := executionSummary(view, nil, 3, summaryInputs{}); !strings.Contains(summary, "Earlier or unattributed attempts: 9 turns") {
		t.Fatalf("unknown provenance was presented as a known earlier attempt: %s", summary)
	}
	attributeLegacyRuns(&view, nil) // idempotent: attributed runs are not moved
	applyScope(&view)
	if view.Metrics.Current.Turns != 1 {
		t.Fatalf("attribution is not stable: %+v", view.Metrics)
	}
}

func TestRetryWithinWorktreesScopesTheNewAttempt(t *testing.T) {
	view := workflowapi.Execution{
		Attempt:      2,
		FirstAttempt: 1,
		Runs: []workflowapi.Run{
			{TurnID: "t1", Attempt: 1, Purpose: purposeImplement, State: "SUCCEEDED"},
			{TurnID: "t2", Attempt: 2, Purpose: purposeImplement, State: "RUNNING"},
		},
	}
	applyScope(&view)
	if view.Metrics.Current.Turns != 1 || view.Metrics.Current.Finished != 0 || view.Metrics.Historical.Turns != 1 {
		t.Fatalf("metrics = %+v", view.Metrics)
	}
}

// #125: a turn with partial usage is not counted as reporting its usage. Its
// tokens still enter the totals, which then say they are a lower bound.
func TestUsageSummaryCountsPartialTurnsSeparately(t *testing.T) {
	n := func(v int64) *int64 { return &v }
	runs := []workflowapi.Run{
		{State: "SUCCEEDED", Usage: []workflowapi.Usage{{InputTokens: n(100), Output: n(10)}}},
		{State: "INTERRUPTED", Usage: []workflowapi.Usage{{InputTokens: n(50), Partial: true}}},
		{State: "SUCCEEDED"},
	}
	a := aggregate(runs)
	if a.Finished != 3 || a.Reported != 1 || a.Partial != 1 || a.Input != 150 {
		t.Fatalf("aggregate = %+v", a)
	}
	got := usageSummary(runs)
	want := "Usage: input 150 tokens (cache read 0, cache write 0), output 10 tokens, reported by 1 of 3 turns, partially by 1 more; partial, so the totals are a lower bound."
	if got != want {
		t.Fatalf("summary:\n got %q\nwant %q", got, want)
	}
	if got := usageSummary(runs[1:2]); !strings.Contains(got, "reported by 0 of 1 turns, partially by 1 more") {
		t.Fatalf("partial-only summary: %q", got)
	}
}
