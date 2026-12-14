package execution_test

import (
	"context"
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
