package execution_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

const (
	limitError    = "Claude turn failed: 5-hour limit reached ∙ resets 11pm"
	overloadError = `Claude turn failed: API Error: 529 {"type":"error","error":{"type":"overloaded_error"}}`
)

// partialTurn writes files and then ends with a native error, the way a turn
// that the provider cuts off leaves its worktree.
func partialTurn(files map[string]string, nativeError string) agentmock.Response {
	return agentmock.Response{
		Result: agent.TurnResult{NativeError: nativeError, ExitCode: 1},
		Do:     func(_ context.Context, spec agent.TurnSpec) error { return execfixture.WriteFiles(spec, files) },
	}
}

func TestInterruptionsDoNotUseUpAttempts(t *testing.T) {
	stop := func(t *testing.T, f *execfixture.Fixture) executionapi.Execution {
		t.Helper()
		started := make(chan agent.TurnSpec, 1)
		f.AssigneeAdapter().Queue(f.Hang(map[string]string{"0/hello.txt": "partial\n"}, started))
		f.Start(t)
		<-started
		if _, err := f.Service.Stop(context.Background(), f.IssueID); err != nil {
			t.Fatal(err)
		}
		return f.Wait(t, models.ExecutionPhaseStopped)
	}
	fail := func(nativeError string) func(*testing.T, *execfixture.Fixture) executionapi.Execution {
		return func(t *testing.T, f *execfixture.Fixture) executionapi.Execution {
			t.Helper()
			f.AssigneeAdapter().Queue(partialTurn(map[string]string{"0/hello.txt": "partial\n"}, nativeError))
			f.Start(t)
			return f.Wait(t, models.ExecutionPhaseFailed)
		}
	}
	cases := []struct {
		name      string
		interrupt func(*testing.T, *execfixture.Fixture) executionapi.Execution
		cause     models.ExecutionCause
		message   string
	}{
		{name: "provider limit", interrupt: fail(limitError), cause: models.ExecutionCauseProviderLimit, message: erp.IssueProviderLimited.Error()},
		{name: "provider outage", interrupt: fail(overloadError), cause: models.ExecutionCauseProviderError, message: erp.IssueProviderUnavailable.Error()},
		{name: "owner stop", interrupt: stop, cause: models.ExecutionCauseOwnerStop},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := execfixture.New(t, execfixture.Options{Description: testCriteria})
			for attempt := 1; attempt <= 4; attempt++ {
				view := tc.interrupt(t, f)
				if view.Metadata.Cause != tc.cause || view.Metadata.Error != tc.message {
					t.Fatalf("attempt %d: cause %q, error %q", attempt, view.Metadata.Cause, view.Metadata.Error)
				}
				if len(view.Metadata.UncountedAttemptNumbers) != attempt {
					t.Fatalf("attempt %d: uncounted %v", attempt, view.Metadata.UncountedAttemptNumbers)
				}
			}

			f.AssigneeAdapter().Queue(f.Implement(change))
			f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
			f.Start(t)
			view := f.Wait(t, models.ExecutionPhaseInReview)
			if view.Attempt != 5 || view.Metadata.Cause != "" {
				t.Fatalf("attempt %d, cause %q", view.Attempt, view.Metadata.Cause)
			}
			specs := f.AssigneeAdapter().Specs()
			for i, spec := range specs[1:] {
				if spec.Workdir != specs[0].Workdir || spec.SessionID != specs[0].SessionID || spec.NativeSessionID == "" {
					t.Fatalf("turn %d left the first worktree or session: %+v", i+2, spec)
				}
			}
		})
	}
}

func TestAgentFailuresStillExhaustTheAttemptsBesideInterruptions(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	for i, nativeError := range []string{limitError, "tool crashed", overloadError, "tool crashed", limitError, "tool crashed"} {
		f.AssigneeAdapter().Queue(partialTurn(map[string]string{"0/hello.txt": "partial\n"}, nativeError))
		f.Start(t)
		if view := f.Wait(t, models.ExecutionPhaseFailed); view.Attempt != i+1 {
			t.Fatalf("attempt = %d, want %d", view.Attempt, i+1)
		}
	}
	if _, err := f.Service.Start(context.Background(), executionapi.StartRequest{IssueID: f.IssueID}); !errors.Is(err, erp.IssueAttemptsExhausted) {
		t.Fatalf("after three agent failures: %v", err)
	}
}

func TestAnApplicationRestartDoesNotUseUpAnAttempt(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	for attempt := 1; attempt <= 4; attempt++ {
		started := make(chan agent.TurnSpec, 1)
		f.AssigneeAdapter().Queue(f.Hang(map[string]string{"0/hello.txt": "partial\n"}, started))
		f.Start(t)
		spec := <-started
		f.Restart(t)
		view := f.View(t)
		if view.Active || len(view.Metadata.UncountedAttemptNumbers) != attempt {
			t.Fatalf("attempt %d: phase %s, uncounted %v", attempt, view.Phase, view.Metadata.UncountedAttemptNumbers)
		}
		content, err := os.ReadFile(filepath.Join(spec.Workdir, "hello.txt"))
		if err != nil || string(content) != "partial\n" {
			t.Fatalf("partial work lost: %q %v", content, err)
		}
	}
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseInReview)
}

func TestAnInterruptedReviewLoopKeepsItsRounds(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "one\n"}))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, `[]`, nil))
	f.AssigneeAdapter().Queue(partialTurn(map[string]string{"0/hello.txt": "two\n"}, limitError))
	f.Start(t)
	if limited := f.Wait(t, models.ExecutionPhaseFailed); limited.Metadata.Cause != models.ExecutionCauseProviderLimit || limited.Metadata.ReviewRounds != 1 {
		t.Fatalf("cause %q, rounds %d", limited.Metadata.Cause, limited.Metadata.ReviewRounds)
	}
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	if view := f.Wait(t, models.ExecutionPhaseInReview); view.Metadata.ReviewRounds != 2 {
		t.Fatalf("rounds after the interruption = %d, want 2: one before it and one after", view.Metadata.ReviewRounds)
	}
}
