package execution_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"

	teammodel "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// initObserver announces the turn's own native session with the given model,
// the way Claude's first stream event does.
func initObserver(model string) func(context.Context, agent.TurnSpec) ([]agent.Event, error) {
	return func(_ context.Context, spec agent.TurnSpec) ([]agent.Event, error) {
		return []agent.Event{agentmock.InitEvent(agentmock.SessionID(agent.Claude, spec), model)}, nil
	}
}

func TestEffortEvidenceSeparatesRequestedFromObserved(t *testing.T) {
	fixtureOptions := execfixture.Options{
		AssigneeHarness: teammodel.HarnessClaude,
		ReviewerHarness: teammodel.HarnessCodex,
		AssigneeEffort:  "high",
		ReviewerEffort:  "xhigh",
		Description:     testCriteria,
	}
	f := execfixture.New(t, fixtureOptions)
	implement := f.Implement(change)
	implement.Observe = func(_ context.Context, spec agent.TurnSpec) ([]agent.Event, error) {
		if spec.Effort != "high" {
			t.Fatalf("Claude effort not requested: %q", spec.Effort)
		}
		return []agent.Event{agentmock.InitEvent(agentmock.SessionID(agent.Claude, spec), "claude-haiku-4-5-20251001")}, nil
	}
	review := f.Review(collmodel.VerdictApproved, verification(), passingTests(agent.Codex))
	review.Observe = func(_ context.Context, spec agent.TurnSpec) ([]agent.Event, error) {
		if spec.Effort != "xhigh" {
			t.Fatalf("Codex effort not requested: %q", spec.Effort)
		}
		return []agent.Event{{Type: "effort.observed", Raw: json.RawMessage(`{"effort":"high"}`)}}, nil
	}
	f.AssigneeAdapter().Queue(implement)
	f.ReviewerAdapter().Queue(review)
	f.Start(t)
	view := f.Wait(t, workflowapi.PhaseInReview)
	if len(view.Runs) < 2 || view.Runs[0].ConfiguredEffort != "high" || view.Runs[0].RequestedEffort != "high" ||
		view.Runs[0].EffectiveEffort != "" || view.Runs[0].EffortCheck != agent.ModelUnavailable {
		t.Fatalf("Claude effort evidence: %+v", view.Runs)
	}
	if view.Runs[1].ConfiguredEffort != "xhigh" || view.Runs[1].RequestedEffort != "xhigh" ||
		view.Runs[1].EffectiveEffort != "high" || view.Runs[1].EffortCheck != agent.ModelMismatch {
		t.Fatalf("Codex effort evidence: %+v", view.Runs[1])
	}
}

// The model the native stream reports is recorded per run next to the one the
// runtime requested, and a disagreement is surfaced instead of being invisible
// in a Team profile that looked correct (audit finding F-04).
func TestEffectiveModelIsRecordedAndAMismatchIsReported(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: teammodel.HarnessClaude,
		ReviewerHarness: teammodel.HarnessCodex,
		Description:     testCriteria,
	})
	f.SetResolver(func(harness, _ string) (string, error) {
		if harness == teammodel.HarnessClaude {
			return "sonnet", nil
		}
		return "", nil
	})
	implement := f.Implement(change)
	implement.Observe = initObserver("claude-haiku-4-5-20251001")
	f.AssigneeAdapter().Queue(implement)
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	view := f.Wait(t, workflowapi.PhaseInReview)

	assignee, reviewer := view.Runs[0], view.Runs[1]
	if assignee.RequestedModel != "sonnet" || assignee.EffectiveModel != "claude-haiku-4-5-20251001" || assignee.ModelCheck != agent.ModelMismatch {
		t.Fatalf("assignee model evidence = %+v", assignee)
	}
	if assignee.BinaryVersion != "mock-1" {
		t.Fatalf("binary version = %q", assignee.BinaryVersion)
	}
	if reviewer.ModelCheck != agent.ModelUnavailable || reviewer.EffectiveModel != "" {
		t.Fatalf("a stream that names no model must be UNAVAILABLE, never assumed: %+v", reviewer)
	}
	var warned int
	for _, a := range view.Activity {
		if a.Kind == "model" {
			warned++
		}
	}
	if warned != 1 {
		t.Fatalf("a mismatch must be reported exactly once, got %d", warned)
	}
}

func TestEffectiveModelThatAgreesRaisesNoWarning(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: teammodel.HarnessClaude,
		ReviewerHarness: teammodel.HarnessCodex,
		Description:     testCriteria,
	})
	f.SetResolver(func(harness, _ string) (string, error) {
		if harness == teammodel.HarnessClaude {
			return "haiku", nil
		}
		return "", nil
	})
	implement := f.Implement(change)
	implement.Observe = initObserver("claude-haiku-4-5-20251001")
	f.AssigneeAdapter().Queue(implement)
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	view := f.Wait(t, workflowapi.PhaseInReview)
	// An alias names a family, never a version, so agreement on the family is
	// all the runtime can confirm; it must not be reported as an exact match.
	if view.Runs[0].ModelCheck != agent.ModelFamilyMatch {
		t.Fatalf("an alias whose family agrees with the reported model must be a family match: %+v", view.Runs[0])
	}
	for _, a := range view.Activity {
		if a.Kind == "model" {
			t.Fatalf("unexpected model warning: %+v", a)
		}
	}
}

// A profile whose effort its harness cannot accept (here a hand-edited record
// that bypassed Team validation) stops at preflight with an actionable report
// and dispatches no native turn.
func TestUnsupportedEffortFailsPreflightBeforeDispatch(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: teammodel.HarnessClaude,
		ReviewerHarness: teammodel.HarnessCodex,
		AssigneeEffort:  "xhigh",
		Description:     testCriteria,
	})
	queueSuccess(f, change)
	f.Start(t)
	failed := f.Wait(t, workflowapi.PhaseFailed)
	if len(failed.Runs) != 0 {
		t.Fatalf("a native turn was dispatched with an unsupported effort: %d runs", len(failed.Runs))
	}
	report := activityText(failed, "preflight")
	for _, want := range []string{"PREFLIGHT_EFFORT_UNSUPPORTED", "low, medium, high"} {
		if !strings.Contains(report, want) {
			t.Errorf("report lacks %q:\n%s", want, report)
		}
	}
}
