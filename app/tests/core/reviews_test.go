package core_test

import (
	"context"
	"errors"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	collaboration "github.com/anvh2/agentic-engineering/app/internal/service/collaboration"
	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	execruntime "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime"
	coordination "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/coretest"
)

func TestReviewerReplayDoesNotDuplicateVerdictOrMessage(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	dir := t.TempDir()
	input := execruntime.ObjectiveInput{
		ExecutionUID: coretest.SeedExecution(t, f.db),
		Participants: []execruntime.ParticipantInput{
			{Agent: "codex", Role: "Developer", Workdir: dir, Duty: coordination.DutyAssignee},
			{Agent: "claude", Role: "Reviewer", Workdir: dir, Duty: coordination.DutyReviewer},
		},
	}
	objective, err := f.svc.CreateObjective(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	assignee, implemented := f.principal(objective.Participants["codex-developer"])
	handoff := collaboration.HandoffInput{ObjectiveID: objective.ID, TurnID: implemented.TurnID, Reviewer: "claude-reviewer", Body: "Handoff: ready"}
	if err := f.svc.HandOff(ctx, handoff); err != nil {
		t.Fatal(err)
	}
	verdict := collaboration.SubmitReviewInput{Verdict: collmodel.VerdictApproved, Summary: "Approved fixture", Verification: "Inspected fixture"}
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
	outcome := execruntime.TurnOutcome{Result: agent.TurnResult{Interrupted: true}}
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
