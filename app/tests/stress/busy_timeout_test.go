//go:build stress

package stress_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// G7 / P-24: another connection (a second pool or process) holds the SQLite
// write lock longer than busy_timeout (10 s, internal/store/sqlite/storage.go)
// while a turn streams events and finishes. Desired: the writes fail cleanly,
// nothing is left half-written, and once the lock is released the same
// process can retry that issue and run another one to review.
func TestWriterBlockedPastBusyTimeoutFailsCleanly(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: criteria})
	kind := execfixture.KindOf(f.Harnesses.AssigneeHarness)
	started, locked := make(chan struct{}), make(chan struct{})
	f.AssigneeAdapter().Queue(agentmock.Response{
		Result: agent.TurnResult{FinalText: "Updated the files and checked them."},
		Observe: func(ctx context.Context, _ agent.TurnSpec) ([]agent.Event, error) {
			close(started)
			select {
			case <-locked:
			case <-ctx.Done():
			}
			return agentmock.CommandEvents(kind, 1, "go test ./...", true), nil
		},
		Do: func(_ context.Context, spec agent.TurnSpec) error {
			return execfixture.WriteFiles(spec, map[string]string{"0/hello.txt": "after\n", "1/lib.txt": "v2\n"})
		},
	})
	f.Start(t)
	select {
	case <-started:
	case <-time.After(60 * time.Second):
		t.Fatal("the turn never started")
	}

	other, err := sql.Open("sqlite", "file:"+filepath.Join(f.Dir, "runtime.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = other.Close() })
	ctx := context.Background()
	holder, err := other.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := holder.ExecContext(ctx, `BEGIN IMMEDIATE`); err != nil {
		t.Fatal(err)
	}
	close(locked) // the turn now emits its events and finishes while the lock is held
	// Two busy timeouts and a margin: the native-session write and the event
	// flush queued behind it both wait longer than busy_timeout.
	time.Sleep(22 * time.Second)
	if _, err := holder.ExecContext(ctx, `ROLLBACK`); err != nil {
		t.Fatal(err)
	}
	if err := holder.Close(); err != nil {
		t.Fatal(err)
	}

	first := f.WaitIdle(t)
	t.Logf("blocked execution ended in %s (cause %q, error %q)", first.Phase, first.Metadata.Cause, first.Metadata.Error)
	if first.Phase == models.ExecutionPhaseAccepted {
		t.Fatal("an execution whose writes timed out must not be accepted")
	}
	f.CheckInvariants(t)

	// After release, a second issue runs to review in the same process.
	next := f.AddIssue(t, f.Project, "AFTER")
	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "after\n", "1/lib.txt": "v2\n"}))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, execfixture.Passed("", "go test ./..."),
		agentmock.CommandEvents(execfixture.KindOf(f.Harnesses.ReviewerHarness), 1, "go test ./...", true)))
	f.StartIssue(t, next, false)
	if got := f.WaitIssueIdle(t, next); got.Phase != models.ExecutionPhaseInReview {
		t.Errorf("an execution started after the lock was released ended in %s (error %q), want %s",
			got.Phase, got.Metadata.Error, models.ExecutionPhaseInReview)
	}

	// And the blocked issue can be retried.
	if first.Phase != models.ExecutionPhaseInReview {
		f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "after\n", "1/lib.txt": "v2\n"}))
		f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, execfixture.Passed("", "go test ./..."),
			agentmock.CommandEvents(execfixture.KindOf(f.Harnesses.ReviewerHarness), 1, "go test ./...", true)))
		f.Start(t)
		if got := f.WaitIdle(t); got.Phase != models.ExecutionPhaseInReview {
			t.Errorf("retry of the blocked issue ended in %s (error %q), want %s", got.Phase, got.Metadata.Error, models.ExecutionPhaseInReview)
		}
	}
	f.CheckInvariants(t)
}
