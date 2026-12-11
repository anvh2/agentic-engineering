package core_test

import (
	"context"
	"errors"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
)

// The runtime hands a finished turn over: the task is submitted and the
// reviewer gets one message, both or neither, once per turn. Work the assignee
// blocked is not handed over.
func TestHandOffSubmitsTheTaskAndMessagesTheReviewerOncePerTurn(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	project, err := f.svc.CreateProject(ctx, "Handoff", "")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	objective, err := f.svc.CreateObjective(ctx, core.ObjectiveInput{
		ProjectID: project.ID,
		Title:     "handoff",
		Participants: []core.ParticipantInput{
			{Agent: "codex", Role: "Developer", Duty: core.DutyAssignee, Workdir: dir},
			{Agent: "claude", Role: "Reviewer", Duty: core.DutyReviewer, Workdir: dir},
		},
		Tasks: []core.TaskInput{{Title: "implement"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	taskID := objective.Tasks[0].ID
	principal, lease := f.principal(objective.Participants["codex-developer"])
	assigned, err := f.svc.AssignTask(ctx, objective.ID, taskID)
	if err != nil {
		t.Fatal(err)
	}
	messages := func() []core.Message {
		t.Helper()
		sent, err := f.svc.ListMessages(ctx, objective.ID, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		return sent
	}

	in := core.HandoffInput{ObjectiveID: objective.ID, TurnID: lease.TurnID, Reviewer: "claude-reviewer", Body: "Handoff: done", Summary: "done"}
	blocked, err := f.svc.UpdateTask(ctx, principal, core.UpdateTaskInput{TaskID: taskID, ExpectedRevision: assigned.Revision, Status: core.TaskBlocked, Summary: "waiting"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.HandOff(ctx, taskID, in); !errors.Is(err, erp.Conflict) || len(messages()) != 0 {
		t.Fatalf("blocked work was handed over: %v, %d messages", err, len(messages()))
	}
	if _, err := f.svc.AssignTask(ctx, objective.ID, taskID); err != nil {
		t.Fatal(err)
	}
	unknown := in
	unknown.Reviewer = "nobody"
	if _, err := f.svc.HandOff(ctx, taskID, unknown); err == nil {
		t.Fatal("a handoff to nobody was accepted")
	}

	first, err := f.svc.HandOff(ctx, taskID, in)
	if err != nil {
		t.Fatal(err)
	}
	if first.Status != core.TaskSubmitted || first.Summary != "done" || first.Revision != blocked.Revision+2 {
		t.Fatalf("task = %+v, want it submitted once after the reassignment", first)
	}
	replay, err := f.svc.HandOff(ctx, taskID, in)
	if err != nil || replay.Revision != first.Revision {
		t.Fatalf("replay = %+v, %v; want revision %d", replay, err, first.Revision)
	}
	if sent := messages(); len(sent) != 1 || sent[0].From != "codex-developer" || sent[0].To != "claude-reviewer" || sent[0].Body != in.Body {
		t.Fatalf("messages = %+v, want the one handoff", sent)
	}
}
