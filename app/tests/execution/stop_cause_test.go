package execution_test

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow"

	wfmodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// failOnceCheckpoints fails one checkpoint write after it is armed and then
// saves every later one, like a save that reached its timeout under load.
type failOnceCheckpoints struct {
	workflow.Records
	armed  *atomic.Bool
	failed *atomic.Int32
}

func (f failOnceCheckpoints) SaveExecution(ctx context.Context, record wfmodel.ExecutionCheckpoint) error {
	if f.armed.Load() && f.failed.CompareAndSwap(0, 1) {
		return errors.New("injected save timeout in /private/var/secret-dir/app.db token=abc123")
	}
	return f.Records.SaveExecution(ctx, record)
}

// summaryOf returns the recorded execution summary of the view.
func summaryOf(t *testing.T, view workflowapi.Execution) string {
	t.Helper()
	for _, a := range view.Activity {
		if strings.HasPrefix(a.Text, "Execution summary") {
			return a.Text
		}
	}
	t.Fatalf("no execution summary recorded: %+v", view.Activity)
	return ""
}

// One failed checkpoint save followed by successful ones ends the run with the
// save failure as its cause. The later successful saves must not turn it into
// a Stop by the Director.
func TestAFailedCheckpointStaysTheCauseAndNeverBecomesADirectorStop(t *testing.T) {
	var armed atomic.Bool
	var failed atomic.Int32
	f := execfixture.New(t, execfixture.Options{
		Description: testCriteria,
		Heartbeat:   10 * time.Millisecond,
		Durable: func(next workflow.Records) workflow.Records {
			return failOnceCheckpoints{Records: next, armed: &armed, failed: &failed}
		},
	})
	started := make(chan agent.TurnSpec, 1)
	// The assignee's turn completes and reports usage; the reviewer's turn is
	// the one running when the save fails.
	f.AssigneeAdapter().Queue(f.Implement(change, cumulativeUsage(kindOf(f.Harnesses.AssigneeHarness), 100, 10, ptr(0.01))))
	hang := f.Hang(nil, started)
	hang.Events = agentmock.CommandEvents(agent.Claude, 1, "go test ./...", true)
	f.ReviewerAdapter().Queue(hang)
	f.Start(t)
	<-started
	armed.Store(true) // the heartbeat has unsaved progress: its save fails once
	view := f.Wait(t, workflowapi.PhaseFailed)

	if failed.Load() != 1 {
		t.Fatalf("injected %d failures, want exactly one", failed.Load())
	}
	if view.Cause != workflowapi.CauseCheckpoint {
		t.Fatalf("cause = %q, want %q", view.Cause, workflowapi.CauseCheckpoint)
	}
	if view.Phase == workflowapi.PhaseStopped || strings.Contains(strings.ToLower(view.Detail), "director") {
		t.Fatalf("a save failure is not an owner stop: %s %q", view.Phase, view.Detail)
	}
	// The owner learns the cause and the next action, and nothing internal.
	if view.Error != erp.IssueCheckpointFailed.Error() {
		t.Fatalf("error = %q", view.Error)
	}
	for _, want := range []string{"could not save", "disk space", "retry"} {
		if !strings.Contains(view.Error, want) {
			t.Fatalf("the reason does not say %q: %q", want, view.Error)
		}
	}
	summary := summaryOf(t, view)
	for _, text := range []string{view.Error, view.Detail, summary} {
		for _, forbidden := range []string{"/private/var", "secret-dir", "app.db", "abc123", "token=", "injected"} {
			if strings.Contains(text, forbidden) {
				t.Fatalf("%q leaks %q", text, forbidden)
			}
		}
	}
	if strings.Contains(summary, "by the Director") || !strings.Contains(summary, erp.IssueCheckpointFailed.Error()) {
		t.Fatalf("the summary must describe the save failure: %s", summary)
	}

	// The durable record says the same.
	records, err := f.DB.LoadExecutions(context.Background())
	if err != nil || len(records) != 1 || records[0].Phase != string(workflowapi.PhaseFailed) {
		t.Fatalf("durable execution: %d, %v, %+v", len(records), err, records)
	}

	// Partial work and usage are kept, and nothing resumes by itself.
	if len(view.Runs) != 2 || view.Active {
		t.Fatalf("runs = %d, active = %v", len(view.Runs), view.Active)
	}
	recordedUsage := func(run workflowapi.Run) (input, output int64) {
		t.Helper()
		if len(run.Usage) != 1 || run.Usage[0].InputTokens == nil || run.Usage[0].Output == nil {
			t.Fatalf("the run lost its recorded usage: %+v", run.Usage)
		}
		return *run.Usage[0].InputTokens, *run.Usage[0].Output
	}
	if input, output := recordedUsage(view.Runs[0]); input != 100 || output != 10 {
		t.Fatalf("usage after the failure = %d in, %d out; want 100 in, 10 out", input, output)
	}
	time.Sleep(300 * time.Millisecond)
	if again := f.View(t); again.Phase != workflowapi.PhaseFailed || len(f.AssigneeAdapter().Specs()) != 1 || len(f.ReviewerAdapter().Specs()) != 1 {
		t.Fatalf("the execution resumed by itself: %s with %d turns", again.Phase, len(f.AssigneeAdapter().Specs()))
	}

	// The Director's retry resumes the same execution and keeps its history.
	armed.Store(false)
	f.ReviewerAdapter().Queue(f.Review(collmodel.VerdictApproved, verification(), passingTests(kindOf(f.Harnesses.ReviewerHarness))))
	f.Start(t)
	done := f.Wait(t, workflowapi.PhaseInReview)
	if input, output := recordedUsage(done.Runs[0]); input != 100 || output != 10 {
		t.Fatalf("usage after the retry = %d in, %d out; want 100 in, 10 out", input, output)
	}
	if done.ObjectiveID != view.ObjectiveID || len(done.Runs) < 2 || done.Runs[0].TurnID != view.Runs[0].TurnID || done.Cause != "" {
		t.Fatalf("the retry did not resume the same execution: %+v", done.Runs)
	}
}

// An owner stop, an application shutdown and a turn limit each record their own
// cause. The budget cause is asserted in hard_budget_test.go and the checkpoint
// cause in the test above.
func TestAnOwnerStopAndAShutdownAreRecordedAsTheirOwnCause(t *testing.T) {
	t.Run("owner stop", func(t *testing.T) {
		f := execfixture.New(t, execfixture.Options{Description: testCriteria})
		started := make(chan agent.TurnSpec, 1)
		f.AssigneeAdapter().Queue(f.Hang(nil, started))
		f.Start(t)
		<-started
		if _, err := f.Service.Stop(f.IssueID); err != nil {
			t.Fatal(err)
		}
		view := f.Wait(t, workflowapi.PhaseStopped)
		if view.Cause != workflowapi.CauseOwnerStop || !strings.Contains(summaryOf(t, view), "STOPPED by the Director") {
			t.Fatalf("cause = %q, summary = %s", view.Cause, summaryOf(t, view))
		}
	})
	t.Run("turn limit", func(t *testing.T) {
		f := execfixture.New(t, execfixture.Options{
			Description: testCriteria,
			Limits:      workflow.TurnLimits{Duration: 2 * time.Second},
		})
		f.AssigneeAdapter().Queue(f.Hang(nil, make(chan agent.TurnSpec, 1)))
		f.Start(t)
		view := f.Wait(t, workflowapi.PhaseFailed)
		if view.Cause != workflowapi.CauseLimit || view.Error != erp.TurnTimeReached.Error() {
			t.Fatalf("cause = %q, error = %q", view.Cause, view.Error)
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
		summary := summaryOf(t, view)
		if view.Phase != workflowapi.PhaseStopped || view.Cause != workflowapi.CauseShutdown ||
			strings.Contains(summary, "by the Director") || !strings.Contains(summary, "application shut down") {
			t.Fatalf("phase = %s, cause = %q, summary = %s", view.Phase, view.Cause, summary)
		}
	})
}
