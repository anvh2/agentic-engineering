package core_test

import (
	"cmp"
	"context"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	exemodels "github.com/anvh2/agentic-engineering/app/internal/service/execution/models"
)

// A FinishTurn retry after the terminal state was stored must still finish the
// steps that come after it, rather than report a conflict and skip them.
func TestFinishRetryAfterTheTerminalStateRedoesTheLaterSteps(t *testing.T) {
	t.Run("session failure", func(t *testing.T) {
		f := newFixture(t)
		ctx := context.Background()
		_, lease := f.principal(f.claude)
		f.exec(`CREATE TRIGGER refuse_fail BEFORE UPDATE OF status ON execution_sessions
			WHEN NEW.status = 'FAILED' BEGIN SELECT RAISE(ABORT, 'injected'); END`)
		// A failed turn that never confirmed its native session fails the session.
		outcome := exemodels.TurnOutcome{Result: agent.TurnResult{ExitCode: 1}}
		if err := f.svc.FinishTurn(ctx, lease.TurnID, outcome); err == nil {
			t.Fatal("the injected session failure was not reported")
		}
		if got := f.turnStatus(lease.TurnID); got != "FAILED" {
			t.Fatalf("turn status = %q; the terminal state must be stored before the failure", got)
		}
		f.exec(`DROP TRIGGER refuse_fail`)
		if err := f.svc.FinishTurn(ctx, lease.TurnID, outcome); err != nil {
			t.Fatalf("retry: %v", err)
		}
		var session string
		if err := f.db.QueryRow(`SELECT s.status FROM execution_sessions s JOIN execution_turns t ON t.session_id = s.id
			WHERE t.id = ?`, lease.TurnID).Scan(&session); err != nil || session != "FAILED" {
			t.Fatalf("session status = %q, %v; the retry must fail the unconfirmed session", session, err)
		}
	})
	t.Run("usage", func(t *testing.T) {
		f := newFixture(t)
		ctx := context.Background()
		_, lease := f.principal(f.claude)
		f.exec(`CREATE TRIGGER refuse_usage BEFORE INSERT ON usage BEGIN SELECT RAISE(ABORT, 'injected'); END`)
		result := agent.TurnResult{NativeSessionID: lease.NativeSessionID, Usage: []agent.Usage{
			sessionTotal("claude-sonnet-4-6", 10, 0, 0, 5, 0.01, nil)}}
		if result.NativeSessionID == "" {
			result.NativeSessionID = codexThread
		}
		outcome := exemodels.TurnOutcome{Result: result}
		if err := f.svc.FinishTurn(ctx, lease.TurnID, outcome); err == nil {
			t.Fatal("the injected usage failure was not reported")
		}
		f.exec(`DROP TRIGGER refuse_usage`)
		if err := f.svc.FinishTurn(ctx, lease.TurnID, outcome); err != nil {
			t.Fatalf("retry: %v", err)
		}
		var rows int
		if err := f.db.QueryRow(`SELECT COUNT(*) FROM usage WHERE turn_id = ?`, lease.TurnID).Scan(&rows); err != nil || rows != 1 {
			t.Fatalf("usage rows = %d, %v; the retry must record the turn's usage once", rows, err)
		}
		if err := f.svc.FinishTurn(ctx, lease.TurnID, outcome); err == nil {
			t.Fatal("a call after a complete finish must still report that the turn is not running")
		}
	})
	t.Run("usage that never clears", func(t *testing.T) {
		f := newFixture(t)
		ctx := context.Background()
		_, lease := f.principal(f.claude)
		f.exec(`CREATE TRIGGER refuse_usage BEFORE INSERT ON usage BEGIN SELECT RAISE(ABORT, 'injected'); END`)
		outcome := exemodels.TurnOutcome{Result: agent.TurnResult{NativeSessionID: cmp.Or(lease.NativeSessionID, codexThread),
			Usage: []agent.Usage{sessionTotal("claude-sonnet-4-6", 10, 0, 0, 5, 0.01, nil)}}}
		var errs []error
		for range 3 {
			errs = append(errs, f.svc.FinishTurn(ctx, lease.TurnID, outcome))
		}
		if errs[0] == nil || errs[1] == nil || errs[2] != nil {
			t.Fatalf("errors = %v; want two failures, then the turn finished without its usage", errs)
		}
		if got := f.turnStatus(lease.TurnID); got != "SUCCEEDED" {
			t.Fatalf("turn status = %q; a usage failure must not change the stored outcome", got)
		}
		spend, err := f.store.ExecutionSpend(ctx, f.obj.ID)
		if err != nil || spend.TurnsWithoutUsage != 1 {
			t.Fatalf("the turn must count as without usage for budget coverage: %+v %v", spend, err)
		}
	})
}

func (f *fixture) exec(query string) {
	f.t.Helper()
	if _, err := f.db.Exec(query); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) turnStatus(turnID int64) string {
	f.t.Helper()
	var status string
	if err := f.db.QueryRow(`SELECT status FROM execution_turns WHERE id = ?`, turnID).Scan(&status); err != nil {
		f.t.Fatal(err)
	}
	return status
}
