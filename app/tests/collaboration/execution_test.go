//go:build integration

package collaboration_test

import (
	"context"
	"slices"
	"testing"
	"time"

	collaborationapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

func TestWorkflowOverRealMCPInBothDirections(t *testing.T) {
	cases := []struct {
		name     string
		assignee models.Harness
		reviewer models.Harness
		kind     agent.Kind
	}{
		{
			name:     "claude implements, codex reviews",
			assignee: models.HarnessClaude,
			reviewer: models.HarnessCodex,
			kind:     agent.Codex,
		},
		{
			name:     "codex implements, claude reviews",
			assignee: models.HarnessCodex,
			reviewer: models.HarnessClaude,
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
			f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, `[{"id":"AC-1","status":"FAILED","evidence":"lib.txt unchanged"}]`, nil))
			f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "after\n", "1/lib.txt": "v2\n"}))
			f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, execfixture.Passed("", "go test ./..."),
				agentmock.CommandEvents(tc.kind, 1, "go test ./...", true)))
			f.Start(t)

			var first agent.TurnSpec
			select {
			case first = <-sent:
			case <-time.After(30 * time.Second):
				t.Fatal("assignee turn did not send")
			}
			live := f.View(t)
			messages := f.Conversation(t, live.IssueID, 0)
			if !live.Active || !slices.ContainsFunc(messages, func(m collaborationapi.Message) bool { return m.Sender == "dev" && m.Recipient == "rev" }) {
				t.Fatalf("message not visible while the turn runs: %+v", messages)
			}
			close(release)
			view := f.Wait(t, models.ExecutionPhaseInReview)
			messages = f.Conversation(t, view.IssueID, 0)
			if view.Metadata.ReviewRounds != 2 || len(view.Runs) != 4 || len(messages) < 5 {
				t.Fatalf("rounds=%d runs=%d messages=%d", view.Metadata.ReviewRounds, len(view.Runs), len(messages))
			}
			for _, run := range view.Runs {
				if run.Status != models.TurnStatusSucceeded {
					t.Fatalf("run = %+v", run)
				}
			}
			if collaborator, err := f.Collaborate(context.Background(), first); err == nil {
				_ = collaborator.Close()
				t.Fatal("a finished turn's token must be refused by the endpoint")
			}
			accepted, err := f.Service.Accept(context.Background(), f.IssueID, "")
			if err != nil || accepted.Phase != models.ExecutionPhaseAccepted {
				t.Fatalf("accept: %v %s", err, accepted.Phase)
			}
		})
	}
}
