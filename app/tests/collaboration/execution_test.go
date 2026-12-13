//go:build integration

package collaboration_test

import (
	"context"
	"slices"
	"testing"
	"time"

	collaborationapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/api"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"

	teammodel "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// The whole issue workflow over the authenticated loopback MCP endpoint.
func TestWorkflowOverRealMCPInBothDirections(t *testing.T) {
	cases := []struct {
		name     string
		assignee string
		reviewer string
		kind     agent.Kind
	}{
		{
			name:     "claude implements, codex reviews",
			assignee: teammodel.HarnessClaude,
			reviewer: teammodel.HarnessCodex,
			kind:     agent.Codex,
		},
		{
			name:     "codex implements, claude reviews",
			assignee: teammodel.HarnessCodex,
			reviewer: teammodel.HarnessClaude,
			kind:     agent.Claude,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := execfixture.New(t, execfixture.Options{
				AssigneeHarness: tc.assignee,
				ReviewerHarness: tc.reviewer,
				Description:     "The files are updated.\nThe test command passes.",
				MCP:             true,
			})
			release := make(chan struct{})
			sent := make(chan agent.TurnSpec, 1)
			// A message sent mid-turn is visible before the turn ends.
			f.AssigneeAdapter().Queue(agentmock.Response{
				Result: agent.TurnResult{FinalText: "first draft"},
				Do: func(ctx context.Context, spec agent.TurnSpec) error {
					collaborator, err := f.Collaborate(ctx, spec)
					if err != nil {
						return err
					}
					if err := collaborator.Send(ctx, "rev", "@rev starting on the greeting", "progress-1"); err != nil {
						return err
					}
					if err := collaborator.Close(); err != nil {
						return err
					}
					sent <- spec
					select {
					case <-release:
					case <-ctx.Done():
						return nil
					}
					return execfixture.WriteFiles(spec, map[string]string{"0/hello.txt": "draft\n"})
				},
			})
			f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictChangesRequested, `[{"id":"AC-1","status":"FAILED","evidence":"lib.txt unchanged"}]`, nil))
			f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "after\n", "1/lib.txt": "v2\n"}))
			f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, execfixture.Passed("", "go test ./..."),
				agentmock.CommandEvents(tc.kind, 1, "go test ./...", true)))
			f.Start(t)

			var first agent.TurnSpec
			select {
			case first = <-sent:
			case <-time.After(30 * time.Second):
				t.Fatal("assignee turn did not send")
			}
			live := f.View(t)
			if !live.Active || !slices.ContainsFunc(live.Messages, func(m collaborationapi.ConversationMessage) bool { return m.From == "dev" && m.To == "rev" }) {
				t.Fatalf("message not visible while the turn runs: %+v", live.Messages)
			}
			close(release)
			view := f.Wait(t, workflowapi.PhaseInReview)
			if view.ReviewRounds != 2 || len(view.Runs) != 4 || len(view.Messages) < 5 {
				t.Fatalf("rounds=%d runs=%d messages=%d", view.ReviewRounds, len(view.Runs), len(view.Messages))
			}
			for _, run := range view.Runs {
				if run.State != "SUCCEEDED" {
					t.Fatalf("run = %+v", run)
				}
			}
			if collaborator, err := f.Collaborate(context.Background(), first); err == nil {
				_ = collaborator.Close()
				t.Fatal("a finished turn's token must be refused by the endpoint")
			}
			accepted, err := f.Service.Accept(context.Background(), f.IssueID, "")
			if err != nil || accepted.Phase != workflowapi.PhaseAccepted {
				t.Fatalf("accept: %v %s", err, accepted.Phase)
			}
		})
	}
}
