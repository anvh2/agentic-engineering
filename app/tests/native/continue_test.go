//go:build nativeacceptance

package native_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

// TestStopContinue stops a real execution while the developer is writing
// code and continues it (ADR-019): the new execution keeps the worktree, the
// stopped attempt is not counted against the retry limit and the developer
// resumes its native session. It is opt-in like TestTask (AE_QA_LIVE=1 and
// the same lab variables); AE_QA_TASK picks the lab task, T4 by default.
func TestStopContinue(t *testing.T) {
	p := environment(t)
	name := os.Getenv("AE_QA_TASK")
	if name == "" {
		name = "T4"
	}
	i := slices.IndexFunc(tasks, func(s task) bool { return s.Name == name })
	if i < 0 {
		t.Fatalf("unknown lab task %s", name)
	}
	spec := tasks[i]
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Minute)
	defer cancel()
	issueID := issueOf(t, p, spec.Name)
	base, _ := run(p.lab, "git", "rev-parse", "HEAD")
	handle := open(t, ctx, p)
	defer func() { handle.stop() }()

	poll := func(done func(executionapi.Execution) bool) executionapi.Execution {
		t.Helper()
		for {
			view, err := handle.service.Get(ctx, issueID)
			if err != nil {
				t.Fatalf("get: %v", err)
			}
			if done(view) {
				return view
			}
			select {
			case <-ctx.Done():
				t.Fatalf("%s did not reach the expected state: %v (phase %s)", spec.Name, ctx.Err(), view.Phase)
			case <-time.After(2 * time.Second):
			}
		}
	}
	// The developer has written code once a Go file other than doc.go in the
	// task's package declares a function.
	writing := func(view executionapi.Execution) bool {
		if len(view.Repositories) == 0 || view.Repositories[0].AssigneeDir == "" {
			return false
		}
		files, _ := filepath.Glob(filepath.Join(view.Repositories[0].AssigneeDir, spec.Package, "*.go"))
		for _, file := range files {
			if filepath.Base(file) == "doc.go" {
				continue
			}
			if source, err := os.ReadFile(file); err == nil && strings.Contains(string(source), "\nfunc ") {
				return true
			}
		}
		return false
	}

	if _, err := handle.service.Start(ctx, executionapi.StartRequest{IssueID: issueID}); err != nil {
		t.Fatalf("start: %v", err)
	}
	before := poll(func(v executionapi.Execution) bool { return !v.Active || writing(v) })
	if !before.Active {
		t.Fatalf("%s settled in %s before the developer could be stopped", spec.Name, before.Phase)
	}
	if _, err := handle.service.Stop(ctx, issueID); err != nil {
		t.Fatalf("stop: %v", err)
	}
	stopped := poll(func(v executionapi.Execution) bool { return !v.Active })
	if _, err := handle.service.Start(ctx, executionapi.StartRequest{IssueID: issueID, Continue: true}); err != nil {
		t.Fatalf("continue: %v", err)
	}
	final := poll(func(v executionapi.Execution) bool { return !v.Active })
	handle.stop()
	handle = runtimeHandle{stop: func() {}}

	sessions := func(view executionapi.Execution) []string {
		var ids []string
		for _, turn := range view.Runs {
			if turn.Participant.Duty == models.DutyAssignee && turn.NativeSessionID != "" && !slices.Contains(ids, turn.NativeSessionID) {
				ids = append(ids, turn.NativeSessionID)
			}
		}
		return ids
	}
	dir := func(view executionapi.Execution) string {
		if len(view.Repositories) == 0 {
			return ""
		}
		return view.Repositories[0].AssigneeDir
	}
	state := func(view executionapi.Execution) map[string]any {
		return map[string]any{
			"execution": view.ID, "phase": view.Phase, "attempt": view.Attempt, "attempts_left": view.AttemptsLeft,
			"cause": view.Metadata.Cause, "uncounted": view.Metadata.UncountedAttemptNumbers,
			"continued_from": view.Metadata.ContinuedFrom, "worktree": dir(view), "developer_sessions": sessions(view), "turns": len(view.Runs),
		}
	}
	evidence := map[string]any{
		"task": spec.Name, "scenario": "stop while writing, then continue",
		"before_stop": state(before), "stopped": state(stopped), "final": state(final),
		"runs": final.Runs, "metrics": final.Metrics,
	}
	if worktree := dir(final); worktree != "" {
		evidence["independent"] = verify(t, p, spec, worktree)
	}
	canonical, _ := run(p.lab, "git", "status", "--porcelain")
	head, _ := run(p.lab, "git", "rev-parse", "HEAD")
	evidence["canonical_clean"] = canonical == "" && head == base
	evidence["conversation"] = conversation(p, issueID)
	raw, _ := json.MarshalIndent(evidence, "", "  ")
	if err := os.WriteFile(filepath.Join(p.evidence, spec.Name+"-continue-"+time.Now().Format("150405")+".json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}

	if stopped.Phase != models.ExecutionPhaseStopped {
		t.Errorf("the stop ended in %s, want STOPPED", stopped.Phase)
	}
	if final.Phase != models.ExecutionPhaseInReview {
		t.Errorf("the continued execution ended in %s: %s", final.Phase, final.Metadata.Error)
	}
	if dir(final) == "" || dir(final) != dir(stopped) {
		t.Errorf("Continue did not keep the worktree: %q, then %q", dir(stopped), dir(final))
	}
	if final.Metadata.ContinuedFrom != stopped.ID {
		t.Errorf("the new execution does not record what it continues: %d, want %d", final.Metadata.ContinuedFrom, stopped.ID)
	}
	// The stopped attempt is not counted; the continued one is. So exactly
	// one attempt counts both before the stop and after the continue.
	if !slices.Contains(final.Metadata.UncountedAttemptNumbers, stopped.Attempt) {
		t.Errorf("the stopped attempt %d is counted: uncounted %v", stopped.Attempt, final.Metadata.UncountedAttemptNumbers)
	}
	if final.AttemptsLeft != before.AttemptsLeft {
		t.Errorf("attempts left: %d while the first attempt ran, %d after the continue", before.AttemptsLeft, final.AttemptsLeft)
	}
	if canonical != "" || head != base {
		t.Errorf("the canonical repository changed: head=%s status=%q", head, canonical)
	}
}
