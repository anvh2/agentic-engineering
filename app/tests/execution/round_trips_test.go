package execution_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	collaborationapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/api"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"

	configuration "github.com/anvh2/agentic-engineering/app/internal/service/configuration/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

const objectiveMarker = "Objective (from the runtime"

// before wraps a scripted turn with a check of the state the runtime left for
// it, made as the turn's own agent before it does any work.
func before(f *execfixture.Fixture, check func(context.Context, agent.TurnSpec, execfixture.Collaborator) error, turn agentmock.Response) agentmock.Response {
	work := turn.Do
	turn.Do = func(ctx context.Context, spec agent.TurnSpec) error {
		if err := f.WithCollaborator(ctx, spec, func(c execfixture.Collaborator) error { return check(ctx, spec, c) }); err != nil {
			return err
		}
		if work == nil {
			return nil
		}
		return work(ctx, spec)
	}
	return turn
}

// M1 round-trip reduction: the runtime gives a new
// session the objective and its unread messages, so the agent needs no
// get_objective or read_messages call; a resumed session gets only
// the delta, and the review notice whose findings the revise prompt quotes is
// not repeated in full.
func TestRuntimeProvidesTheObjectiveTaskAndMessagesWithoutAgentRoundTrips(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	var checks []string
	record := func(format string, args ...any) error {
		checks = append(checks, fmt.Sprintf(format, args...))
		return nil
	}
	f.AssigneeAdapter().Queue(before(f, func(ctx context.Context, spec agent.TurnSpec, c execfixture.Collaborator) error {
		if _, err := c.Objective(ctx); err != nil {
			return err
		}
		// No tool call reports a blocker: the final response does.
		if want := `start your final response with a line "BLOCKED:"`; !strings.Contains(spec.Prompt, want) {
			return record("implement prompt lacks %q", want)
		}
		if strings.Contains(spec.Prompt, "update_task") {
			return record("implement prompt still names update_task")
		}
		return nil
	}, f.Implement(change)))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictChangesRequested, `[{"id":"AC-1","status":"FAILED","evidence":"lib.txt unchanged"}]`, nil))
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(before(f, func(ctx context.Context, _ agent.TurnSpec, c execfixture.Collaborator) error {
		unread, err := c.Unread(ctx)
		if err != nil {
			return err
		}
		// The first handoff was injected into the first review and marked read
		// when that turn succeeded; only the new handoff is unread.
		if len(unread) != 1 || !strings.HasPrefix(unread[0], "Handoff:") {
			return record("second review found unread %q, want only the new handoff", unread)
		}
		return nil
	}, f.Review(collmodel.VerdictApproved, verification(), passingTests(kindOf(f.Harnesses.ReviewerHarness)))))
	f.Start(t)
	f.Wait(t, workflowapi.PhaseInReview)
	if len(checks) > 0 {
		t.Fatal(strings.Join(checks, "\n"))
	}

	implement, revise := f.AssigneeAdapter().Specs()[0], f.AssigneeAdapter().Specs()[1]
	review, reReview := f.ReviewerAdapter().Specs()[0], f.ReviewerAdapter().Specs()[1]
	if !strings.Contains(implement.Prompt, objectiveMarker) || !strings.Contains(review.Prompt, objectiveMarker) {
		t.Fatal("a new session must get the objective from the runtime")
	}
	if revise.NativeSessionID == "" || reReview.NativeSessionID == "" {
		t.Fatal("the second turns must resume their sessions")
	}
	if strings.Contains(revise.Prompt, objectiveMarker) || strings.Contains(reReview.Prompt, objectiveMarker) {
		t.Fatal("a resumed session already holds the objective; it must not be sent again")
	}
	for name, prompt := range map[string]string{"implement": implement.Prompt, "review": review.Prompt, "re-review": reReview.Prompt} {
		if strings.Contains(prompt, "call get_objective") && !strings.Contains(prompt, "cut by the runtime") {
			t.Fatalf("%s prompt still asks for get_objective", name)
		}
		if strings.Contains(prompt, "call read_messages") || strings.Contains(prompt, "SUBMITTED") {
			t.Fatalf("%s prompt still asks for read_messages or a submission call:\n%s", name, prompt)
		}
	}
	if !strings.Contains(review.Prompt, "Unread messages for you") || !strings.Contains(review.Prompt, "Handoff:") {
		t.Fatalf("the review must carry the handoff:\n%s", review.Prompt)
	}
	if !strings.Contains(revise.Prompt, "review verdict CHANGES_REQUESTED; its findings are quoted above") ||
		strings.Count(revise.Prompt, "lib.txt unchanged") != 1 {
		t.Fatalf("the revise prompt must quote the findings once and condense the review notice:\n%s", revise.Prompt)
	}
}

// Messages injected into a turn that fails stay unread: the cursor moves only
// after the turn succeeded, so nothing the agent never saw is lost.
func TestInjectedMessagesStayUnreadWhenTheTurnFails(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	var reviewer string
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(agentmock.Response{
		Do: func(ctx context.Context, spec agent.TurnSpec) error {
			principal, err := f.Core.Authenticate(ctx, spec.Token)
			if err != nil {
				return err
			}
			reviewer = principal.ParticipantID
			return errors.New("native turn failed")
		},
	})
	f.Start(t)
	f.Wait(t, workflowapi.PhaseFailed)

	review := f.ReviewerAdapter().Specs()[0]
	if !strings.Contains(review.Prompt, "Handoff:") {
		t.Fatal("the failed review was given the handoff")
	}
	page, err := f.Core.UnreadMessages(context.Background(), reviewer, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(page.Messages, func(m collaborationapi.Message) bool { return strings.HasPrefix(m.Body, "Handoff:") }) {
		t.Fatalf("a failed turn marked its injected messages read: %+v", page.Messages)
	}
}

// A session created under one launch profile is never resumed under another:
// the native process was configured for the first (§3, G4).
func TestProfileChangeBetweenTurnsStartsANewSession(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.AssigneeAdapter().Queue(f.Implement(change))
	rejected := f.Review(collmodel.VerdictChangesRequested, `[{"id":"AC-1","status":"FAILED","evidence":"lib.txt unchanged"}]`, nil)
	review := rejected.Do
	rejected.Do = func(ctx context.Context, spec agent.TurnSpec) error {
		if err := review(ctx, spec); err != nil {
			return err
		}
		f.SetNativeProfile(t, configuration.NativeProfileLean)
		return nil
	}
	f.ReviewerAdapter().Queue(rejected)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(kindOf(f.Harnesses.ReviewerHarness))))
	f.Start(t)
	f.Wait(t, workflowapi.PhaseInReview)

	for name, specs := range map[string][]agent.TurnSpec{"assignee": f.AssigneeAdapter().Specs(), "reviewer": f.ReviewerAdapter().Specs()} {
		if len(specs) != 2 {
			t.Fatalf("%s: %d turns", name, len(specs))
		}
		first, second := specs[0], specs[1]
		if first.Launch.Lean() || !second.Launch.Lean() {
			t.Fatalf("%s: profiles %s then %s", name, first.Launch.Fingerprint(), second.Launch.Fingerprint())
		}
		if second.NativeSessionID != "" || second.Instructions == "" || !strings.Contains(second.Prompt, objectiveMarker) {
			t.Fatalf("%s: a LEAN turn resumed the NATIVE session (session %q)", name, second.NativeSessionID)
		}
	}
}
