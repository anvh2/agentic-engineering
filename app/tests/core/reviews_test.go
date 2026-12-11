package core_test

import (
	"context"
	"errors"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
)

func TestReviewerReplayDoesNotDuplicateVerdictOrMessage(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	project, err := f.svc.CreateProject(ctx, "review fixture", "")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	input := core.ObjectiveInput{
		ProjectID: project.ID,
		Title:     "Review replay",
		Participants: []core.ParticipantInput{
			{Agent: "codex", Role: "Developer", Workdir: dir, Duty: core.DutyAssignee},
			{Agent: "claude", Role: "Reviewer", Workdir: dir, Duty: core.DutyReviewer},
		},
		Tasks: []core.TaskInput{{Title: "Verify review replay"}},
	}
	objective, err := f.svc.CreateObjective(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	assignee, _ := f.principal(objective.Participants["codex-developer"])
	task, err := f.svc.AssignTask(ctx, objective.ID, objective.Tasks[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	update := core.UpdateTaskInput{TaskID: task.ID, ExpectedRevision: task.Revision, Status: core.TaskSubmitted}
	task, err = f.svc.UpdateTask(ctx, assignee, update)
	if err != nil {
		t.Fatal(err)
	}
	verdict := core.SubmitReviewInput{Verdict: core.VerdictApproved, Summary: "Approved fixture", Verification: "Inspected fixture"}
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
	if err != nil || len(messages) != 1 {
		t.Fatalf("review messages = %d, error = %v, want one", len(messages), err)
	}
	outcome := core.TurnOutcome{Result: agent.TurnResult{Interrupted: true}}
	if err := f.svc.FinishTurn(ctx, lease.TurnID, outcome); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SubmitReview(ctx, reviewer, verdict); !errors.Is(err, erp.Unauthenticated) {
		t.Fatalf("revoked reviewer could replay a verdict: %v", err)
	}
	if _, err := f.svc.SetTaskVerdict(ctx, objective.ID, task.ID, task.Revision, true, "Director accepted"); err != nil {
		t.Fatalf("Director could not accept the approved task: %v", err)
	}
}
