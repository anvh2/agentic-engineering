package core

import (
	"context"
	"errors"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
)

func TestReviewerReplayDoesNotDuplicateVerdictOrMessage(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	project, err := f.svc.CreateProject(ctx, "review fixture", "")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	input := ObjectiveInput{
		ProjectID: project.ID,
		Title:     "Review replay",
		Participants: []ParticipantInput{
			{Agent: "codex", Role: "Developer", Workdir: dir, Duty: DutyAssignee},
			{Agent: "claude", Role: "Reviewer", Workdir: dir, Duty: DutyReviewer},
		},
		Tasks: []TaskInput{{Title: "Verify review replay"}},
	}
	objective, err := f.svc.CreateObjective(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	assignee, _ := f.principal(objective.Participants["codex-developer"])
	task, err := f.svc.ClaimTask(ctx, assignee, objective.Tasks[0].ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	update := UpdateTaskInput{TaskID: task.ID, ExpectedRevision: task.Revision, Status: TaskSubmitted}
	task, err = f.svc.UpdateTask(ctx, assignee, update)
	if err != nil {
		t.Fatal(err)
	}
	verdict := SubmitReviewInput{Verdict: VerdictApproved, Summary: "Approved fixture", Verification: "Inspected fixture"}
	if _, err := f.svc.SubmitReview(ctx, assignee, verdict); !errors.Is(err, ErrForbidden) {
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
	outcome := TurnOutcome{Result: agent.TurnResult{Interrupted: true}}
	if err := f.svc.FinishTurn(ctx, lease.TurnID, outcome); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SubmitReview(ctx, reviewer, verdict); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("revoked reviewer could replay a verdict: %v", err)
	}
	if _, err := f.svc.SetTaskVerdict(ctx, objective.ID, task.ID, task.Revision, true, "Director accepted"); err != nil {
		t.Fatalf("Director could not accept the approved task: %v", err)
	}
}
