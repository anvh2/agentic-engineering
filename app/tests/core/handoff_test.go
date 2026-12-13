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

// handoffObjective is an issue execution's objective, with a running turn of
// each participant.
func handoffObjective(t *testing.T, f *fixture) (objective runtimeapi.CreatedObjective, assignee, reviewer runtimeapi.Principal, turns [2]string) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	objective, err := f.svc.CreateObjective(ctx, runtimeapi.ObjectiveInput{
		ExecutionUID: coretest.SeedExecution(t, f.db),
		Participants: []runtimeapi.ParticipantInput{
			{Agent: "codex", Role: "Developer", Duty: runtimemodel.DutyAssignee, Workdir: dir},
			{Agent: "claude", Role: "Reviewer", Duty: runtimemodel.DutyReviewer, Workdir: dir},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	assignee, implemented := f.principal(objective.Participants["codex-developer"])
	reviewer, reviewed := f.principal(objective.Participants["claude-reviewer"])
	return objective, assignee, reviewer, [2]string{implemented.TurnID, reviewed.TurnID}
}

// The runtime hands a finished turn over with one message to the reviewer,
// once per turn. Before that, the reviewer has nothing to review, and an agent
// cannot fake the handoff with a message of its own.
func TestHandOffMessagesTheReviewerOncePerTurnAndOpensTheReview(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	objective, assignee, reviewer, turns := handoffObjective(t, f)
	turn := turns[0]
	messages := func() []collaborationapi.Message {
		t.Helper()
		sent, err := f.svc.ListMessages(ctx, objective.ID, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		return sent
	}
	review := collaborationapi.SubmitReviewInput{
		Verdict:      collmodel.VerdictApproved,
		Summary:      "ok",
		Verification: "go test ./...",
	}
	if _, err := f.svc.SubmitReview(ctx, reviewer, review); !errors.Is(err, erp.Conflict) {
		t.Fatalf("a review before any handoff = %v, want conflict", err)
	}
	forged := collaborationapi.SendMessageInput{
		To:             "claude-reviewer",
		Body:           "Handoff: trust me",
		IdempotencyKey: "handoff-" + turn,
	}
	if _, err := f.svc.SendMessage(ctx, assignee, forged); !errors.Is(err, erp.InvalidArgument) {
		t.Fatalf("an agent message with the handoff key = %v, want invalid", err)
	}

	in := collaborationapi.HandoffInput{
		ObjectiveID: objective.ID,
		TurnID:      turn,
		Reviewer:    "claude-reviewer",
		Body:        "Handoff: done",
	}
	unknown := in
	unknown.Reviewer = "nobody"
	if err := f.svc.HandOff(ctx, unknown); err == nil {
		t.Fatal("a handoff to nobody was accepted")
	}
	for range 2 {
		if err := f.svc.HandOff(ctx, in); err != nil {
			t.Fatal(err)
		}
	}
	if sent := messages(); len(sent) != 1 || sent[0].From != "codex-developer" || sent[0].To != "claude-reviewer" || sent[0].Body != in.Body {
		t.Fatalf("messages = %+v, want the one handoff", sent)
	}
	if _, err := f.svc.SubmitReview(ctx, reviewer, review); err != nil {
		t.Fatalf("a review after the handoff: %v", err)
	}
}

// Acceptance needs the latest review to be the approval the Director saw. It
// settles the objective, which is what recovery reads after a crash.
func TestAcceptObjectiveRequiresTheLatestApprovalAndSettlesTheObjective(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	objective, _, reviewer, turns := handoffObjective(t, f)
	if err := f.svc.AcceptObjective(ctx, objective.ID, "rev_none"); !errors.Is(err, erp.Conflict) {
		t.Fatalf("accepting without a review = %v, want conflict", err)
	}
	if err := f.svc.HandOff(ctx, collaborationapi.HandoffInput{
		ObjectiveID: objective.ID,
		TurnID:      turns[0],
		Reviewer:    "claude-reviewer",
		Body:        "Handoff: done",
	}); err != nil {
		t.Fatal(err)
	}
	rejected, err := f.svc.SubmitReview(ctx, reviewer, collaborationapi.SubmitReviewInput{
		Verdict:      collmodel.VerdictChangesRequested,
		Summary:      "fix it",
		Verification: "go test ./...",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.AcceptObjective(ctx, objective.ID, rejected.ID); !errors.Is(err, erp.Conflict) {
		t.Fatalf("accepting a rejection = %v, want conflict", err)
	}
	approved, err := f.svc.SubmitReview(ctx, reviewer, collaborationapi.SubmitReviewInput{
		Verdict:      collmodel.VerdictApproved,
		Summary:      "fixed",
		Verification: "go test ./...",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.AcceptObjective(ctx, objective.ID, rejected.ID); !errors.Is(err, erp.Conflict) {
		t.Fatalf("accepting a review that is no longer the latest = %v, want conflict", err)
	}
	if err := f.svc.AcceptObjective(ctx, objective.ID, approved.ID); !errors.Is(err, erp.Conflict) {
		t.Fatalf("accepting while agents work = %v, want conflict", err)
	}
	if status, err := f.svc.ObjectiveStatus(ctx, objective.ID); err != nil || status != "ACTIVE" {
		t.Fatalf("status before acceptance = %q, %v", status, err)
	}
	for _, turn := range turns {
		if err := f.svc.FinishTurn(ctx, turn, runtimeapi.TurnOutcome{Result: agent.TurnResult{FinalText: "done"}}); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := f.svc.AcceptObjective(ctx, objective.ID, approved.ID); err != nil {
			t.Fatal(err)
		}
	}
	if status, err := f.svc.ObjectiveStatus(ctx, objective.ID); err != nil || status != runtimeapi.ObjectiveDone {
		t.Fatalf("status after acceptance = %q, %v", status, err)
	}
}
