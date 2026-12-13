//go:build stress

package stress_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
	"github.com/google/uuid"
)

const criteria = "Both files are updated.\nThe test command passes."

var change = map[string]string{"0/hello.txt": "after\n", "1/lib.txt": "v2\n"}

func ptr[T any](v T) *T { return &v }

func usage(kind agent.Kind, input, output int64) agent.Usage {
	return agent.Usage{
		Provider:          kind,
		Model:             "mock-model",
		UncachedInput:     ptr(input),
		CacheRead:         ptr(int64(0)),
		CacheWrite:        ptr(int64(0)),
		Output:            ptr(output),
		CostUSDEstimate:   ptr(0.001),
		SessionCumulative: true,
	}
}

func verification() string { return execfixture.Passed("", "go test ./...") }

func options(i int) execfixture.Options {
	assignee, reviewer := models.HarnessClaude, models.HarnessCodex
	if i%2 == 1 {
		assignee, reviewer = reviewer, assignee
	}
	return execfixture.Options{Description: criteria, AssigneeHarness: assignee, ReviewerHarness: reviewer}
}

func implement(f *execfixture.Fixture) agentmock.Response {
	return f.Implement(change, usage(execfixture.KindOf(f.Harnesses.AssigneeHarness), 100, 10))
}

func revise(f *execfixture.Fixture, round int) agentmock.Response {
	files := map[string]string{"0/hello.txt": fmt.Sprintf("after round %d\n", round), "1/lib.txt": fmt.Sprintf("v%d\n", round+1)}
	return f.Implement(files, usage(execfixture.KindOf(f.Harnesses.AssigneeHarness), 100, 10))
}

func review(f *execfixture.Fixture, verdict models.ReviewVerdict) agentmock.Response {
	kind := execfixture.KindOf(f.Harnesses.ReviewerHarness)
	return f.Review(verdict, verification(), agentmock.CommandEvents(kind, 1, "go test ./...", true), usage(kind, 60, 5))
}

func toReview(t *testing.T, f *execfixture.Fixture) executionapi.Execution {
	t.Helper()
	f.AssigneeAdapter().Queue(implement(f))
	f.ReviewerAdapter().Queue(review(f, models.ReviewVerdictApproved))
	f.Start(t)
	return f.Wait(t, models.ExecutionPhaseInReview)
}

type totals struct {
	Group      string  `json:"group"`
	Iterations int     `json:"iterations"`
	Issues     int     `json:"issues"`
	Executions int     `json:"executions"`
	Attempts   int     `json:"attempts"`
	Turns      int     `json:"turns"`
	UsageRows  int     `json:"usage_rows"`
	Reviews    int     `json:"reviews"`
	Seconds    float64 `json:"seconds"`
	GoBefore   int     `json:"goroutines_before"`
	GoAfter    int     `json:"goroutines_after"`
	FDBefore   int     `json:"fds_before"`
	FDAfter    int     `json:"fds_after"`
	Children   int     `json:"child_processes_after"`
}

func (g *totals) add(t *testing.T, f *execfixture.Fixture) {
	t.Helper()
	db := f.SQL(t)
	count := func(query string) int {
		var n int
		if err := db.QueryRow(query).Scan(&n); err != nil {
			t.Fatalf("count %q: %v", query, err)
		}
		return n
	}
	g.Issues += count(`SELECT COUNT(*) FROM issues`)
	g.Executions += count(`SELECT COUNT(*) FROM executions`)
	g.Attempts += count(`SELECT COUNT(*) FROM execution_attempts`)
	g.Turns += count(`SELECT COUNT(*) FROM execution_turns`)
	g.UsageRows += count(`SELECT COUNT(*) FROM usage`)
	g.Reviews += count(`SELECT COUNT(*) FROM messages WHERE type = 'REVIEW'`)
}

func descriptors() int {
	open := 0
	for fd := range 4096 {
		if _, _, errno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_GETFD, 0); errno == 0 {
			open++
		}
	}
	return open
}

func children() int {
	out, err := exec.Command("pgrep", "-P", strconv.Itoa(os.Getpid())).Output()
	if err != nil {
		return 0
	}
	return len(strings.Fields(string(out)))
}

func settle(limit int) int {
	deadline := time.Now().Add(15 * time.Second)
	for {
		runtime.GC()
		n := runtime.NumGoroutine()
		if n <= limit || time.Now().After(deadline) {
			return n
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func group(t *testing.T, name string, iterations int, run func(t *testing.T, i int, g *totals)) {
	g := &totals{Group: name, Iterations: iterations}
	g.GoBefore, g.FDBefore = settle(0), descriptors()
	started := time.Now()
	for i := range iterations {
		t.Run(fmt.Sprintf("%03d", i), func(t *testing.T) { run(t, i, g) })
	}
	g.Seconds = time.Since(started).Seconds()
	g.GoAfter, g.FDAfter, g.Children = settle(g.GoBefore+8), descriptors(), children()
	t.Logf("%s", mustJSON(g))
	if path := os.Getenv("AE_STRESS_REPORT"); path != "" {
		file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		fmt.Fprintln(file, mustJSON(g))
	}
	if g.GoAfter > g.GoBefore+8 {
		buffer := make([]byte, 1<<20)
		t.Errorf("goroutines grew from %d to %d across %d iterations:\n%s", g.GoBefore, g.GoAfter, iterations, buffer[:runtime.Stack(buffer, true)])
	}
	if g.FDBefore >= 0 && g.FDAfter > g.FDBefore+16 {
		t.Errorf("file descriptors grew from %d to %d", g.FDBefore, g.FDAfter)
	}
	if g.Children != 0 {
		t.Errorf("%d child processes outlived the group", g.Children)
	}
}

func mustJSON(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return err.Error()
	}
	return string(raw)
}

func finish(t *testing.T, f *execfixture.Fixture, g *totals) {
	t.Helper()
	f.Close(t)
	f.CheckInvariants(t)
	g.add(t, f)
}

func TestCoreLifecycleScenarios(t *testing.T) {
	group(t, "core-lifecycle", 100, func(t *testing.T, i int, g *totals) {
		f := execfixture.New(t, options(i))
		ctx := context.Background()
		switch i % 8 {
		case 0:
			view := toReview(t, f)
			if len(view.Runs) != 2 {
				t.Fatalf("runs = %d, want 2", len(view.Runs))
			}
			if _, err := f.Service.Accept(ctx, f.IssueID, "ok"); err != nil {
				t.Fatalf("accept: %v", err)
			}
			if done := f.ViewIssue(t, f.IssueID); done.Phase != models.ExecutionPhaseAccepted {
				t.Fatalf("phase after accept = %s", done.Phase)
			}
			assertAccounting(t, f, 160, 15)
		case 1, 2:
			rounds := i%8 + 1
			for round := range rounds - 1 {
				f.AssigneeAdapter().Queue(revise(f, round))
				f.ReviewerAdapter().Queue(review(f, models.ReviewVerdictChangesRequested))
			}
			f.AssigneeAdapter().Queue(revise(f, rounds))
			f.ReviewerAdapter().Queue(review(f, models.ReviewVerdictApproved))
			f.Start(t)
			view := f.Wait(t, models.ExecutionPhaseInReview)
			if want := 2 * rounds; len(view.Runs) != want {
				t.Fatalf("runs = %d, want %d (review rounds %d)", len(view.Runs), want, rounds)
			}
			if got := len(f.Reviews(t, f.IssueID)); got != rounds {
				t.Fatalf("reviews = %d, want %d", got, rounds)
			}
		case 3:
			started := make(chan agent.TurnSpec, 1)
			f.AssigneeAdapter().Queue(f.Hang(map[string]string{"0/hello.txt": "partial\n"}, started))
			f.Start(t)
			<-started
			if _, err := f.Service.Stop(ctx, f.IssueID); err != nil {
				t.Fatalf("stop: %v", err)
			}
			f.Wait(t, models.ExecutionPhaseStopped)
			if view := toReview(t, f); view.Attempt != 2 {
				t.Fatalf("attempt = %d, want 2", view.Attempt)
			}
		case 4:
			f.AssigneeAdapter().QueueNativeError("provider unavailable")
			f.Start(t)
			f.Wait(t, models.ExecutionPhaseFailed)
			if view := toReview(t, f); view.Attempt != 2 {
				t.Fatalf("attempt = %d, want 2", view.Attempt)
			}
		case 5:
			f.AssigneeAdapter().Queue(implement(f))
			f.ReviewerAdapter().Queue(review(f, models.ReviewVerdictApproved))
			key := uuid.NewString()
			first, err := f.Service.Start(ctx, executionapi.StartRequest{IssueID: f.IssueID, Key: key})
			if err != nil {
				t.Fatal(err)
			}
			again, err := f.Service.Start(ctx, executionapi.StartRequest{IssueID: f.IssueID, Key: key})
			if err != nil {
				t.Fatalf("replay of the same key: %v", err)
			}
			if first.ID != again.ID {
				t.Fatalf("replay answered execution %d, the first start created %d", again.ID, first.ID)
			}
			view := f.Wait(t, models.ExecutionPhaseInReview)
			if view.Attempt != 1 || len(f.AssigneeAdapter().Specs()) != 1 {
				t.Fatalf("a replayed start ran twice: attempt=%d turns=%d", view.Attempt, len(f.AssigneeAdapter().Specs()))
			}
		case 6:
			for range 3 {
				f.AssigneeAdapter().QueueNativeError("provider unavailable")
				f.Start(t)
				f.Wait(t, models.ExecutionPhaseFailed)
			}
			first := f.View(t)
			if _, err := f.Service.Start(ctx, executionapi.StartRequest{IssueID: f.IssueID}); !errors.Is(err, erp.IssueAttemptsExhausted) {
				t.Fatalf("fourth plain start: %v", err)
			}
			f.AssigneeAdapter().Queue(implement(f))
			f.ReviewerAdapter().Queue(review(f, models.ReviewVerdictApproved))
			f.StartIssue(t, f.IssueID, true)
			second := f.Wait(t, models.ExecutionPhaseInReview)
			if second.ID == first.ID {
				t.Fatal("a fresh start must create a new execution")
			}
			if old := f.Lifecycle(t, first.ID); old.Phase != models.ExecutionPhaseCancelled {
				t.Fatalf("the previous execution is %s, want CANCELLED", old.Phase)
			}
			if second.Attempt <= first.Attempt {
				t.Fatalf("attempt numbers must continue: %d then %d", first.Attempt, second.Attempt)
			}
		case 7:
			toReview(t, f)
			key := uuid.NewString()
			one, err := f.Service.Comment(ctx, f.IssueID, key, "a plain note for the record")
			if err != nil {
				t.Fatal(err)
			}
			two, err := f.Service.Comment(ctx, f.IssueID, key, "a plain note for the record")
			if err != nil {
				t.Fatalf("replayed comment: %v", err)
			}
			if one.Disposition != two.Disposition {
				t.Fatalf("a replayed comment reported %q after %q", two.Disposition, one.Disposition)
			}
			var n int
			if err := f.SQL(t).QueryRow(`SELECT COUNT(*) FROM issue_comments WHERE key = ?`, key).Scan(&n); err != nil || n != 1 {
				t.Fatalf("stored comments for the key = %d (%v)", n, err)
			}
		}
		finish(t, f, g)
	})
}

func assertAccounting(t *testing.T, f *execfixture.Fixture, input, output int64) {
	t.Helper()
	var rows, in, out int64
	if err := f.SQL(t).QueryRow(`SELECT COUNT(*), COALESCE(SUM(uncached_input), 0), COALESCE(SUM(output), 0) FROM usage`).Scan(&rows, &in, &out); err != nil {
		t.Fatal(err)
	}
	if rows != 2 || in != input || out != output {
		t.Fatalf("usage rows=%d input=%d output=%d, want 2/%d/%d", rows, in, out, input, output)
	}
}

func TestFailureAndRecoveryScenarios(t *testing.T) {
	group(t, "failure-recovery", 100, func(t *testing.T, i int, g *totals) {
		opts := options(i)
		if i%11 == 8 {
			opts.AssigneeHarness, opts.ReviewerHarness = models.HarnessClaude, models.HarnessClaude
		}
		f := execfixture.New(t, opts)
		ctx := context.Background()
		switch i % 11 {
		case 0:
			f.AssigneeAdapter().QueueError(errors.New("spawn: executable not found"))
			f.Start(t)
			first := f.Wait(t, models.ExecutionPhaseFailed)
			if first.Metadata.Error == "" {
				t.Fatal("a failed execution must say why")
			}
			f.AssigneeAdapter().QueueNativeError("a second, different failure")
			f.Start(t)
			if second := f.Wait(t, models.ExecutionPhaseFailed); second.Attempt != 2 {
				t.Fatalf("attempt = %d", second.Attempt)
			}
			toReview(t, f)
		case 1:
			f.AssigneeAdapter().QueueNativeError("rate limit exceeded")
			f.Start(t)
			f.Wait(t, models.ExecutionPhaseFailed)
			toReview(t, f)
		case 2:
			f.AssigneeAdapter().QueueInterrupted()
			f.Start(t)
			if view := f.WaitIdle(t); view.Phase == models.ExecutionPhaseInReview || view.Phase == models.ExecutionPhaseAccepted {
				t.Fatalf("an interrupted developer turn reached %s", view.Phase)
			}
			toReview(t, f)
		case 3:
			f.AssigneeAdapter().QueueToolFailures("mock-session", 3)
			f.Start(t)
			f.Wait(t, models.ExecutionPhaseFailed)
			toReview(t, f)
		case 4:
			f.AssigneeAdapter().Queue(implement(f))
			f.ReviewerAdapter().QueueError(errors.New("review process exited with status 1"))
			f.Start(t)
			f.Wait(t, models.ExecutionPhaseFailed)
			f.ReviewerAdapter().Queue(review(f, models.ReviewVerdictApproved))
			f.Start(t)
			f.Wait(t, models.ExecutionPhaseInReview)
			if calls := len(f.AssigneeAdapter().Specs()); calls > 1 {
				t.Logf("OBSERVATION: the developer ran %d times to recover a reviewer failure", calls)
			}
		case 5:
			f.AssigneeAdapter().Queue(implement(f))
			f.ReviewerAdapter().Queue(f.Idle())
			f.Start(t)
			view := f.WaitIdle(t)
			if view.Phase == models.ExecutionPhaseInReview && len(f.Reviews(t, f.IssueID)) == 0 {
				t.Fatal("an execution reached review without any verdict from the reviewer")
			}
		case 6:
			started := make(chan agent.TurnSpec, 1)
			f.AssigneeAdapter().Queue(f.Hang(map[string]string{"0/hello.txt": "partial\n"}, started))
			f.Start(t)
			<-started
			f.Restart(t)
			after := f.ViewIssue(t, f.IssueID)
			if after.Phase != models.ExecutionPhaseStopped || after.Active || after.Metadata.Cause != models.ExecutionCauseShutdown {
				t.Fatalf("after a restart the execution is %s active=%v cause=%q, want STOPPED by the shutdown", after.Phase, after.Active, after.Metadata.Cause)
			}
			if len(after.Runs) != 1 || after.Runs[0].Status != models.TurnStatusInterrupted {
				t.Fatalf("the running turn must be recorded as interrupted: %+v", after.Runs)
			}
			if view := toReview(t, f); view.Attempt != 2 {
				t.Fatalf("attempt after recovery = %d", view.Attempt)
			}
		case 7:
			f.AssigneeAdapter().Queue(implement(f))
			f.ReviewerAdapter().Queue(review(f, models.ReviewVerdictApproved))
			f.Start(t)
			_, _ = f.Service.Stop(ctx, f.IssueID)
			_, _ = f.Service.Stop(ctx, f.IssueID)
			switch view := f.WaitIdle(t); view.Phase {
			case models.ExecutionPhaseStopped, models.ExecutionPhaseFailed, models.ExecutionPhaseInterrupted:
				f.AssigneeAdapter().Queue(implement(f))
				f.ReviewerAdapter().Queue(review(f, models.ReviewVerdictApproved))
				f.Start(t)
				f.Wait(t, models.ExecutionPhaseInReview)
			}
		case 8:
			f.SetBudget(t, 4, models.BudgetEnforcementHard)
			costly := usage(execfixture.KindOf(f.Harnesses.AssigneeHarness), 100, 10)
			costly.CostUSDEstimate = ptr(0.05)
			f.AssigneeAdapter().Queue(f.Implement(change, costly))
			f.Start(t)
			failed := f.Wait(t, models.ExecutionPhaseFailed)
			if failed.Metadata.Cause != models.ExecutionCauseBudget {
				t.Fatalf("cause = %q, want the budget", failed.Metadata.Cause)
			}
			f.SetBudget(t, 100000, models.BudgetEnforcementHard)
			f.ReviewerAdapter().Queue(review(f, models.ReviewVerdictApproved))
			f.AssigneeAdapter().Queue(implement(f))
			f.Start(t)
			f.Wait(t, models.ExecutionPhaseInReview)
		case 9:
			kind := execfixture.KindOf(f.Harnesses.AssigneeHarness)
			response := implement(f)
			response.Observe = func(_ context.Context, spec agent.TurnSpec) ([]agent.Event, error) {
				session := agentmock.SessionEvent(agentmock.SessionID(kind, spec))
				return []agent.Event{session, session, agentmock.CommandEvents(kind, 9, "go vet ./...", true)[0], session}, nil
			}
			f.AssigneeAdapter().Queue(response)
			f.ReviewerAdapter().Queue(review(f, models.ReviewVerdictApproved))
			f.Start(t)
			if view := f.WaitIdle(t); view.Phase != models.ExecutionPhaseInReview {
				var detail string
				_ = f.SQL(t).QueryRow(`SELECT json_extract(metadata, '$.native_error') FROM execution_turns ORDER BY id LIMIT 1`).Scan(&detail)
				t.Fatalf("duplicate or reordered events broke the turn: phase=%s error=%q native_error=%q", view.Phase, view.Metadata.Error, detail)
			}
		case 10:
			f.AssigneeAdapter().Queue(agentmock.Response{})
			f.Start(t)
			f.WaitIdle(t)
		}
		finish(t, f, g)
	})
}

func TestConcurrentRandomizedScenarios(t *testing.T) {
	base := uint64(1)
	if value := os.Getenv("AE_STRESS_SEED"); value != "" {
		parsed, err := strconv.ParseUint(value, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		base = parsed
	}
	group(t, "concurrent-randomized", 30, func(t *testing.T, i int, g *totals) {
		seed := base + uint64(i)
		t.Logf("seed=%d (AE_STRESS_SEED=%d reproduces iteration %d)", seed, base, i)
		rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
		f := execfixture.New(t, options(i))
		issues := []int64{f.IssueID}
		markers := map[int64]string{f.IssueID: "Update greeting"}
		for n := range 3 {
			key := fmt.Sprintf("S%dI%d", i, n)
			extra := f.AddProject(t, key, nil, map[string]string{"hello.txt": "x\n"})
			issues = append(issues, extra.IssueID)
			markers[extra.IssueID] = "Work in " + key
		}
		for range 10 {
			f.AssigneeAdapter().Queue(randomDeveloper(f, rng))
			f.ReviewerAdapter().Queue(randomReviewer(f, rng))
		}
		var wait sync.WaitGroup
		for _, issueID := range issues {
			driver := rand.New(rand.NewPCG(rng.Uint64(), uint64(issueID)))
			wait.Add(1)
			go func() {
				defer wait.Done()
				drive(t, f, issueID, driver)
			}()
		}
		wait.Wait()
		for _, issueID := range issues {
			f.WaitIssueIdle(t, issueID)
		}
		for range 4 * len(issues) {
			f.AssigneeAdapter().Queue(implement(f))
			f.ReviewerAdapter().Queue(review(f, models.ReviewVerdictApproved))
		}
		for _, issueID := range issues {
			recoverIssue(t, f, issueID)
		}
		assertIsolation(t, f, markers)
		finish(t, f, g)
	})
}

func randomDeveloper(f *execfixture.Fixture, rng *rand.Rand) agentmock.Response {
	switch rng.IntN(6) {
	case 0:
		return agentmock.Response{Err: errors.New("spawn failed")}
	case 1:
		return agentmock.Response{Result: agent.TurnResult{NativeError: "provider unavailable", NativeSessionID: "mock-session"}}
	case 2:
		return agentmock.Response{Result: agent.TurnResult{Interrupted: true}}
	case 3:
		delay := time.Duration(rng.IntN(60)) * time.Millisecond
		response := implement(f)
		work := response.Do
		response.Do = func(ctx context.Context, spec agent.TurnSpec) error {
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(delay):
			}
			return work(ctx, spec)
		}
		return response
	default:
		return implement(f)
	}
}

func randomReviewer(f *execfixture.Fixture, rng *rand.Rand) agentmock.Response {
	switch rng.IntN(5) {
	case 0:
		return agentmock.Response{Err: errors.New("review process crashed")}
	case 1:
		return review(f, models.ReviewVerdictChangesRequested)
	default:
		return review(f, models.ReviewVerdictApproved)
	}
}

func drive(t *testing.T, f *execfixture.Fixture, issueID int64, rng *rand.Rand) {
	ctx := context.Background()
	for range 2 + rng.IntN(4) {
		time.Sleep(time.Duration(rng.IntN(25)) * time.Millisecond)
		switch rng.IntN(6) {
		case 0, 1:
			_, err := f.Service.Start(ctx, executionapi.StartRequest{IssueID: issueID})
			note(t, "start", err)
		case 2:
			var racing sync.WaitGroup
			for range 3 {
				racing.Add(1)
				go func() {
					defer racing.Done()
					_, err := f.Service.Start(ctx, executionapi.StartRequest{IssueID: issueID})
					note(t, "duplicate start", err)
				}()
			}
			racing.Wait()
		case 3:
			_, err := f.Service.Stop(ctx, issueID)
			note(t, "stop", err)
		case 4:
			_, err := f.Service.Comment(ctx, issueID, uuid.NewString(), "a plain note")
			note(t, "comment", err)
		case 5:
			_, err := f.Service.Start(ctx, executionapi.StartRequest{IssueID: issueID, Fresh: rng.IntN(2) == 0})
			note(t, "start fresh", err)
		}
	}
}

func note(t *testing.T, step string, err error) {
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "panic") {
		t.Errorf("%s: %v", step, err)
	}
}

func recoverIssue(t *testing.T, f *execfixture.Fixture, issueID int64) {
	t.Helper()
	ctx := context.Background()
	for range 6 {
		view := f.WaitIssueIdle(t, issueID)
		switch view.Phase {
		case models.ExecutionPhaseInReview:
			if _, err := f.Service.Accept(ctx, issueID, "ok"); err != nil {
				t.Fatalf("issue %d: accept: %v", issueID, err)
			}
			return
		case models.ExecutionPhaseAccepted, models.ExecutionPhaseCancelled:
			return
		default:
			_, err := f.Service.Start(ctx, executionapi.StartRequest{IssueID: issueID})
			if err != nil {
				_, err = f.Service.Start(ctx, executionapi.StartRequest{IssueID: issueID, Fresh: true})
			}
			if err != nil {
				t.Fatalf("issue %d: cannot recover from %s: %v", issueID, view.Phase, err)
			}
		}
	}
	if view := f.WaitIssueIdle(t, issueID); view.Phase != models.ExecutionPhaseAccepted && view.Phase != models.ExecutionPhaseInReview {
		t.Errorf("issue %d never settled: %s (%q)", issueID, view.Phase, view.Metadata.Error)
	}
}

func assertIsolation(t *testing.T, f *execfixture.Fixture, markers map[int64]string) {
	t.Helper()
	for issueID := range markers {
		for _, content := range f.Contents(t, issueID) {
			for other, marker := range markers {
				if other != issueID && strings.Contains(content, marker) {
					t.Errorf("issue %d conversation mentions issue %d (%q): %.120s", issueID, other, marker, content)
				}
			}
		}
	}
	rows, err := f.SQL(t).Query(`SELECT e.issue_id, p.workdir FROM executions e JOIN execution_participants p ON p.execution_id = e.id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var issueID int64
		var workdir string
		if err := rows.Scan(&issueID, &workdir); err != nil {
			t.Fatal(err)
		}
		for other, marker := range markers {
			if other == issueID || !strings.HasPrefix(marker, "Work in ") {
				continue
			}
			if strings.Contains(workdir, strings.TrimPrefix(marker, "Work in ")) {
				t.Errorf("issue %d runs in a workspace of issue %d: %s", issueID, other, workdir)
			}
		}
	}
}
