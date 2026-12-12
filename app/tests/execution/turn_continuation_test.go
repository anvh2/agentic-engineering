package execution_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"

	teammodel "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// replayClaude makes a scripted turn report what the real Claude adapter reads
// from a process that writes the given recording, in the turn's own session.
func replayClaude(t *testing.T, response agentmock.Response, recording string) agentmock.Response {
	t.Helper()
	script := filepath.Join(t.TempDir(), "claude")
	var replayed agent.TurnResult
	response.Observe = func(ctx context.Context, spec agent.TurnSpec) ([]agent.Event, error) {
		body := fmt.Sprintf("#!/bin/sh\ncat >/dev/null\nexec sed 's/bench-t03-developer/%s/' '%s'\n",
			agentmock.SessionID(agent.Claude, spec), recording)
		if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
			return nil, err
		}
		spec.Binary.Path = script
		var (
			events []agent.Event
			err    error
		)
		replayed, err = agent.ClaudeAdapter{}.Run(ctx, spec, func(e agent.Event) { events = append(events, e) })
		if err != nil {
			return nil, err
		}
		if replayed.NativeError != "" || replayed.ExitCode != 0 {
			return nil, fmt.Errorf("replayed turn failed: exit code %d, %q", replayed.ExitCode, replayed.NativeError)
		}
		return events, nil
	}
	response.Usage = func(agent.TurnSpec) []agent.Usage { return replayed.Usage }
	return response
}

// A turn that Claude continued twice after its first result (#185) is one turn:
// one handoff, one review, and its whole usage counted once, also after the
// application restarts.
func TestContinuedClaudeTurnIsHandedOffAndReviewedOnce(t *testing.T) {
	recording, err := filepath.Abs("../../internal/external/agent/testdata/bench-t03-claude-continuation.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: teammodel.HarnessClaude,
		ReviewerHarness: teammodel.HarnessCodex,
		Description:     testCriteria,
	})
	f.AssigneeAdapter().Queue(replayClaude(t, f.Implement(change), recording))
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	f.Wait(t, workflowapi.PhaseInReview)
	assertOnce := func(view workflowapi.Execution) {
		t.Helper()
		if len(view.Runs) != 2 || view.ReviewRounds != 1 || view.Runs[0].State != "SUCCEEDED" || view.Runs[0].Error != "" {
			t.Fatalf("rounds=%d runs=%+v", view.ReviewRounds, view.Runs)
		}
		if len(view.Runs[0].Usage) != 1 {
			t.Fatalf("usage = %+v", view.Runs[0].Usage)
		}
		u := view.Runs[0].Usage[0]
		if *u.InputTokens != 106+3_520_773+83_562 || *u.Output != 17_076 || *u.CostUSD != 0.8572973 || u.Partial {
			t.Fatalf("usage = %d in, %d out, $%v, partial=%t", *u.InputTokens, *u.Output, *u.CostUSD, u.Partial)
		}
	}
	assertOnce(f.View(t))
	f.Restart(t)
	assertOnce(f.View(t))
	if f.AssigneeAdapter().Calls() != 1 || f.ReviewerAdapter().Calls() != 1 {
		t.Fatalf("turns: assignee %d, reviewer %d", f.AssigneeAdapter().Calls(), f.ReviewerAdapter().Calls())
	}
}

// A contradiction in the stream still fails the turn, and the record names it
// instead of pointing at the evidence file.
func TestContradictoryClaudeTurnKeepsItsReason(t *testing.T) {
	const reason = "duplicate Claude terminal event"
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: teammodel.HarnessClaude,
		ReviewerHarness: teammodel.HarnessCodex,
		Description:     testCriteria,
	})
	f.AssigneeAdapter().Queue(agentmock.Response{
		Result: agent.TurnResult{NativeError: reason},
		Do:     func(context.Context, agent.TurnSpec) error { return nil },
	})
	f.Start(t)
	view := f.Wait(t, workflowapi.PhaseFailed)
	if len(view.Runs) != 1 || view.Runs[0].State != "FAILED" || view.Runs[0].Error != reason {
		t.Fatalf("runs = %+v", view.Runs)
	}
	if f.ReviewerAdapter().Calls() != 0 {
		t.Fatal("a failed turn was reviewed")
	}
}
