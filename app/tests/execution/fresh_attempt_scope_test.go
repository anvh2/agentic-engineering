package execution_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// AEP-08 Attempt 3 reported the turns and usage of attempts 1 and 2 as its own.
// After earlier attempts, a fresh start must total only its own turns, keep the
// earlier runs as history and report the same numbers after a restart.
func TestFreshStartTotalsOnlyTheCurrentAttempt(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	exhaustRetries(t, f)
	before := f.View(t)
	if before.Metrics.Current.Turns != len(currentRunsOf(before)) || before.Metrics.Current.Turns == 0 {
		t.Fatalf("attempt %d metrics = %+v", before.Attempt, before.Metrics)
	}

	f.AssigneeAdapter().Queue(f.Implement(change, cumulativeUsage(agent.Claude, 100, 10, ptr(0.02))))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(agent.Codex)))
	ctx := context.Background()
	if _, err := f.Service.Start(ctx, workflowapi.StartRequest{IssueID: f.IssueID, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	view := f.Wait(t, workflowapi.PhaseInReview)

	check := func(name string, v workflowapi.Execution) {
		t.Helper()
		if v.Metrics.Current.Turns != 2 || v.Metrics.Current.Finished != 2 {
			t.Fatalf("%s: current = %+v, want 2 finished turns", name, v.Metrics.Current)
		}
		if v.Metrics.Historical.Turns != len(before.Runs) || len(v.Runs) != len(before.Runs)+2 {
			t.Fatalf("%s: historical = %+v, runs %d, earlier %d", name, v.Metrics.Historical, len(v.Runs), len(before.Runs))
		}
		for i, run := range v.Runs {
			if want := i >= len(before.Runs); run.Current != want || (run.Attempt == v.Attempt) != want {
				t.Fatalf("%s: run %d attempt %d current %v", name, i, run.Attempt, run.Current)
			}
		}
	}
	check("after fresh start", view)

	summary := view.Activity[len(view.Activity)-1]
	for _, item := range view.Activity {
		if item.Kind == "summary" {
			summary = item
		}
	}
	for _, want := range []string{"Completed: 2 turns (implement 1, review 1)", fmt.Sprintf("Earlier attempts: %d turns", len(before.Runs))} {
		if !strings.Contains(summary.Text, want) {
			t.Fatalf("summary lacks %q: %s", want, summary.Text)
		}
	}
	if strings.Contains(summary.Text, fmt.Sprintf("%d turns (", len(view.Runs))) {
		t.Fatalf("summary counts earlier attempts: %s", summary.Text)
	}

	// Simulate a checkpoint written before Run.Attempt existed. The durable
	// execution_runs relation must restore each individual A1/A2/A3 label.
	records, err := f.DB.LoadExecutions(ctx)
	if err != nil || len(records) != 1 {
		t.Fatalf("load legacy seed: %v, %d records", err, len(records))
	}
	var checkpoint workflow.CheckpointDocument
	if err := json.Unmarshal(records[0].Data, &checkpoint); err != nil {
		t.Fatal(err)
	}
	for i := range checkpoint.View.Runs {
		checkpoint.View.Runs[i].Attempt = 0
	}
	records[0].Data, err = json.Marshal(checkpoint)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.DB.SaveExecution(ctx, records[0]); err != nil {
		t.Fatal(err)
	}
	f.Restart(t)
	check("after restart", f.View(t))
	for i, run := range f.View(t).Runs {
		if run.Attempt != view.Runs[i].Attempt {
			t.Fatalf("turn %s restored attempt %d, want %d", run.TurnID, run.Attempt, view.Runs[i].Attempt)
		}
	}
	listed, err := f.Service.List(ctx)
	if err != nil || len(listed) != 1 {
		t.Fatalf("list: %v %d", err, len(listed))
	}
	check("list", listed[0])
}

func currentRunsOf(v workflowapi.Execution) []workflowapi.Run {
	var runs []workflowapi.Run
	for _, r := range v.Runs {
		if r.Current {
			runs = append(runs, r)
		}
	}
	return runs
}
