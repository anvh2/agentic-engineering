package sqlite

import (
	"context"
	"errors"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

type startedExecution struct {
	Issue     int64
	Execution models.Execution
	Attempt   models.ExecutionAttempt
}

func startExecution(t *testing.T, db *Store, project int64, cancelActive bool) startedExecution {
	t.Helper()
	ctx := context.Background()
	issue := newIssue(project, "work")
	issueID, err := db.CreateIssue(ctx, issue)
	if err != nil {
		t.Fatal(err)
	}
	return startAnother(t, db, issueID, cancelActive)
}

func startAnother(t *testing.T, db *Store, issueID int64, cancelActive bool) startedExecution {
	t.Helper()
	execution, attempt, err := db.StartExecution(context.Background(),
		models.Execution{IssueID: issueID, Phase: models.ExecutionPhasePreparing}, models.ExecutionAttempt{Number: 1}, cancelActive)
	if err != nil {
		t.Fatal(err)
	}
	return startedExecution{Issue: issueID, Execution: execution, Attempt: attempt}
}

func TestStartExecutionCreatesTheFirstAttemptTheIssueConversationAndMovesTheIssue(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	started := startExecution(t, db, seedProject(t, db, "ONE"), false)

	if started.Execution.ID == 0 || started.Execution.Version != 1 || started.Attempt.Number != 1 || started.Attempt.Status != models.AttemptStatusInProgress {
		t.Fatalf("started = %+v", started)
	}
	issue, err := db.Issue(ctx, started.Issue)
	if err != nil || issue.Status != models.IssueStatusInProgress {
		t.Fatalf("issue = %+v, %v", issue.Issue, err)
	}
	last := issue.Activities[len(issue.Activities)-1]
	if last.Actor != models.ActorRuntime || last.Metadata.From != models.IssueStatusTodo || last.Metadata.To != models.IssueStatusInProgress {
		t.Fatalf("last activity = %+v", last)
	}
	conversation, err := db.Conversation(ctx, models.ConversationTypeIssue, "1", nil)
	if err != nil || conversation.ID == 0 {
		t.Fatalf("conversation = %+v, %v", conversation, err)
	}
	active, err := db.ActiveExecution(ctx, started.Issue)
	if err != nil || active.ID != started.Execution.ID {
		t.Fatalf("active = %+v, %v", active, err)
	}
}

func TestStartFreshCancelsTheOldExecutionAndItsAttemptsInOneTransaction(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	first := startExecution(t, db, seedProject(t, db, "ONE"), false)
	if _, _, err := db.StartExecution(ctx, models.Execution{IssueID: first.Issue, Phase: models.ExecutionPhasePreparing}, models.ExecutionAttempt{Number: 1}, false); !errors.Is(err, store.ErrStale) {
		t.Fatalf("a second active execution without Start Fresh = %v", err)
	}
	second := startAnother(t, db, first.Issue, true)
	if second.Execution.ID == first.Execution.ID {
		t.Fatal("Start Fresh reused the execution")
	}
	old, err := db.Execution(ctx, first.Execution.ID)
	if err != nil || old.Phase != models.ExecutionPhaseCancelled || old.Version != 2 {
		t.Fatalf("old execution = %+v, %v", old, err)
	}
	attempts, err := db.Attempts(ctx, first.Execution.ID)
	if err != nil || len(attempts) != 1 || attempts[0].Status != models.AttemptStatusCancelled {
		t.Fatalf("old attempts = %+v, %v", attempts, err)
	}
	active, err := db.ActiveExecution(ctx, first.Issue)
	if err != nil || active.ID != second.Execution.ID {
		t.Fatalf("active = %+v, %v", active, err)
	}
	if _, _, err := db.StartExecution(ctx, models.Execution{IssueID: 404, Phase: models.ExecutionPhasePreparing}, models.ExecutionAttempt{}, false); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("a missing issue = %v", err)
	}
}

func TestSaveExecutionChecksTheVersionAndMovesTheIssueWithEveryPhase(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	started := startExecution(t, db, seedProject(t, db, "ONE"), false)
	execution := started.Execution

	status := func() models.IssueStatus {
		issue, err := db.Issue(ctx, started.Issue)
		if err != nil {
			t.Fatal(err)
		}
		return issue.Status
	}
	save := func(phase models.ExecutionPhase, number int) models.Execution {
		t.Helper()
		execution.Phase = phase
		saved, _, err := db.SaveExecution(ctx, execution, models.ExecutionAttempt{Number: number})
		if err != nil {
			t.Fatalf("save %s: %v", phase, err)
		}
		execution = saved
		return saved
	}
	save(models.ExecutionPhaseRunning, 1)
	if status() != models.IssueStatusInProgress {
		t.Fatalf("running issue = %s", status())
	}
	save(models.ExecutionPhaseInReview, 1)
	if status() != models.IssueStatusInReview {
		t.Fatalf("in review issue = %s", status())
	}
	save(models.ExecutionPhaseFailed, 1)
	if status() != models.IssueStatusInProgress {
		t.Fatalf("a failure after review must send the issue back: %s", status())
	}
	if got := execution.Version; got != 4 {
		t.Fatalf("version = %d, want 4", got)
	}
	stale := execution
	stale.Version = 1
	if _, _, err := db.SaveExecution(ctx, stale, models.ExecutionAttempt{Number: 1}); !errors.Is(err, store.ErrStale) {
		t.Fatalf("a stale version = %v", err)
	}
	save(models.ExecutionPhaseRunning, 2)
	save(models.ExecutionPhaseInReview, 2)
	accepted := save(models.ExecutionPhaseAccepted, 2)
	if status() != models.IssueStatusDone || accepted.Phase != models.ExecutionPhaseAccepted {
		t.Fatalf("accepted issue = %s", status())
	}
	attempts, err := db.Attempts(ctx, execution.ID)
	if err != nil || len(attempts) != 2 || attempts[0].Status != models.AttemptStatusFailed || attempts[1].Status != models.AttemptStatusAccepted {
		t.Fatalf("attempts = %+v, %v", attempts, err)
	}
	if _, err := db.ActiveExecution(ctx, started.Issue); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("an accepted execution is no longer active: %v", err)
	}
}

func TestSaveExecutionWritesNothingWhenTheVersionIsStale(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	started := startExecution(t, db, seedProject(t, db, "ONE"), false)
	stale := started.Execution
	stale.Version, stale.Phase = 9, models.ExecutionPhaseInReview
	if _, _, err := db.SaveExecution(ctx, stale, models.ExecutionAttempt{Number: 2}); !errors.Is(err, store.ErrStale) {
		t.Fatalf("stale save = %v", err)
	}
	attempts, err := db.Attempts(ctx, started.Execution.ID)
	if err != nil || len(attempts) != 1 {
		t.Fatalf("a refused save left attempts %+v, %v", attempts, err)
	}
	issue, err := db.Issue(ctx, started.Issue)
	if err != nil || issue.Status != models.IssueStatusInProgress {
		t.Fatalf("a refused save moved the issue: %+v, %v", issue.Issue, err)
	}
}
