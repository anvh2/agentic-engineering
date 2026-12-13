package execution_test

import (
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

func budgetEntries(t *testing.T, f *execfixture.Fixture, issueID int64) []string {
	t.Helper()
	var out []string
	for _, note := range f.Notes(t, issueID) {
		if note.Kind == "budget" {
			out = append(out, note.Text)
		}
	}
	return out
}

func TestHardBudgetStopsBeforeTheNextTurnAndResumesAfterARaise(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria, ReviewerHarness: models.HarnessClaude})
	f.SetBudget(t, 4, models.BudgetEnforcementHard)
	assignee := execfixture.KindOf(f.Harnesses.AssigneeHarness)
	f.AssigneeAdapter().Queue(f.Implement(change, cumulativeUsage(assignee, 100, 10, ptr(0.05))))
	f.Start(t)
	stopped := f.Wait(t, models.ExecutionPhaseFailed)

	if stopped.Metadata.Error != erp.IssueBudgetReached.Error() {
		t.Fatalf("error = %q, want the budget code", stopped.Metadata.Error)
	}
	if stopped.Metadata.Cause != models.ExecutionCauseBudget {
		t.Fatalf("cause = %q, want %q", stopped.Metadata.Cause, models.ExecutionCauseBudget)
	}
	if len(stopped.Runs) != 1 || stopped.Runs[0].Trigger != models.TurnTriggerStart {
		t.Fatalf("no turn may start after the limit was reached: %+v", stopped.Runs)
	}
	if entries := budgetEntries(t, f, stopped.IssueID); len(entries) != 1 || !strings.Contains(entries[0], "execution stopped before the next turn") {
		t.Fatalf("the stop must be recorded once with its reason: %v", entries)
	}

	f.SetBudget(t, 1000, models.BudgetEnforcementHard)
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(execfixture.KindOf(f.Harnesses.ReviewerHarness))))
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.Start(t)
	done := f.Wait(t, models.ExecutionPhaseInReview)
	if done.Attempt != 2 || done.Metadata.Error != "" {
		t.Fatalf("raising the budget must allow the retry: attempt=%d error=%q", done.Attempt, done.Metadata.Error)
	}
}

func TestWarnBudgetReportsAndNeverStops(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.SetBudget(t, 4, models.BudgetEnforcementWarn)
	assignee := execfixture.KindOf(f.Harnesses.AssigneeHarness)
	f.AssigneeAdapter().Queue(f.Implement(change, cumulativeUsage(assignee, 100, 10, ptr(0.05))))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(execfixture.KindOf(f.Harnesses.ReviewerHarness))))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseInReview)
	if entries := budgetEntries(t, f, view.IssueID); len(entries) != 1 || !strings.Contains(entries[0], "warn only") {
		t.Fatalf("a passed budget must be reported once: %v", entries)
	}
}

func TestHardBudgetWithoutReportedCostStopsInsteadOfPretendingToProtect(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.SetBudget(t, 4, models.BudgetEnforcementHard)
	assignee := execfixture.KindOf(f.Harnesses.AssigneeHarness)
	f.AssigneeAdapter().Queue(f.Implement(change, cumulativeUsage(assignee, 100, 10, nil)))
	f.Start(t)
	stopped := f.Wait(t, models.ExecutionPhaseFailed)
	if stopped.Metadata.Error != erp.IssueBudgetUnverifiable.Error() {
		t.Fatalf("error = %q, want the unverifiable budget code", stopped.Metadata.Error)
	}
	if len(stopped.Runs) != 1 {
		t.Fatalf("no turn may start once the budget cannot be measured: %+v", stopped.Runs)
	}
	if entries := budgetEntries(t, f, stopped.IssueID); len(entries) != 1 || !strings.Contains(entries[0], "cannot be measured") {
		t.Fatalf("unmeasurable spend must be said, not silently ignored: %v", entries)
	}
	f.SetBudget(t, 4, models.BudgetEnforcementWarn)
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(execfixture.KindOf(f.Harnesses.ReviewerHarness))))
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseInReview)
}

func TestBudgetCapInsideATurnIsReportedAsTheBudget(t *testing.T) {
	for _, tc := range []struct {
		name, native string
		want         erp.Code
		cause        models.ExecutionCause
	}{
		{
			name:   "budget cap",
			native: agent.ErrBudgetReached,
			want:   erp.TurnBudgetReached,
			cause:  models.ExecutionCauseBudget,
		},
		{
			name:   "ordinary failure",
			native: "Claude turn failed: secret provider text",
			want:   erp.IssueNativeRunFailed,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := execfixture.New(t, execfixture.Options{ReviewerHarness: models.HarnessClaude})
			f.SetBudget(t, 4, models.BudgetEnforcementHard)
			turn := f.Implement(change, cumulativeUsage(execfixture.KindOf(f.Harnesses.AssigneeHarness), 100, 10, ptr(0.03)))
			turn.Result.NativeError, turn.Result.ExitCode = tc.native, 1
			f.AssigneeAdapter().Queue(turn)
			f.Start(t)
			failed := f.Wait(t, models.ExecutionPhaseFailed)
			if failed.Metadata.Error != tc.want.Error() || failed.Metadata.Cause != tc.cause {
				t.Fatalf("error=%q cause=%q", failed.Metadata.Error, failed.Metadata.Cause)
			}
			run := failed.Runs[0]
			if strings.Contains(run.Metadata.NativeError, "secret") || (run.Metadata.NativeError == agent.ErrBudgetReached) != (tc.cause == models.ExecutionCauseBudget) {
				t.Fatalf("run error = %q", run.Metadata.NativeError)
			}
			if len(run.Usage) != 1 || *run.Usage[0].Output != 10 || len(failed.Repositories[0].Checkout.Files) != 1 {
				t.Fatalf("usage or partial work was lost: %+v %+v", run.Usage, failed.Repositories[0].Checkout.Files)
			}
		})
	}
}
