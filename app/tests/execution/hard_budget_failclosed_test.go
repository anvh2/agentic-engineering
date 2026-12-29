package execution_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

func failingAfter(n int32) func(func(context.Context) (models.Settings, error)) func(context.Context) (models.Settings, error) {
	var reads atomic.Int32
	return func(next func(context.Context) (models.Settings, error)) func(context.Context) (models.Settings, error) {
		return func(ctx context.Context) (models.Settings, error) {
			if reads.Add(1) > n {
				return models.Settings{}, errors.New("settings store unavailable")
			}
			return next(ctx)
		}
	}
}

func TestUnreadableBudgetSettingsStopTheTurnInsteadOfFailingOpen(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria, Settings: failingAfter(0)})
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.Start(t)
	stopped := f.Wait(t, models.ExecutionPhaseFailed)
	if stopped.Metadata.Error != erp.IssueBudgetUnverifiable.Error() {
		t.Fatalf("error = %q, want the unverifiable budget code", stopped.Metadata.Error)
	}
	if len(stopped.Runs) != 0 {
		t.Fatalf("no native turn may start while the budget is unknown: %+v", stopped.Runs)
	}
	if entries := budgetEntries(t, f, stopped.IssueID); len(entries) != 1 {
		t.Fatalf("the stop must be recorded once: %v", entries)
	}
}

func TestHardBudgetRejectsHarnessWithoutCostOrNativeCapBeforeFirstTurn(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria, AssigneeHarness: models.HarnessCodex})
	f.SetBudget(t, 400, models.BudgetEnforcementHard)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.Start(t)
	stopped := f.Wait(t, models.ExecutionPhaseFailed)
	if stopped.Metadata.Error != erp.IssueBudgetUnverifiable.Error() || len(stopped.Runs) != 0 {
		t.Fatalf("unpriced harness started under HARD: error=%q runs=%+v", stopped.Metadata.Error, stopped.Runs)
	}
	if entries := budgetEntries(t, f, stopped.IssueID); len(entries) != 1 {
		t.Fatalf("the decision must be recorded once: %v", entries)
	}
}

// The store fails after the sixth settings read: the budget is known by then.
// Six is the four reads the budget needed plus the two the launch resolution
// makes (the preflight and the turn), which also fall back to the last known
// choices instead of failing the run.
func TestUnreadableSettingsKeepRunningUnderAKnownWarnOnlyBudget(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria, Settings: failingAfter(6)})
	f.SetBudget(t, 4000, models.BudgetEnforcementWarn)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(execfixture.KindOf(f.Harnesses.ReviewerHarness))))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseInReview)
	if entries := budgetEntries(t, f, view.IssueID); len(entries) != 1 {
		t.Fatalf("the unreadable budget must be reported once: %v", entries)
	}
}

func TestBudgetPolicyIsRecordedForEveryAttemptEvenWithoutABudget(t *testing.T) {
	sink := &batchSink{}
	recorder, err := tracing.New(sink, tracing.Config{})
	if err != nil {
		t.Fatal(err)
	}
	f := execfixture.New(t, execfixture.Options{Description: testCriteria, Tracer: recorder})
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(execfixture.KindOf(f.Harnesses.ReviewerHarness))))
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseInReview)
	if err := recorder.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	policy := sink.events("budget.policy")
	if len(policy) != 1 || policy[0].Attributes["status"] != "DISABLED" || policy[0].Attributes["limit_micro_usd"] != "none" {
		t.Fatalf("budget.policy = %+v", policy)
	}
}
