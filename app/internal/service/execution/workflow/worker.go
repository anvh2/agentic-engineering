package workflow

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"

	workmodel "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// Stop interrupts an active execution, or withdraws a result that waits for
// the Director. Stopping a stopped execution has no effect.
func (s *Service) Stop(issueID string) (workflowapi.Execution, error) {
	if err := s.readable(issueID); err != nil {
		return workflowapi.Execution{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.executions[issueID]
	if e == nil {
		return workflowapi.Execution{}, erp.IssueNotFound
	}
	if e.view.Phase == workflowapi.PhaseAccepting || e.view.Phase == workflowapi.PhaseAccepted {
		return workflowapi.Execution{}, fmt.Errorf("%w: the Director's acceptance cannot be stopped", erp.IssueInvalid)
	}
	if e.running {
		if e.view.Phase == workflowapi.PhaseInReview {
			return workflowapi.Execution{}, erp.IssueRunning
		}
		if e.view.Phase != workflowapi.PhaseStopping {
			e.setCauseLocked(workflowapi.CauseOwnerStop)
			e.transition(workflowapi.PhaseStopping, "Interrupting the native turn")
			s.recordLocked(e, "lifecycle", "Director", "Stop requested")
			e.cancel()
			if err := s.persistLocked(e); err != nil {
				return workflowapi.Execution{}, err
			}
		}
		return s.cloneLocked(e), nil
	}
	if e.view.Phase == workflowapi.PhaseInReview || e.view.Phase == workflowapi.PhaseFailed || e.view.Phase == workflowapi.PhaseInterrupted {
		// A manually completed issue keeps its failed execution as it was. A
		// result still in review may be withdrawn, so that the issue can be
		// reopened without accepting it.
		issue, err := s.board.WorkingIssue(s.ctx, issueID)
		if err != nil && !errors.Is(err, store.ErrMissing) {
			return workflowapi.Execution{}, s.boardError(err)
		}
		if err == nil && issue.Status == workmodel.Done && e.view.Phase != workflowapi.PhaseInReview {
			return workflowapi.Execution{}, fmt.Errorf("%w: reopen the issue before stopping its execution", erp.IssueInvalid)
		}
		// A stopped result needs a fresh independent verdict.
		e.transition(workflowapi.PhaseStopped, "Stopped by the Director")
		e.view.ApprovedReview = ""
		e.verdict = ""
		s.recordLocked(e, "lifecycle", "Director", "Stopped")
		if err := s.persistLocked(e); err != nil {
			return workflowapi.Execution{}, err
		}
	}
	return s.cloneLocked(e), nil
}

// launchLocked starts the execution's worker. s.mu must be held.
func (s *Service) launchLocked(e *execution, phase workflowapi.Phase) error {
	if err := s.admitLocked(e, phase); err != nil {
		return err
	}
	s.startWorkerLocked(e)
	return nil
}

// admitLocked moves e into phase and makes it durable. On failure e is left in
// its previous phase and nothing runs.
func (s *Service) admitLocked(e *execution, phase workflowapi.Phase) error {
	previousPhase, previousDetail, previousCause := e.view.Phase, e.view.Detail, e.view.Cause
	e.transition(phase, "Starting")
	e.view.Error, e.view.Cause = "", ""
	if err := s.persistLocked(e); err != nil {
		e.view.Phase, e.view.Detail, e.view.Cause = previousPhase, previousDetail, previousCause
		return err
	}
	return nil
}

// startWorkerLocked runs an admitted execution.
func (s *Service) startWorkerLocked(e *execution) {
	ctx, cancel := context.WithCancel(s.ctx)
	e.running, e.cancel = true, cancel
	e.run++
	s.workers++
	go s.work(ctx, cancel, e, e.run)
}

func (s *Service) work(ctx context.Context, cancel context.CancelFunc, e *execution, run int) {
	defer s.finishWorker()
	defer cancel()
	trace := s.traceAttempt(e)
	s.traceBudget(ctx, trace)
	if trace != nil {
		e.runSpan = trace.Start(trace.Root(), "RUN", "execution.run", observability.SourceAeRuntime, "", map[string]string{"phase": string(e.view.Phase)})
		e.span = e.runSpan
	}
	err := s.execute(ctx, e)
	summary := s.readSummaryInputs(ctx, e)
	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.traceRunEnd(e, err)
	if e.run != run || !e.running || e.view.Phase == workflowapi.PhaseAccepting {
		return // execute already handed the execution over.
	}
	e.running = false
	// A result that already reached review survives a concurrent shutdown.
	completed := err == nil && e.view.Phase == workflowapi.PhaseInReview
	// The first cause that ended the run decides its outcome. A later
	// successful save must not turn a failed one into an owner stop.
	if e.view.Cause == workflowapi.CauseCheckpoint {
		e.transition(workflowapi.PhaseFailed, "Progress could not be saved")
		e.view.Error = erp.IssueCheckpointFailed.Error()
		s.recordLocked(e, "lifecycle", "Runtime", "Execution failed: "+e.view.Error)
	} else if ctx.Err() != nil && !completed {
		switch e.view.Cause {
		case workflowapi.CauseOwnerStop:
			e.transition(workflowapi.PhaseStopped, "Stopped by the Director")
			s.recordLocked(e, "lifecycle", "Runtime", "Execution stopped by the Director")
		case workflowapi.CauseShutdown:
			e.transition(workflowapi.PhaseStopped, "Stopped by application shutdown")
			s.recordLocked(e, "lifecycle", "Runtime", "Execution stopped because the application shut down")
		default:
			// Nothing recorded an owner stop or a shutdown: do not blame the Director.
			e.transition(workflowapi.PhaseStopped, "Stopped before completion")
			s.recordLocked(e, "lifecycle", "Runtime", "Execution stopped without a recorded cause")
		}
	} else if err != nil {
		s.failLocked(e, err)
	}
	if e.view.Phase == workflowapi.PhaseInReview && err == nil {
		if e.pendingCount() > 0 && !s.closing {
			if err := s.launchLocked(e, workflowapi.PhaseResponding); err != nil {
				e.view.Error = err.Error()
			}
			return
		}
		s.summarizeLocked(e, summary)
		if err := s.persistLocked(e); err != nil {
			e.view.Error = err.Error()
		}
		s.notify(e.view.IssueID)
		return
	}
	if e.persistErr == nil && (e.view.Phase == workflowapi.PhaseFailed || e.view.Phase == workflowapi.PhaseStopped) {
		s.summarizeLocked(e, summary)
	}
	if err := s.persistLocked(e); err != nil {
		e.view.Error = err.Error()
	}
}

// setCauseLocked records why the run ended unless an earlier cause is already
// recorded. s.mu must be held.
func (e *execution) setCauseLocked(cause workflowapi.Cause) {
	if e.view.Cause == "" {
		e.view.Cause = cause
	}
}

// failureCause names the cause of a failed run when it is an escalation, a turn
// limit or the budget; other failures have no named cause.
func failureCause(err error) workflowapi.Cause {
	var (
		stop      *turnStop
		escalated escalation
	)
	if errors.As(err, &escalated) {
		return workflowapi.CauseEscalation
	}
	if errors.As(err, &stop) {
		return workflowapi.CauseLimit
	}
	if errors.Is(err, erp.IssueBudgetReached) || errors.Is(err, erp.TurnBudgetReached) || errors.Is(err, erp.IssueBudgetUnverifiable) {
		return workflowapi.CauseBudget
	}
	return ""
}

// failLocked records why the execution failed. Service.mu is held.
func (s *Service) failLocked(e *execution, err error) {
	e.transition(workflowapi.PhaseFailed, "Execution failed")
	e.view.Error = executionError(err).Error()
	e.setCauseLocked(failureCause(err))
	escalated := e.view.Cause == workflowapi.CauseEscalation
	if escalated && !slices.Contains(e.view.EscalatedAttempts, e.view.Attempt) {
		e.view.EscalatedAttempts = append(e.view.EscalatedAttempts, e.view.Attempt)
	}
	message := "Execution failed: " + e.view.Error
	if escalated {
		message = "Waiting for the Director's decision: " + e.view.Error + ". The attempt does not count toward the retry limit"
	}
	s.recordLocked(e, "lifecycle", "Runtime", message)
	if failure := runtimeapi.AsPreflightError(err); failure != nil {
		s.recordLocked(e, "preflight", "Runtime", failure.Report())
	}
}

func (s *Service) finishWorker() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.workers--
	s.closeDoneLocked()
}

// recordLocked appends an activity entry. s.mu must be held.
func (s *Service) recordLocked(e *execution, kind, actor, text string) {
	seq := 1
	if n := len(e.view.Activity); n > 0 {
		seq = e.view.Activity[n-1].Seq + 1
	}
	activity := workflowapi.Activity{
		Seq:   seq,
		At:    now(),
		Kind:  kind,
		Actor: actor,
		Text:  text,
	}
	e.view.Activity = append(e.view.Activity, activity)
	e.unsaved = true
	if over := len(e.view.Activity) - maxActivity; over > 0 {
		e.view.Activity = slices.Delete(e.view.Activity, 0, over)
	}
}

// changedLocked stamps the view and notifies listeners. s.mu must be held; the
// notifier never blocks.
func (s *Service) changedLocked(e *execution) {
	e.view.UpdatedAt = now()
	e.unsaved = true
	s.notify(e.view.IssueID)
}

func now() string { return time.Now().UTC().Format(time.RFC3339Nano) }
