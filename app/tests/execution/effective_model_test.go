package execution_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

func initObserver(model string) func(context.Context, agent.TurnSpec) ([]agent.Event, error) {
	return func(_ context.Context, spec agent.TurnSpec) ([]agent.Event, error) {
		return []agent.Event{agentmock.InitEvent(agentmock.SessionID(agent.Claude, spec), model)}, nil
	}
}

func TestEffortEvidenceSeparatesRequestedFromObserved(t *testing.T) {
	fixtureOptions := execfixture.Options{
		AssigneeHarness: models.HarnessClaude,
		ReviewerHarness: models.HarnessCodex,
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
	review := f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex))
	review.Observe = func(_ context.Context, spec agent.TurnSpec) ([]agent.Event, error) {
		if spec.Effort != "xhigh" {
			t.Fatalf("Codex effort not requested: %q", spec.Effort)
		}
		return []agent.Event{{Type: "effort.observed", Raw: json.RawMessage(`{"effort":"high"}`)}}, nil
	}
	f.AssigneeAdapter().Queue(implement)
	f.ReviewerAdapter().Queue(review)
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseInReview)
	if len(view.Runs) < 2 || view.Runs[0].Metadata.Launch.Effort != "high" {
		t.Fatalf("Claude effort evidence: %+v", view.Runs)
	}
	if view.Runs[1].Metadata.Launch.Effort != "xhigh" {
		t.Fatalf("Codex effort evidence: %+v", view.Runs[1])
	}
}

func TestResolvedModelIsRecordedInTurnLaunch(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: models.HarnessClaude,
		ReviewerHarness: models.HarnessCodex,
		Description:     testCriteria,
	})
	f.SetResolver(func(harness models.Harness, _ string) (string, error) {
		if harness == models.HarnessClaude {
			return "sonnet", nil
		}
		return "", nil
	})
	implement := f.Implement(change)
	implement.Observe = initObserver("claude-haiku-4-5-20251001")
	f.AssigneeAdapter().Queue(implement)
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseInReview)

	assignee, reviewer := view.Runs[0], view.Runs[1]
	if assignee.Metadata.Launch.Model != "sonnet" {
		t.Fatalf("assignee launch = %+v", assignee.Metadata.Launch)
	}
	if reviewer.Metadata.Launch.Model != "" {
		t.Fatalf("reviewer launch = %+v", reviewer.Metadata.Launch)
	}
}

func TestResolvedModelAliasIsRecorded(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: models.HarnessClaude,
		ReviewerHarness: models.HarnessCodex,
		Description:     testCriteria,
	})
	f.SetResolver(func(harness models.Harness, _ string) (string, error) {
		if harness == models.HarnessClaude {
			return "haiku", nil
		}
		return "", nil
	})
	implement := f.Implement(change)
	implement.Observe = initObserver("claude-haiku-4-5-20251001")
	f.AssigneeAdapter().Queue(implement)
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseInReview)
	if view.Runs[0].Metadata.Launch.Model != "haiku" {
		t.Fatalf("resolved alias was not persisted: %+v", view.Runs[0].Metadata.Launch)
	}
}

func TestUnsupportedEffortFailsPreflightBeforeDispatch(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: models.HarnessClaude,
		ReviewerHarness: models.HarnessCodex,
		AssigneeEffort:  "xhigh",
		Description:     testCriteria,
	})
	queueSuccess(f, change)
	f.Start(t)
	failed := f.Wait(t, models.ExecutionPhaseFailed)
	if len(failed.Runs) != 0 {
		t.Fatalf("a native turn was dispatched with an unsupported effort: %d runs", len(failed.Runs))
	}
	report := activityText(t, f, f.IssueID, "preflight")
	for _, want := range []string{"PREFLIGHT_EFFORT_UNSUPPORTED", "low, medium, high"} {
		if !strings.Contains(report, want) {
			t.Errorf("report lacks %q:\n%s", want, report)
		}
	}
}
