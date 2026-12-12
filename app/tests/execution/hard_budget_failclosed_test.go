package execution_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"

	configuration "github.com/anvh2/agentic-engineering/app/internal/service/configuration/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"

	teammodel "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// failingAfter lets the first n settings reads through and fails every later one.
func failingAfter(n int32) func(func(context.Context) (configuration.DesktopSettings, error)) func(context.Context) (configuration.DesktopSettings, error) {
	var reads atomic.Int32
	return func(next func(context.Context) (configuration.DesktopSettings, error)) func(context.Context) (configuration.DesktopSettings, error) {
		return func(ctx context.Context) (configuration.DesktopSettings, error) {
			if reads.Add(1) > n {
				return configuration.DesktopSettings{}, errors.New("settings store unavailable")
			}
			return next(ctx)
		}
	}
}

// A budget that cannot be read may be a hard budget. The turn must not start,
// the reason must be recorded, and nothing may be reported as measured.
func TestUnreadableBudgetSettingsStopTheTurnInsteadOfFailingOpen(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria, Settings: failingAfter(0)})
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.Start(t)
	stopped := f.Wait(t, workflowapi.PhaseFailed)
	if stopped.Error != erp.IssueBudgetUnverifiable.Error() {
		t.Fatalf("error = %q, want the unverifiable budget code", stopped.Error)
	}
	if len(stopped.Runs) != 0 {
		t.Fatalf("no native turn may start while the budget is unknown: %+v", stopped.Runs)
	}
	if entries := budgetEntries(stopped); len(entries) != 1 {
		t.Fatalf("the stop must be recorded once: %v", entries)
	}
}

func TestHardBudgetRejectsHarnessWithoutCostOrNativeCapBeforeFirstTurn(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria, AssigneeHarness: teammodel.HarnessCodex})
	f.SetBudget(t, 400, configuration.BudgetEnforcementHard)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.Start(t)
	stopped := f.Wait(t, workflowapi.PhaseFailed)
	if stopped.Error != erp.IssueBudgetUnverifiable.Error() || len(stopped.Runs) != 0 {
		t.Fatalf("unpriced harness started under HARD: error=%q runs=%+v", stopped.Error, stopped.Runs)
	}
	if entries := budgetEntries(stopped); len(entries) != 1 {
		t.Fatalf("the decision must be recorded once: %v", entries)
	}
}

// Once this execution has read a warn-only budget, a later read failure cannot
// turn it into a hard one, so it keeps running and says the budget was not read.
func TestUnreadableSettingsKeepRunningUnderAKnownWarnOnlyBudget(t *testing.T) {
	// Reads: attempt trace start (1), first turn gate (2); the review gate fails.
	f := execfixture.New(t, execfixture.Options{Description: testCriteria, Settings: failingAfter(2)})
	f.SetBudget(t, 4000, configuration.BudgetEnforcementWarn)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(kindOf(f.Harnesses.ReviewerHarness))))
	f.Start(t)
	view := f.Wait(t, workflowapi.PhaseInReview)
	if entries := budgetEntries(view); len(entries) != 1 {
		t.Fatalf("the unreadable budget must be reported once: %v", entries)
	}
}

// The budget policy is persisted for every attempt, including when no budget is
// set, so a trace can always say which policy applied.
func TestBudgetPolicyIsRecordedForEveryAttemptEvenWithoutABudget(t *testing.T) {
	sink := &batchSink{}
	recorder, err := tracing.New(sink, tracing.Config{})
	if err != nil {
		t.Fatal(err)
	}
	f := execfixture.New(t, execfixture.Options{Description: testCriteria, Tracer: recorder})
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(kindOf(f.Harnesses.ReviewerHarness))))
	f.Start(t)
	f.Wait(t, workflowapi.PhaseInReview)
	if err := recorder.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	policy := sink.events("budget.policy")
	if len(policy) != 1 || policy[0].Attributes["status"] != "DISABLED" || policy[0].Attributes["limit_micro_usd"] != "none" {
		t.Fatalf("budget.policy = %+v", policy)
	}
}
