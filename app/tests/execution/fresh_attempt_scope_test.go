package execution_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

func TestFreshStartTotalsOnlyTheCurrentAttempt(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	exhaustRetries(t, f)
	before := f.View(t)
	if before.Metrics.Current.Turns != len(currentRunsOf(before)) || before.Metrics.Current.Turns == 0 {
		t.Fatalf("attempt %d metrics = %+v", before.Attempt, before.Metrics)
	}

	f.AssigneeAdapter().Queue(f.Implement(change, cumulativeUsage(agent.Claude, 100, 10, ptr(0.02))))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
	ctx := context.Background()
	if _, err := f.Service.Start(ctx, executionapi.StartRequest{IssueID: f.IssueID, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	view := f.Wait(t, models.ExecutionPhaseInReview)

	check := func(name string, v executionapi.Execution) {
		t.Helper()
		if v.Metrics.Current.Turns != 2 || v.Metrics.Current.Finished != 2 {
			t.Fatalf("%s: current = %+v, want 2 finished turns", name, v.Metrics.Current)
		}
		if v.Metrics.Historical.Turns != len(before.Runs) || len(v.Runs) != len(before.Runs)+2 {
			t.Fatalf("%s: historical = %+v, runs %d, earlier %d", name, v.Metrics.Historical, len(v.Runs), len(before.Runs))
		}
		for i, run := range v.Runs {
			if want := i >= len(before.Runs); (run.AttemptNumber == v.Attempt) != want {
				t.Fatalf("%s: run %d attempt %d, execution attempt %d", name, i, run.AttemptNumber, v.Attempt)
			}
		}
	}
	check("after fresh start", view)

	summary := summaryOf(t, f, f.IssueID)
	for _, want := range []string{"Completed: 2 turns (implement 1, review 1)", fmt.Sprintf("Earlier attempts: %d turns", len(before.Runs))} {
		if !strings.Contains(summary, want) {
			t.Fatalf("summary lacks %q: %s", want, summary)
		}
	}
	if strings.Contains(summary, fmt.Sprintf("%d turns (", len(view.Runs))) {
		t.Fatalf("summary counts earlier attempts: %s", summary)
	}

	f.Restart(t)
	check("after restart", f.View(t))
	for i, run := range f.View(t).Runs {
		if run.AttemptNumber != view.Runs[i].AttemptNumber {
			t.Fatalf("turn %d restored attempt %d, want %d", run.ID, run.AttemptNumber, view.Runs[i].AttemptNumber)
		}
	}
	listed, err := f.Service.List(ctx)
	if err != nil || len(listed) != 1 {
		t.Fatalf("list: %v %d", err, len(listed))
	}
	check("list", listed[0])
}

func currentRunsOf(v executionapi.Execution) []executionapi.Turn {
	var runs []executionapi.Turn
	for _, r := range v.Runs {
		if r.AttemptNumber == v.Attempt {
			runs = append(runs, r)
		}
	}
	return runs
}
