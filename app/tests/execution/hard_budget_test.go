package execution_test

import (
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"

	configuration "github.com/anvh2/agentic-engineering/app/internal/service/configuration/model"

	teammodel "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

func budgetEntries(view workflowapi.Execution) []string {
	var out []string
	for _, a := range view.Activity {
		if a.Kind == "budget" {
			out = append(out, a.Text)
		}
	}
	return out
}

// A hard budget stops the execution before the next turn starts, records why,
// and a retry after the Director raises the budget continues the same issue.
func TestHardBudgetStopsBeforeTheNextTurnAndResumesAfterARaise(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria, ReviewerHarness: teammodel.HarnessClaude})
	f.SetBudget(t, 4, configuration.BudgetEnforcementHard) // $0.04
	assignee := kindOf(f.Harnesses.AssigneeHarness)
	f.AssigneeAdapter().Queue(f.Implement(change, cumulativeUsage(assignee, 100, 10, ptr(0.05))))
	f.Start(t)
	stopped := f.Wait(t, workflowapi.PhaseFailed)

	if stopped.Error != erp.IssueBudgetReached.Error() {
		t.Fatalf("error = %q, want the budget code", stopped.Error)
	}
	if stopped.Cause != workflowapi.CauseBudget {
		t.Fatalf("cause = %q, want %q", stopped.Cause, workflowapi.CauseBudget)
	}
	if len(stopped.Runs) != 1 || stopped.Runs[0].Purpose != "implement" {
		t.Fatalf("no turn may start after the limit was reached: %+v", stopped.Runs)
	}
	if entries := budgetEntries(stopped); len(entries) != 1 || !strings.Contains(entries[0], "execution stopped before the next turn") {
		t.Fatalf("the stop must be recorded once with its reason: %v", entries)
	}

	f.SetBudget(t, 1000, configuration.BudgetEnforcementHard)
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(kindOf(f.Harnesses.ReviewerHarness))))
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.Start(t)
	done := f.Wait(t, workflowapi.PhaseInReview)
	if done.Attempt != 2 || done.Error != "" {
		t.Fatalf("raising the budget must allow the retry: attempt=%d error=%q", done.Attempt, done.Error)
	}
}

// Warn mode keeps the behaviour every existing installation has: the budget is
// reported and nothing stops.
func TestWarnBudgetReportsAndNeverStops(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.SetBudget(t, 4, configuration.BudgetEnforcementWarn)
	assignee := kindOf(f.Harnesses.AssigneeHarness)
	f.AssigneeAdapter().Queue(f.Implement(change, cumulativeUsage(assignee, 100, 10, ptr(0.05))))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(kindOf(f.Harnesses.ReviewerHarness))))
	f.Start(t)
	view := f.Wait(t, workflowapi.PhaseInReview)
	if entries := budgetEntries(view); len(entries) != 1 || !strings.Contains(entries[0], "warn only") {
		t.Fatalf("a passed budget must be reported once: %v", entries)
	}
}

// A hard budget that no recorded turn could measure cannot be promised, so the
// next turn is not started; the stop says why and a retry on warn only runs.
func TestHardBudgetWithoutReportedCostStopsInsteadOfPretendingToProtect(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.SetBudget(t, 4, configuration.BudgetEnforcementHard)
	assignee := kindOf(f.Harnesses.AssigneeHarness)
	f.AssigneeAdapter().Queue(f.Implement(change, cumulativeUsage(assignee, 100, 10, nil)))
	f.Start(t)
	stopped := f.Wait(t, workflowapi.PhaseFailed)
	if stopped.Error != erp.IssueBudgetUnverifiable.Error() {
		t.Fatalf("error = %q, want the unverifiable budget code", stopped.Error)
	}
	if len(stopped.Runs) != 1 {
		t.Fatalf("no turn may start once the budget cannot be measured: %+v", stopped.Runs)
	}
	if entries := budgetEntries(stopped); len(entries) != 1 || !strings.Contains(entries[0], "cannot be measured") {
		t.Fatalf("unmeasurable spend must be said, not silently ignored: %v", entries)
	}
	f.SetBudget(t, 4, configuration.BudgetEnforcementWarn)
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(kindOf(f.Harnesses.ReviewerHarness))))
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.Start(t)
	f.Wait(t, workflowapi.PhaseInReview)
}

// The cap the runtime gives Claude can end a turn in the middle. The Director
// is told that the budget did it, not that "the native turn failed", and the
// partial work and the usage stay (#190).
func TestBudgetCapInsideATurnIsReportedAsTheBudget(t *testing.T) {
	for _, tc := range []struct {
		name, native string
		want         erp.Code
		cause        workflowapi.Cause
	}{
		{
			name:   "budget cap",
			native: agent.ErrBudgetReached,
			want:   erp.TurnBudgetReached,
			cause:  workflowapi.CauseBudget,
		},
		{
			name:   "ordinary failure",
			native: "Claude turn failed: secret provider text",
			want:   erp.IssueNativeRunFailed,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := execfixture.New(t, execfixture.Options{ReviewerHarness: teammodel.HarnessClaude})
			f.SetBudget(t, 4, configuration.BudgetEnforcementHard)
			turn := f.Implement(change, cumulativeUsage(kindOf(f.Harnesses.AssigneeHarness), 100, 10, ptr(0.03)))
			turn.Result.NativeError, turn.Result.ExitCode = tc.native, 1
			f.AssigneeAdapter().Queue(turn)
			f.Start(t)
			failed := f.Wait(t, workflowapi.PhaseFailed)
			if failed.Error != tc.want.Error() || failed.Cause != tc.cause {
				t.Fatalf("error=%q cause=%q", failed.Error, failed.Cause)
			}
			run := failed.Runs[0]
			if strings.Contains(run.Error, "secret") || (run.Error == agent.ErrBudgetReached) != (tc.cause == workflowapi.CauseBudget) {
				t.Fatalf("run error = %q", run.Error)
			}
			if len(run.Usage) != 1 || *run.Usage[0].Output != 10 || len(failed.Repositories[0].Files) != 1 {
				t.Fatalf("usage or partial work was lost: %+v %+v", run.Usage, failed.Repositories[0].Files)
			}
		})
	}
}
