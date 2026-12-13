package core_test

import (
	"context"
	"errors"
	"testing"

	collaborationapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	exemodels "github.com/anvh2/agentic-engineering/app/internal/service/execution/models"

	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/coretest"
)

func TestReviewerReplayDoesNotDuplicateVerdictOrMessage(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	dir := t.TempDir()
	f.obj = coretest.SeedExecution(t, f.store,
		coretest.Member{Username: coretest.CodexHandle, Role: "Developer", Harness: models.HarnessCodex, Duty: models.DutyAssignee, Workdir: dir},
		coretest.Member{Username: coretest.ClaudeHandle, Role: "Reviewer", Harness: models.HarnessClaude, Duty: models.DutyReviewer, Workdir: dir})
	assignee, implemented := f.principal(f.obj.Participants[coretest.CodexHandle])
	handoff := collaborationapi.HandoffInput{
		ExecutionID: f.obj.ID,
		AttemptID:   f.obj.AttemptID,
		TurnID:      implemented.TurnID,
		Reviewer:    "claude-reviewer",
		Body:        "Handoff: ready",
	}
	if err := f.svc.HandOff(ctx, handoff); err != nil {
		t.Fatal(err)
	}
	verdict := collaborationapi.SubmitReviewInput{
		Verdict:      models.ReviewVerdictApproved,
		Summary:      "Approved fixture",
		Verification: "Inspected fixture",
	}
	if _, err := f.svc.SubmitReview(ctx, assignee, verdict); !errors.Is(err, erp.Forbidden) {
		t.Fatalf("assignee could review its own work: %v", err)
	}
	reviewer, lease := f.principal(f.obj.Participants[coretest.ClaudeHandle])
	first, err := f.svc.SubmitReview(ctx, reviewer, verdict)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := f.svc.SubmitReview(ctx, reviewer, verdict)
	if err != nil || replay.ID != first.ID || replay.Content != first.Content {
		t.Fatalf("review replay = %+v, error = %v, want original %+v", replay, err, first)
	}
	reviews, err := f.store.Reviews(ctx, f.obj.ID)
	if err != nil || len(reviews) != 1 {
		t.Fatalf("reviews = %d, error = %v, want one", len(reviews), err)
	}
	messages, err := f.store.Messages(ctx, f.obj.ID, 0, 10)
	if err != nil || len(messages) != 2 {
		t.Fatalf("messages = %d, error = %v, want the handoff and one review", len(messages), err)
	}
	outcome := exemodels.TurnOutcome{Result: agent.TurnResult{Interrupted: true}}
	if err := f.svc.FinishTurn(ctx, lease.TurnID, outcome); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SubmitReview(ctx, reviewer, verdict); !errors.Is(err, erp.Unauthenticated) {
		t.Fatalf("revoked reviewer could replay a verdict: %v", err)
	}
}
