package workflow

import (
	"errors"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"
	"github.com/go-logr/logr"
)

// A save that failed once while a turn ran stays the cause of the run even
// when every later save succeeds, and a later Stop does not replace it.
func TestAFailedSaveKeepsItsCauseAfterLaterSavesSucceed(t *testing.T) {
	durable := &checkpointStore{}
	s := &Service{ctx: t.Context(), durable: durable, log: logr.Discard(), notify: func(string) {}}
	e := longExecution()
	e.running = true
	durable.err = errors.New("disk full")
	if err := s.persistLocked(e); !errors.Is(err, erp.IssueExecutionFailed) {
		t.Fatalf("err = %v", err)
	}
	durable.err = nil
	if err := s.persistLocked(e); err != nil || e.persistErr != nil {
		t.Fatalf("save: %v, %v", err, e.persistErr)
	}
	if e.view.Cause != workflowapi.CauseCheckpoint {
		t.Fatalf("cause = %q, want %q", e.view.Cause, workflowapi.CauseCheckpoint)
	}
	e.setCauseLocked(workflowapi.CauseOwnerStop)
	if e.view.Cause != workflowapi.CauseCheckpoint {
		t.Fatalf("cause = %q after a later stop", e.view.Cause)
	}
}

func TestOnlyAnOwnerStopIsDescribedAsStoppedByTheDirector(t *testing.T) {
	for cause, want := range map[workflowapi.Cause]string{
		workflowapi.CauseOwnerStop: "STOPPED by the Director",
		workflowapi.CauseShutdown:  "application shut down",
		"":                         "no owner stop was recorded",
	} {
		view := workflowapi.Execution{Phase: workflowapi.PhaseStopped, Attempt: 1, Cause: cause}
		summary := executionSummary(view, nil, 3, summaryInputs{})
		if !strings.Contains(summary, want) {
			t.Fatalf("cause %q: %s", cause, summary)
		}
		if cause != workflowapi.CauseOwnerStop && strings.Contains(summary, "by the Director before") {
			t.Fatalf("cause %q is blamed on the Director: %s", cause, summary)
		}
	}
}
