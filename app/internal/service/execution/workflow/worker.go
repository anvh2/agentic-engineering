package workflow

import (
	"context"
	"errors"
	"fmt"
	"slices"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	observability "github.com/anvh2/agentic-engineering/app/api/observability"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	exemodels "github.com/anvh2/agentic-engineering/app/internal/service/execution/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func (s *service) Stop(ctx context.Context, issueID int64) (executionapi.Execution, error) {
	logger := s.log.WithName("Workflow.Stop").WithValues("issue_id", issueID)
	var none executionapi.Execution
	s.mu.Lock()
	defer s.mu.Unlock()
	e, err := s.executionLocked(ctx, issueID)
	if err != nil {
		return none, erp.IssueExecutionFailed
	}
	if e == nil {
		return none, erp.IssueNotFound
	}
	if e.row.Phase == models.ExecutionPhaseAccepting || e.row.Phase == models.ExecutionPhaseAccepted {
		return none, fmt.Errorf("%w: the Director's acceptance cannot be stopped", erp.IssueInvalid)
	}
	if e.running {
		if e.row.Phase == models.ExecutionPhaseInReview {
			return none, erp.IssueRunning
		}
		if e.row.Phase != models.ExecutionPhaseStopping {
			e.setCause(models.ExecutionCauseOwnerStop)
			e.transition(models.ExecutionPhaseStopping, "Interrupting the native turn")
			e.cancel()
			if err := s.persistLocked(e); err != nil {
				return none, err
			}
		}
		return s.view(ctx, e)
	}
	if e.row.Phase == models.ExecutionPhaseInReview || e.row.Phase == models.ExecutionPhaseFailed || e.row.Phase == models.ExecutionPhaseInterrupted {
		issue, err := s.store.Issue(ctx, issueID)
		if err != nil && !errors.Is(err, store.ErrMissing) {
			logger.Error(err, "Store.Issue")
			return none, erp.IssueExecutionFailed
		}
		if err == nil && issue.Status == models.IssueStatusDone && e.row.Phase != models.ExecutionPhaseInReview {
			return none, fmt.Errorf("%w: reopen the issue before stopping its execution", erp.IssueInvalid)
		}
		e.transition(models.ExecutionPhaseStopped, "Stopped by the Director")
		e.row.Metadata.ApprovedReview, e.row.Metadata.Verdict = "", ""
		if err := s.persistLocked(e); err != nil {
			return none, err
		}
	}
	return s.view(ctx, e)
}

func (s *service) launchLocked(e *execution) error {
	phase, detail := e.row.Phase, e.row.Metadata.Detail
	e.transition(models.ExecutionPhaseRunning, executionapi.DetailResponding)
	e.row.Metadata.Error, e.row.Metadata.Cause = "", ""
	if err := s.persistLocked(e); err != nil {
		e.row.Phase, e.row.Metadata.Detail = phase, detail
		return err
	}
	s.startWorkerLocked(e)
	return nil
}

func (s *service) startWorkerLocked(e *execution) {
	ctx, cancel := context.WithCancel(s.ctx)
	e.running, e.cancel = true, cancel
	e.run++
	s.workers++
	go s.work(ctx, cancel, e, e.run)
}

func (s *service) work(ctx context.Context, cancel context.CancelFunc, e *execution, run int) {
	defer s.finishWorker()
	defer cancel()
	trace := s.traceAttempt(e)
	s.traceBudget(ctx, trace)
	if trace != nil {
		s.mu.Lock()
		phase := string(e.row.Phase)
		s.mu.Unlock()
		e.runSpan = trace.Start(trace.Root(), "RUN", "execution.run", observability.SourceAeRuntime, "", map[string]string{"phase": phase})
		e.span = e.runSpan
	}
	err := s.execute(ctx, e)
	summary := s.readSummaryInputs(ctx, e)
	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.traceRunEnd(e, err)
	if e.run != run || !e.running || e.row.Phase == models.ExecutionPhaseAccepting {
		return
	}
	e.running = false
	completed := err == nil && e.row.Phase == models.ExecutionPhaseInReview
	if e.row.Metadata.Cause == models.ExecutionCauseCheckpoint {
		e.transition(models.ExecutionPhaseFailed, "Progress could not be saved")
		e.row.Metadata.Error = erp.IssueCheckpointFailed.Error()
	} else if ctx.Err() != nil && !completed {
		e.transition(models.ExecutionPhaseStopped, stopDetail(e.row.Metadata.Cause))
		e.discountInterrupted()
	} else if err != nil {
		s.failLocked(ctx, e, err)
	}
	if completed {
		pending, countErr := s.pendingCount(context.WithoutCancel(ctx), e)
		if countErr == nil && pending > 0 && !s.closing {
			if err := s.launchLocked(e); err != nil {
				e.row.Metadata.Error = err.Error()
			}
			return
		}
	}
	finished := e.row.Phase == models.ExecutionPhaseInReview || e.row.Phase == models.ExecutionPhaseFailed || e.row.Phase == models.ExecutionPhaseStopped
	if finished {
		s.summarizeLocked(ctx, e, summary)
	}
	if err := s.persistLocked(e); err != nil {
		e.row.Metadata.Error = err.Error()
	}
}

func stopDetail(cause models.ExecutionCause) string {
	if cause == models.ExecutionCauseOwnerStop {
		return "Stopped by the Director"
	}
	if cause == models.ExecutionCauseShutdown {
		return "Stopped by application shutdown"
	}
	return "Stopped before completion"
}

func failureCause(err error) models.ExecutionCause {
	var (
		stop      *turnStop
		escalated escalation
	)
	if errors.As(err, &escalated) {
		return models.ExecutionCauseEscalation
	}
	if errors.As(err, &stop) {
		return models.ExecutionCauseTurnLimit
	}
	if errors.Is(err, erp.IssueBudgetReached) || errors.Is(err, erp.TurnBudgetReached) || errors.Is(err, erp.IssueBudgetUnverifiable) {
		return models.ExecutionCauseBudget
	}
	if errors.Is(err, erp.IssueProviderLimited) {
		return models.ExecutionCauseProviderLimit
	}
	if errors.Is(err, erp.IssueProviderUnavailable) {
		return models.ExecutionCauseProviderError
	}
	return ""
}

// interrupts reports whether a cause ended the attempt from outside the work:
// the Owner, the application or the model provider, not the agents.
func interrupts(cause models.ExecutionCause) bool {
	return cause == models.ExecutionCauseOwnerStop || cause == models.ExecutionCauseShutdown ||
		cause == models.ExecutionCauseProviderLimit || cause == models.ExecutionCauseProviderError
}

// discountInterrupted keeps an attempt that the agents did not fail out of the
// retry limit. An attempt in which no turn started says nothing about them
// either.
func (e *execution) discountInterrupted() {
	if interrupts(e.row.Metadata.Cause) || !e.dispatched {
		discount(&e.row.Metadata, e.attempt.Number)
	}
}

func discount(metadata *models.ExecutionMetadata, attempt int) {
	if !slices.Contains(metadata.UncountedAttemptNumbers, attempt) {
		metadata.UncountedAttemptNumbers = append(metadata.UncountedAttemptNumbers, attempt)
	}
}

func failureDetail(err error) string {
	if failure := exemodels.AsPreflightError(err); failure != nil {
		return failure.Report()
	}
	if rejection := modelRejection(err); rejection != "" {
		return rejection
	}
	return "Execution failed"
}

func (s *service) failLocked(ctx context.Context, e *execution, err error) {
	e.transition(models.ExecutionPhaseFailed, failureDetail(err))
	e.row.Metadata.Error = executionError(err).Error()
	e.setCause(failureCause(err))
	escalated := e.row.Metadata.Cause == models.ExecutionCauseEscalation
	if escalated && !slices.Contains(e.row.Metadata.EscalatedAttemptNumbers, e.attempt.Number) {
		e.row.Metadata.EscalatedAttemptNumbers = append(e.row.Metadata.EscalatedAttemptNumbers, e.attempt.Number)
	}
	e.discountInterrupted()
	if failure := exemodels.AsPreflightError(err); failure != nil {
		s.notice(ctx, e, "preflight", failure.Report())
	}
	if rejection := modelRejection(err); rejection != "" {
		s.notice(ctx, e, "preflight", rejection)
	}
}

func (s *service) ExecutionChanged(executionID int64) {
	s.changedMu.Lock()
	s.changed[executionID] = struct{}{}
	s.changedMu.Unlock()
	select {
	case s.changedSignal <- struct{}{}:
	default:
	}
}

func (s *service) publishChanges() {
	defer s.finishWorker()
	logger := s.log.WithName("Workflow.publishChanges")
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-s.changedSignal:
		}
		s.changedMu.Lock()
		changed := s.changed
		s.changed = map[int64]struct{}{}
		s.changedMu.Unlock()
		for executionID := range changed {
			row, err := s.store.Execution(s.ctx, executionID)
			if errors.Is(err, context.Canceled) {
				return
			}
			if err != nil {
				logger.Error(err, "Store.Execution", "execution_id", executionID)
				continue
			}
			s.notify(row.IssueID)
		}
	}
}
