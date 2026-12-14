package execution_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// G1 / P-25: the application has one event writer for every execution
// (cmd/collaboration.go). A batch that fails for execution A (a conflicting
// replay returns store.ErrStale, internal/store/sqlite/events.go) must not fail
// execution B, which runs after it in the same process.
func TestOneExecutionsBadEventDoesNotFailAnotherExecution(t *testing.T) {
	var (
		f     *execfixture.Fixture
		calls atomic.Int32
	)
	f = execfixture.New(t, execfixture.Options{
		Description: testCriteria,
		WriteEvents: func(ctx context.Context, events []models.ExecutionEvent) error {
			if calls.Add(1) == 1 {
				// Execution A's first batch hits a conflicting replay.
				return store.ErrStale
			}
			return f.DB.WriteExecutionEvents(ctx, events)
		},
	})
	// Execution A: its events are refused once. Whatever A's outcome, it must end.
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(execfixture.KindOf(f.Harnesses.ReviewerHarness))))
	f.Start(t)
	a := f.WaitIdle(t)
	t.Logf("execution A ended in %s (%q)", a.Phase, a.Metadata.Error)

	// Execution B: a different issue in the same project, same process.
	other := f.AddIssue(t, f.Project, "B")
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(execfixture.KindOf(f.Harnesses.ReviewerHarness))))
	f.StartIssue(t, other, false)
	b := f.WaitIssueIdle(t, other)
	if b.Phase != models.ExecutionPhaseInReview {
		t.Fatalf("execution B phase = %s (error %q), want %s: A's refused batch poisoned the shared event writer",
			b.Phase, b.Metadata.Error, models.ExecutionPhaseInReview)
	}
	var events int
	if err := f.SQL(t).QueryRow(`SELECT COUNT(*) FROM execution_events e
		JOIN execution_turns t ON t.id = e.turn_id
		JOIN execution_sessions s ON s.id = t.session_id
		JOIN execution_participants p ON p.id = s.participant_id
		JOIN executions x ON x.id = p.execution_id
		WHERE x.issue_id = ?`, other).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events == 0 {
		t.Fatal("execution B has no persisted events")
	}
	f.CheckInvariants(t)
}

// G1 verification: when one turn's events are refused for good, they are not
// dropped silently. That turn must not succeed (its execution is told through
// the failed enqueue or the BeforeFinish flush), none of its events is half
// written, and another execution in the same process still runs to review
// with its events persisted.
func TestPermanentlyRefusedEventsFailOnlyTheirOwnTurn(t *testing.T) {
	var (
		f        *execfixture.Fixture
		poisoned atomic.Int64
	)
	refused := errors.New("qa: the events of this turn are refused for good")
	f = execfixture.New(t, execfixture.Options{
		Description: testCriteria,
		WriteEvents: func(ctx context.Context, events []models.ExecutionEvent) error {
			poisoned.CompareAndSwap(0, events[0].TurnID)
			for _, event := range events {
				if event.TurnID == poisoned.Load() {
					return refused
				}
			}
			return f.DB.WriteExecutionEvents(ctx, events)
		},
	})
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.Start(t)
	a := f.WaitIdle(t)
	turn := poisoned.Load()
	if turn == 0 {
		t.Fatal("no event batch was written")
	}
	t.Logf("execution A ended in %s (%q); refused turn %d", a.Phase, a.Metadata.Error, turn)
	var (
		status    string
		persisted int
	)
	db := f.SQL(t)
	if err := db.QueryRow(`SELECT status FROM execution_turns WHERE id = ?`, turn).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM execution_events WHERE turn_id = ?`, turn).Scan(&persisted); err != nil {
		t.Fatal(err)
	}
	if status == string(models.TurnStatusSucceeded) || a.Phase == models.ExecutionPhaseInReview {
		t.Fatalf("turn %d is %s and execution A is %s with %d of its events written: refused events were dropped silently",
			turn, status, a.Phase, persisted)
	}
	if persisted != 0 {
		t.Fatalf("turn %d has %d events although every batch of it was refused", turn, persisted)
	}

	other := f.AddIssue(t, f.Project, "B")
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(execfixture.KindOf(f.Harnesses.ReviewerHarness))))
	f.StartIssue(t, other, false)
	b := f.WaitIssueIdle(t, other)
	if b.Phase != models.ExecutionPhaseInReview {
		t.Fatalf("execution B phase = %s (error %q), want %s: A's refused turn failed another execution",
			b.Phase, b.Metadata.Error, models.ExecutionPhaseInReview)
	}
	var events int
	if err := db.QueryRow(`SELECT COUNT(*) FROM execution_events e
		JOIN execution_turns t ON t.id = e.turn_id
		JOIN execution_sessions s ON s.id = t.session_id
		JOIN execution_participants p ON p.id = s.participant_id
		JOIN executions x ON x.id = p.execution_id
		WHERE x.issue_id = ?`, other).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events == 0 {
		t.Fatal("execution B has no persisted events")
	}
	f.CheckInvariants(t)
}
