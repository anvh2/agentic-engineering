//go:build stress

package stress_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// G7 verification (bb5e2fac): the app is closed while a turn's terminal state
// is being retried because another connection holds the SQLite write lock.
// Startup already interrupts a RUNNING turn, so shutdown does not need the
// retries: closing should take no longer than the app's ShutdownTimeout (30 s,
// config/config.go), and the next start must leave no RUNNING turn behind.
func TestShutdownDuringTheTerminalStateRetryIsBounded(t *testing.T) {
	// The app waits ShutdownTimeout (30 s, config/config.go) for its workers.
	// With the lock held, the turn's last terminal-state write and the
	// execution's shutdown checkpoint each wait out SQLite's busy timeout
	// (10 s) once before giving up, so allow one busy timeout beyond it. The
	// unbounded retry window (2 min) must not count.
	const shutdownTimeout = 30*time.Second + 10*time.Second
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
	close(locked)
	// The native-session write (10 s) and the BeforeFinish flush (10 s) time
	// out first; by then the terminal-state retry loop is running.
	time.Sleep(25 * time.Second)

	begin := time.Now()
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		f.Close(t)
	}()
	var took time.Duration
	select {
	case <-closed:
		took = time.Since(begin)
	case <-time.After(150 * time.Second):
	}
	if _, err := holder.ExecContext(ctx, `ROLLBACK`); err != nil {
		t.Fatal(err)
	}
	if err := holder.Close(); err != nil {
		t.Fatal(err)
	}
	if took == 0 {
		<-closed
		took = time.Since(begin)
		t.Logf("shutdown returned only %s after it began, after the lock was released", took)
	}
	t.Logf("shutdown took %s with the write lock held", took)
	if took > shutdownTimeout {
		t.Errorf("shutdown took %s while another connection held the write lock, want at most %s: "+
			"the terminal-state retry (finishWindow, 2 min) keeps the runner from closing", took, shutdownTimeout)
	}

	f.Restart(t)
	var running int
	if err := f.SQL(t).QueryRow(`SELECT COUNT(*) FROM execution_turns WHERE status = 'RUNNING'`).Scan(&running); err != nil {
		t.Fatal(err)
	}
	if running != 0 {
		t.Fatalf("%d RUNNING turn(s) after restart", running)
	}
	f.CheckInvariants(t)
}
