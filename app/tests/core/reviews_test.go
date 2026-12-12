package core_test

import (
	"context"
	"errors"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	collaborationapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/api"
	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"

	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/coretest"
)

func TestReviewerReplayDoesNotDuplicateVerdictOrMessage(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	dir := t.TempDir()
	input := runtimeapi.ObjectiveInput{
		ExecutionUID: coretest.SeedExecution(t, f.db),
		Participants: []runtimeapi.ParticipantInput{
			{Agent: "codex", Role: "Developer", Workdir: dir, Duty: runtimemodel.DutyAssignee},
			{Agent: "claude", Role: "Reviewer", Workdir: dir, Duty: runtimemodel.DutyReviewer},
		},
	}
	objective, err := f.svc.CreateObjective(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	assignee, implemented := f.principal(objective.Participants["codex-developer"])
	handoff := collaborationapi.HandoffInput{
		ObjectiveID: objective.ID,
		TurnID:      implemented.TurnID,
		Reviewer:    "claude-reviewer",
		Body:        "Handoff: ready",
	}
	if err := f.svc.HandOff(ctx, handoff); err != nil {
		t.Fatal(err)
	}
	verdict := collaborationapi.SubmitReviewInput{
		Verdict:      collmodel.VerdictApproved,
		Summary:      "Approved fixture",
		Verification: "Inspected fixture",
	}
	if _, err := f.svc.SubmitReview(ctx, assignee, verdict); !errors.Is(err, erp.Forbidden) {
		t.Fatalf("assignee could review its own work: %v", err)
	}
	reviewer, lease := f.principal(objective.Participants["claude-reviewer"])
	first, err := f.svc.SubmitReview(ctx, reviewer, verdict)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := f.svc.SubmitReview(ctx, reviewer, verdict)
	if err != nil || replay != first {
		t.Fatalf("review replay = %+v, error = %v, want original %+v", replay, err, first)
	}
	reviews, err := f.svc.ListReviews(ctx, objective.ID)
	if err != nil || len(reviews) != 1 {
		t.Fatalf("reviews = %d, error = %v, want one", len(reviews), err)
	}
	messages, err := f.svc.ListMessages(ctx, objective.ID, 0, 10)
	if err != nil || len(messages) != 2 {
		t.Fatalf("messages = %d, error = %v, want the handoff and one review", len(messages), err)
	}
	outcome := runtimeapi.TurnOutcome{Result: agent.TurnResult{Interrupted: true}}
	if err := f.svc.FinishTurn(ctx, lease.TurnID, outcome); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SubmitReview(ctx, reviewer, verdict); !errors.Is(err, erp.Unauthenticated) {
		t.Fatalf("revoked reviewer could replay a verdict: %v", err)
	}
	if err := f.svc.FinishTurn(ctx, implemented.TurnID, outcome); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.AcceptObjective(ctx, objective.ID, first.ID); err != nil {
		t.Fatalf("Director could not accept the approved work: %v", err)
	}
}
