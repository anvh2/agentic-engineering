package execution_test

import (
	"context"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
	"github.com/anvh2/agentic-engineering/app/internal/service/issues"
	"github.com/anvh2/agentic-engineering/app/internal/service/team"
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

// The model the native stream reports is recorded per run next to the one the
// runtime requested, and a disagreement is surfaced instead of being invisible
// in a Team profile that looked correct (audit finding F-04).
func TestEffectiveModelIsRecordedAndAMismatchIsReported(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: team.HarnessClaude, ReviewerHarness: team.HarnessCodex, Criteria: testCriteria,
	})
	f.SetResolver(func(harness, _ string) (string, error) {
		if harness == team.HarnessClaude {
			return "sonnet", nil
		}
		return "", nil
	})
	implement := f.Implement(change)
	implement.Observe = initObserver("claude-haiku-4-5-20251001")
	f.AssigneeAdapter().Queue(implement)
	f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	view := f.Wait(t, issues.PhaseInReview)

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
	f := execfixture.New(t, execfixture.Options{AssigneeHarness: team.HarnessClaude, ReviewerHarness: team.HarnessCodex, Criteria: testCriteria})
	f.SetResolver(func(harness, _ string) (string, error) {
		if harness == team.HarnessClaude {
			return "haiku", nil
		}
		return "", nil
	})
	implement := f.Implement(change)
	implement.Observe = initObserver("claude-haiku-4-5-20251001")
	f.AssigneeAdapter().Queue(implement)
	f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	view := f.Wait(t, issues.PhaseInReview)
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
