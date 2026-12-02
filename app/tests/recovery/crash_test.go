package recovery_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
	"github.com/anvh2/agentic-engineering/app/internal/service/issues"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

const crashEnv = "AE_TEST_CRASH_SEED"

type crashPoint struct {
	Token   string `json:"token"`
	Workdir string `json:"workdir"`
	Session string `json:"session"`
}

// crashOptions disables the heartbeat, so recovered activity can only come from
// the persisted event journal.
var crashOptions = execfixture.Options{Heartbeat: time.Hour}

// TestCrashHelper is not a test. It is the application instance that
// TestAbruptTerminationRecovery kills in the middle of a turn.
func TestCrashHelper(t *testing.T) {
	path := os.Getenv(crashEnv)
	if path == "" {
		return
	}
	var seed execfixture.Seed
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &seed); err != nil {
		t.Fatal(err)
	}
	f := execfixture.Open(t, seed, crashOptions)
	started := make(chan agent.TurnSpec, 1)
	response := f.Hang(map[string]string{"0/hello.txt": "partial\n"}, started)
	response.Events = agentmock.CommandEvents(agent.Claude, 1, "go test ./...", true)
	f.AssigneeAdapter().Queue(response)
	f.Start(t)
	spec := <-started

	deadline := time.Now().Add(20 * time.Second)
	for {
		records, err := f.DB.LoadExecutions(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		events, err := f.DB.RecentExecutionEvents(context.Background(), records[0].UID, 100)
		if err != nil {
			t.Fatal(err)
		}
		if len(events) >= 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("events were not persisted")
		}
		time.Sleep(20 * time.Millisecond)
	}
	point, err := json.Marshal(crashPoint{Token: spec.Token, Workdir: spec.Workdir, Session: spec.NewSessionID})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".tmp", point, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".tmp", path+".ready"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Minute) // Killed by the parent long before this returns.
}

func TestAbruptTerminationRecovery(t *testing.T) {
	seed := execfixture.Create(t, t.TempDir(), crashOptions)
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
	var output strings.Builder
	helper := exec.Command(binary, "-test.run=^TestCrashHelper$", "-test.v")
	helper.Env = append(os.Environ(), crashEnv+"="+path)
	helper.Stdout, helper.Stderr = &output, &output
	if err := helper.Start(); err != nil {
		t.Fatal(err)
	}
	killed := false
	defer func() {
		if !killed {
			_ = helper.Process.Kill()
			_ = helper.Wait()
		}
	}()
	var point crashPoint
	deadline := time.Now().Add(60 * time.Second)
	for {
		ready, err := os.ReadFile(path + ".ready")
		if err == nil {
			if err := json.Unmarshal(ready, &point); err != nil {
				t.Fatal(err)
			}
			break
		}
		if !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		if time.Now().After(deadline) {
			_ = helper.Process.Kill()
			_ = helper.Wait()
			killed = true
			t.Fatalf("helper never reached the crash point:\n%s", output.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err := helper.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = helper.Wait() // The kill is the expected failure.
	killed = true

	f := execfixture.Open(t, seed, crashOptions)
	view := f.View(t)
	if view.Phase != issues.PhaseInterrupted || view.Active || view.Attempt != 1 || view.ApprovedReview != "" {
		t.Fatalf("recovered state: %s active=%t attempt=%d", view.Phase, view.Active, view.Attempt)
	}
	if len(view.Runs) != 1 || view.Runs[0].State != "INTERRUPTED" {
		t.Fatalf("recovered runs: %+v", view.Runs)
	}
	replayed := slices.ContainsFunc(view.Commands, func(c issues.Command) bool { return c.Command == "go test ./..." && c.Succeeded })
	noted := slices.ContainsFunc(view.Activity, func(a issues.Activity) bool { return strings.Contains(a.Text, "Recovered interrupted execution") })
	if !replayed || !noted {
		t.Fatalf("history not replayed (command=%t note=%t): %+v", replayed, noted, view.Activity)
	}
	if _, err := f.Core.Authenticate(context.Background(), point.Token); err == nil {
		t.Fatal("the dead turn's credential must be revoked")
	}
	if content, err := os.ReadFile(filepath.Join(point.Workdir, "hello.txt")); err != nil || string(content) != "partial\n" {
		t.Fatalf("partial work lost: %q %v", content, err)
	}
	if len(f.AssigneeAdapter().Specs()) != 0 {
		t.Fatal("recovery must not start a native turn")
	}

	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "after\n"}))
	f.ReviewerAdapter().Queue(f.Review(core.VerdictApproved, execfixture.Passed(""), nil))
	f.Start(t)
	f.Wait(t, issues.PhaseInReview)
	retry := f.AssigneeAdapter().Specs()[0]
	if retry.Workdir != point.Workdir || retry.NativeSessionID != point.Session {
		t.Fatalf("retry did not resume: workdir=%s session=%q want %q", retry.Workdir, retry.NativeSessionID, point.Session)
	}
}
