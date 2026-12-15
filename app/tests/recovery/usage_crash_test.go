package recovery_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"modernc.org/sqlite"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

const (
	usageCrashEnv   = "AE_TEST_USAGE_CRASH_SEED"
	usageCrashPoint = "AE_TEST_USAGE_CRASH_POINT"
	usageCrashCode  = 9
)

// usageCrashTriggers make the child process die at one write of
// runtime.FinishTurn (internal/service/execution/runtime/turns.go). Each runs
// a test-only SQLite function that calls os.Exit, so nothing after that write
// runs, as with a SIGKILL at that point.
var usageCrashTriggers = map[string]string{
	// At the first usage insert: the turn's usage is not stored yet. Before
	// 9ecc3b94 this point came after the turn was committed SUCCEEDED.
	"before the usage write": `CREATE TRIGGER qa_crash BEFORE INSERT ON usage BEGIN SELECT qa_exit(); END`,
	// At the write that moves the turn out of RUNNING: on the fix branch the
	// turn's usage is already committed.
	"after the usage write, before the turn leaves RUNNING": `CREATE TRIGGER qa_crash BEFORE UPDATE OF status ON execution_turns
		WHEN OLD.status = 'RUNNING' AND NEW.status <> 'RUNNING' BEGIN SELECT qa_exit(); END`,
}

func knownUsage() agent.Usage {
	input, output, zero, cost := int64(1200), int64(300), int64(0), 0.25
	return agent.Usage{
		Provider:      agent.Claude,
		Model:         "mock-model",
		UncachedInput: &input,
		CacheRead:     &zero,
		CacheWrite:    &zero,
		Output:        &output,
		// A fresh invocation, charged in full (not a session total).
		CostUSDEstimate: &cost,
	}
}

// TestUsageCrashHelper is the child process of
// TestKillBetweenFinishTurnAndUsageKeepsUsageOrRecoversIt. It does nothing
// unless the parent sets usageCrashEnv and usageCrashPoint.
func TestUsageCrashHelper(t *testing.T) {
	path := os.Getenv(usageCrashEnv)
	if path == "" {
		return
	}
	if err := sqlite.RegisterScalarFunction("qa_exit", 0, func(*sqlite.FunctionContext, []driver.Value) (driver.Value, error) {
		os.Exit(usageCrashCode)
		return nil, nil
	}); err != nil {
		t.Fatal(err)
	}
	var seed execfixture.Seed
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &seed); err != nil {
		t.Fatal(err)
	}
	f := execfixture.Open(t, seed, execfixture.Options{})
	if _, err := f.SQL(t).Exec(usageCrashTriggers[os.Getenv(usageCrashPoint)]); err != nil {
		t.Fatal(err)
	}
	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "after\n"}, knownUsage()))
	f.Start(t)
	time.Sleep(time.Minute)
	t.Fatal("the turn finished without storing usage; the crash point was never reached")
}

// G2 / P-29: the process dies inside runtime.FinishTurn, around the usage
// write. The invariant: a turn never leaves RUNNING without its usage; a crash
// before the usage is stored leaves a RUNNING turn that startup interrupts and
// sends through the interrupted-turn usage recovery (here a Claude transcript);
// usage that was stored is kept once and never counted twice, even when a
// transcript for the same session is also readable.
//
// This replaces the first version of this test (be57fa42), which asserted
// that a HARD budget still runs after a crash before the usage write. That
// window is now the ordinary "crash mid-turn" case: the tokens of an
// interrupted turn are recovered as PARTIAL with no cost, and a HARD budget
// fails closed on partial spend by design (budget.Decide, PARTIAL_SPEND). The
// HARD assertion is kept for the window where the usage was produced and
// stored, and the new assertions pin what the old one could not see: the
// status the turn is left in, recovery from the transcript, and no double count.
func TestKillBetweenFinishTurnAndUsageKeepsUsageOrRecoversIt(t *testing.T) {
	t.Run("before the usage write", func(t *testing.T) {
		f, turn := crashAroundTheUsageWrite(t, "before the usage write")
		if turn.Status != models.TurnStatusInterrupted {
			t.Fatalf("crashed turn status = %s, want %s: a turn must not leave RUNNING before its usage is stored",
				turn.Status, models.TurnStatusInterrupted)
		}
		check := func(when string) {
			t.Helper()
			usage := turnUsage(t, f, turn.ID)
			if len(usage) != 1 || usage[0].Model != transcriptModel || usage[0].Coverage != models.UsageCoveragePartial ||
				usage[0].CostMicroUSD != nil {
				t.Fatalf("%s: usage = %+v, want the one PARTIAL row recovered from the transcript", when, usage)
			}
			if input := got(usage[0].UncachedInput) + got(usage[0].CacheRead) + got(usage[0].CacheWrite); input != 110937 || got(usage[0].Output) != 1830 {
				t.Fatalf("%s: recovered %d in, %d out; want 110937, 1830", when, input, got(usage[0].Output))
			}
		}
		check("after restart")
		f.Restart(t)
		check("after a second restart")

		// The interrupted turn's cost is unknown, so a HARD budget fails closed
		// (PARTIAL_SPEND) instead of passing silently; WARN still runs.
		f.SetBudget(t, 1_000_000, models.BudgetEnforcementHard)
		f.Start(t)
		hard := f.WaitIdle(t)
		if hard.Phase == models.ExecutionPhaseInReview || hard.Metadata.Cause != models.ExecutionCauseBudget || len(hard.Runs) != 1 {
			t.Fatalf("retry under HARD after a turn with unknown cost ended in %s (cause %q, error %q, %d runs), "+
				"want a BUDGET stop before any new turn", hard.Phase, hard.Metadata.Cause, hard.Metadata.Error, len(hard.Runs))
		}
		t.Logf("HARD retry: %s (cause %q, error %q)", hard.Phase, hard.Metadata.Cause, hard.Metadata.Error)
		f.SetBudget(t, 1_000_000, models.BudgetEnforcementWarn)
		f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "after\n"}, knownUsage()))
		f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, execfixture.Passed(""), nil))
		f.Start(t)
		if warn := f.WaitIdle(t); warn.Phase != models.ExecutionPhaseInReview {
			t.Fatalf("retry under WARN ended in %s (error %q), want %s", warn.Phase, warn.Metadata.Error, models.ExecutionPhaseInReview)
		}
		check("after the retry")
		f.CheckInvariants(t)
	})

	t.Run("after the usage write, before the turn leaves RUNNING", func(t *testing.T) {
		f, turn := crashAroundTheUsageWrite(t, "after the usage write, before the turn leaves RUNNING")
		if turn.Status != models.TurnStatusInterrupted {
			t.Fatalf("crashed turn status = %s, want %s", turn.Status, models.TurnStatusInterrupted)
		}
		check := func(when string) {
			t.Helper()
			usage := turnUsage(t, f, turn.ID)
			if len(usage) != 1 || usage[0].Model != "mock-model" || usage[0].Coverage != models.UsageCoverageComplete ||
				got(usage[0].UncachedInput) != 1200 || got(usage[0].Output) != 300 || got(usage[0].CostMicroUSD) != 250_000 {
				t.Fatalf("%s: usage = %+v, want exactly the one stored row (1200 in, 300 out, 250000 micro-USD), "+
					"not a second one recovered from the transcript", when, usage)
			}
		}
		check("after restart")
		spend, err := f.DB.ExecutionSpend(context.Background(), f.View(t).ID)
		if err != nil {
			t.Fatal(err)
		}
		if spend.ReportedRecords != 1 || spend.UnreportedRecords != 0 || spend.TurnsWithoutUsage != 0 || spend.CostMicroUSD != 250_000 {
			t.Fatalf("spend = %+v, want one reported record of 250000 micro-USD and no unmeasured turn", spend)
		}
		f.Restart(t)
		check("after a second restart")

		// Budget consequence (R-18): with a HARD budget far above the turn's
		// cost, a retry must be able to run.
		f.SetBudget(t, 1_000_000, models.BudgetEnforcementHard)
		f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "after\n"}, knownUsage()))
		f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, execfixture.Passed(""), nil))
		f.Start(t)
		if after := f.WaitIdle(t); after.Phase != models.ExecutionPhaseInReview {
			t.Fatalf("retry under a HARD budget of 10,000 dollars ended in %s (cause %q, error %q), want %s",
				after.Phase, after.Metadata.Cause, after.Metadata.Error, models.ExecutionPhaseInReview)
		}
		check("after the retry")
		f.CheckInvariants(t)
	})
}

// crashAroundTheUsageWrite runs one AgentMock Claude turn with knownUsage in a
// child process that dies at the given point, writes a readable Claude
// transcript for the turn's session (with token counts that differ from
// knownUsage), and reopens the fixture so startup recovery runs.
func crashAroundTheUsageWrite(t *testing.T, point string) (*execfixture.Fixture, executionapi.Turn) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	// Both members on Claude: a HARD budget always stops before a Codex turn
	// (budget.DecisionHarnessUnmeasurable), whatever was recorded, so a Codex
	// reviewer would hide the effect under test. The first version of this
	// test used the default Codex reviewer, so its HARD retry could never
	// reach review.
	seed := execfixture.Create(t, t.TempDir(), execfixture.Options{ReviewerHarness: models.HarnessClaude})
	path := filepath.Join(seed.Dir, "seed.json")
	raw, err := json.Marshal(seed)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	var output strings.Builder
	helper := exec.CommandContext(ctx, binary, "-test.run=^TestUsageCrashHelper$", "-test.v")
	helper.Env = append(os.Environ(), usageCrashEnv+"="+path, usageCrashPoint+"="+point)
	helper.Stdout, helper.Stderr = &output, &output
	err = helper.Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != usageCrashCode {
		t.Fatalf("helper did not die at %q (err %v):\n%s", point, err, output.String())
	}

	// Remove the test-only trigger, and find the crashed turn's native session.
	db, err := sql.Open("sqlite", filepath.Join(seed.Dir, "runtime.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DROP TRIGGER qa_crash`); err != nil {
		t.Fatal(err)
	}
	var session string
	if err := db.QueryRow(`SELECT s.native_session_id FROM execution_turns t
		JOIN execution_sessions s ON s.id = t.session_id ORDER BY t.id LIMIT 1`).Scan(&session); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if session == "" {
		t.Fatal("the crashed turn has no native session id")
	}
	writeTranscript(t, home, "-work", session, lostRequests(t, time.Now(), session))

	f := execfixture.Open(t, seed, execfixture.Options{})
	view := f.View(t)
	if len(view.Runs) != 1 {
		t.Fatalf("runs = %+v, want the one crashed turn", view.Runs)
	}
	t.Logf("after restart: phase=%s, turn %d %s, usage rows %d", view.Phase, view.Runs[0].ID, view.Runs[0].Status, len(view.Runs[0].Usage))
	return f, view.Runs[0]
}
