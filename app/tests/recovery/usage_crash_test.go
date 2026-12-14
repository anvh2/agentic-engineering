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

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

const (
	usageCrashEnv  = "AE_TEST_USAGE_CRASH_SEED"
	usageCrashCode = 9
	// usageCrashTrigger makes the process die at the first usage insert, that
	// is right after runtime.FinishTurn committed the turn and before
	// usage.Report stored its usage (internal/service/execution/runtime/turns.go).
	usageCrashTrigger = `CREATE TRIGGER qa_crash_on_usage BEFORE INSERT ON usage BEGIN SELECT qa_exit(); END`
)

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
// unless the parent sets usageCrashEnv.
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
	if _, err := f.SQL(t).Exec(usageCrashTrigger); err != nil {
		t.Fatal(err)
	}
	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "after\n"}, knownUsage()))
	f.Start(t)
	time.Sleep(time.Minute)
	t.Fatal("the turn finished without storing usage; the crash point was never reached")
}

// G2 / P-29: the process dies after FinishTurn committed the turn and before
// usage.Report stored its usage. After restart the turn's usage must exist or
// be recovered, and the issue must not be left with unmeasured spend that
// blocks every later turn under a HARD budget (R-18).
func TestKillBetweenFinishTurnAndUsageKeepsUsageOrRecoversIt(t *testing.T) {
	seed := execfixture.Create(t, t.TempDir(), execfixture.Options{})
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
	helper.Env = append(os.Environ(), usageCrashEnv+"="+path)
	helper.Stdout, helper.Stderr = &output, &output
	err = helper.Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != usageCrashCode {
		t.Fatalf("helper did not die at the usage write (err %v):\n%s", err, output.String())
	}

	// Remove the test-only trigger so the restarted application can write usage.
	raw2, err := sql.Open("sqlite", filepath.Join(seed.Dir, "runtime.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw2.Exec(`DROP TRIGGER qa_crash_on_usage`); err != nil {
		t.Fatal(err)
	}
	if err := raw2.Close(); err != nil {
		t.Fatal(err)
	}

	f := execfixture.Open(t, seed, execfixture.Options{})
	view := f.View(t)
	t.Logf("after restart: phase=%s runs=%d", view.Phase, len(view.Runs))
	if len(view.Runs) != 1 {
		t.Fatalf("runs = %+v, want the one finished turn", view.Runs)
	}
	t.Logf("crashed turn status = %s, usage rows = %d", view.Runs[0].Status, len(view.Runs[0].Usage))
	spend, err := f.DB.ExecutionSpend(context.Background(), view.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Runs[0].Usage) == 0 || spend.TurnsWithoutUsage != 0 {
		t.Errorf("turn %s lost its usage for good: usage rows=%d, spend=%+v",
			view.Runs[0].Status, len(view.Runs[0].Usage), spend)
	}

	// Budget consequence (R-18): with a HARD budget far above the turn's cost,
	// a retry must be able to run.
	f.SetBudget(t, 1_000_000, models.BudgetEnforcementHard)
	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "after\n"}, knownUsage()))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, execfixture.Passed(""), nil))
	f.Start(t)
	after := f.WaitIdle(t)
	if after.Phase != models.ExecutionPhaseInReview {
		t.Errorf("retry under a HARD budget of 10,000 dollars ended in %s (cause %q, error %q), want %s",
			after.Phase, after.Metadata.Cause, after.Metadata.Error, models.ExecutionPhaseInReview)
	}
}
