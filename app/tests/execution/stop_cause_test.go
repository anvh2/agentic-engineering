package execution_test

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

type failOnceStore struct {
	workflow.Store
	armed  *atomic.Bool
	failed *atomic.Int32
}

func (f failOnceStore) SaveExecution(ctx context.Context, execution models.Execution, attempt models.ExecutionAttempt) (models.Execution, models.ExecutionAttempt, error) {
	if f.armed.Load() && f.failed.CompareAndSwap(0, 1) {
		return execution, attempt, errors.New("injected save timeout in /private/var/secret-dir/app.db token=abc123")
	}
	return f.Store.SaveExecution(ctx, execution, attempt)
}

func summaryOf(t *testing.T, f *execfixture.Fixture, issueID int64) string {
	t.Helper()
	notes := f.Notes(t, issueID)
	for i := len(notes) - 1; i >= 0; i-- {
		if notes[i].Kind == "summary" {
			return notes[i].Text
		}
	}
	t.Fatalf("no execution summary recorded: %+v", notes)
	return ""
}

func TestAFailedCheckpointStaysTheCauseAndNeverBecomesADirectorStop(t *testing.T) {
	var armed atomic.Bool
	var failed atomic.Int32
	f := execfixture.New(t, execfixture.Options{
		Description: testCriteria,
		Records: func(next workflow.Store) workflow.Store {
			return failOnceStore{Store: next, armed: &armed, failed: &failed}
		},
	})
	started := make(chan agent.TurnSpec, 1)
	f.AssigneeAdapter().Queue(f.Implement(change, cumulativeUsage(execfixture.KindOf(f.Harnesses.AssigneeHarness), 100, 10, ptr(0.01))))
	release := make(chan struct{})
	review := f.Review(models.ReviewVerdictApproved, verification(), passingTests(execfixture.KindOf(f.Harnesses.ReviewerHarness)))
	submit := review.Do
	review.Do = func(ctx context.Context, spec agent.TurnSpec) error {
		started <- spec
		<-release
		return submit(ctx, spec)
	}
	f.ReviewerAdapter().Queue(review)
	f.Start(t)
	<-started
	armed.Store(true)
	close(release)
	view := f.Wait(t, models.ExecutionPhaseFailed)

	if failed.Load() != 1 {
		t.Fatalf("injected %d failures, want exactly one", failed.Load())
	}
	if view.Metadata.Cause != models.ExecutionCauseCheckpoint {
		t.Fatalf("cause = %q, want %q", view.Metadata.Cause, models.ExecutionCauseCheckpoint)
	}
	if view.Phase == models.ExecutionPhaseStopped || strings.Contains(strings.ToLower(view.Metadata.Detail), "director") {
		t.Fatalf("a save failure is not an owner stop: %s %q", view.Phase, view.Metadata.Detail)
	}
	if view.Metadata.Error != erp.IssueCheckpointFailed.Error() {
		t.Fatalf("error = %q", view.Metadata.Error)
	}
	for _, want := range []string{"could not save", "disk space", "retry"} {
		if !strings.Contains(view.Metadata.Error, want) {
			t.Fatalf("the reason does not say %q: %q", want, view.Metadata.Error)
		}
	}
	summary := summaryOf(t, f, view.IssueID)
	for _, text := range []string{view.Metadata.Error, view.Metadata.Detail, summary} {
		for _, forbidden := range []string{"/private/var", "secret-dir", "app.db", "abc123", "token=", "injected"} {
			if strings.Contains(text, forbidden) {
				t.Fatalf("%q leaks %q", text, forbidden)
			}
		}
	}
	if strings.Contains(summary, "by the Director") || !strings.Contains(summary, erp.IssueCheckpointFailed.Error()) {
		t.Fatalf("the summary must describe the save failure: %s", summary)
	}

	records, err := f.DB.Executions(context.Background())
	if err != nil || len(records) != 1 || records[0].Phase != models.ExecutionPhaseFailed {
		t.Fatalf("durable execution: %d, %v, %+v", len(records), err, records)
	}

	if len(view.Runs) != 2 || view.Active {
		t.Fatalf("runs = %d, active = %v", len(view.Runs), view.Active)
	}
	recordedUsage := func(run executionapi.Turn) (input, output int64) {
		t.Helper()
		if len(run.Usage) != 1 || run.Usage[0].UncachedInput == nil || run.Usage[0].Output == nil {
			t.Fatalf("the run lost its recorded usage: %+v", run.Usage)
		}
		return *run.Usage[0].UncachedInput, *run.Usage[0].Output
	}
	if input, output := recordedUsage(view.Runs[0]); input != 100 || output != 10 {
		t.Fatalf("usage after the failure = %d in, %d out; want 100 in, 10 out", input, output)
	}
	time.Sleep(300 * time.Millisecond)
	if again := f.View(t); again.Phase != models.ExecutionPhaseFailed || len(f.AssigneeAdapter().Specs()) != 1 || len(f.ReviewerAdapter().Specs()) != 1 {
		t.Fatalf("the execution resumed by itself: %s with %d turns", again.Phase, len(f.AssigneeAdapter().Specs()))
	}

	armed.Store(false)
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(execfixture.KindOf(f.Harnesses.ReviewerHarness))))
	f.Start(t)
	done := f.Wait(t, models.ExecutionPhaseInReview)
	if input, output := recordedUsage(done.Runs[0]); input != 100 || output != 10 {
		t.Fatalf("usage after the retry = %d in, %d out; want 100 in, 10 out", input, output)
	}
	if done.ID != view.ID || len(done.Runs) < 2 || done.Runs[0].ID != view.Runs[0].ID || done.Metadata.Cause != "" {
		t.Fatalf("the retry did not resume the same execution: %+v", done.Runs)
	}
}

func TestAnOwnerStopAndAShutdownAreRecordedAsTheirOwnCause(t *testing.T) {
	t.Run("owner stop", func(t *testing.T) {
		f := execfixture.New(t, execfixture.Options{Description: testCriteria})
		started := make(chan agent.TurnSpec, 1)
		f.AssigneeAdapter().Queue(f.Hang(nil, started))
		f.Start(t)
		<-started
		if _, err := f.Service.Stop(context.Background(), f.IssueID); err != nil {
			t.Fatal(err)
		}
		view := f.Wait(t, models.ExecutionPhaseStopped)
		if view.Metadata.Cause != models.ExecutionCauseOwnerStop || !strings.Contains(summaryOf(t, f, view.IssueID), "STOPPED by the Director") {
			t.Fatalf("cause = %q, summary = %s", view.Metadata.Cause, summaryOf(t, f, view.IssueID))
		}
	})
	t.Run("turn limit", func(t *testing.T) {
		f := execfixture.New(t, execfixture.Options{
			Description: testCriteria,
			Limits:      workflow.TurnLimits{Duration: 2 * time.Second},
		})
		f.AssigneeAdapter().Queue(f.Hang(nil, make(chan agent.TurnSpec, 1)))
		f.Start(t)
		view := f.Wait(t, models.ExecutionPhaseFailed)
		if view.Metadata.Cause != models.ExecutionCauseTurnLimit || view.Metadata.Error != erp.TurnTimeReached.Error() {
			t.Fatalf("cause = %q, error = %q", view.Metadata.Cause, view.Metadata.Error)
		}
	})
	t.Run("application shutdown", func(t *testing.T) {
		f := execfixture.New(t, execfixture.Options{Description: testCriteria})
		started := make(chan agent.TurnSpec, 1)
		f.AssigneeAdapter().Queue(f.Hang(nil, started))
		f.Start(t)
		<-started
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := f.Service.Close(ctx); err != nil {
			t.Fatal(err)
		}
		view := f.View(t)
		summary := summaryOf(t, f, view.IssueID)
		if view.Phase != models.ExecutionPhaseStopped || view.Metadata.Cause != models.ExecutionCauseShutdown ||
			strings.Contains(summary, "by the Director") || !strings.Contains(summary, "application shut down") {
			t.Fatalf("phase = %s, cause = %q, summary = %s", view.Phase, view.Metadata.Cause, summary)
		}
	})
}
