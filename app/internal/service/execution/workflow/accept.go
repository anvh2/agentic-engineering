package workflow

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	collaborationapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

func (s *service) Accept(ctx context.Context, issueID int64, note string) (executionapi.Execution, error) {
	logger := s.log.WithName("Workflow.Accept").WithValues("issue_id", issueID)
	var none executionapi.Execution
	note = strings.TrimSpace(note)
	if len(note) > collaborationapi.MaxSummaryBytes/2 {
		return none, erp.Invalid(erp.AcceptNoteTooLong)
	}
	e, done, err := s.admitAccept(ctx, issueID, note)
	if err != nil || done != nil {
		if done != nil {
			return *done, err
		}
		return none, err
	}
	defer s.finishWorker()
	acceptCtx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(s.ctx, cancel)
	defer cancel()
	defer stop()
	err = s.verifyAcceptance(acceptCtx, e)

	s.mu.Lock()
	defer s.mu.Unlock()
	e.running = false
	if errors.Is(err, erp.IssueStale) {
		e.transition(models.ExecutionPhaseFailed, "Acceptance refused")
		e.row.Metadata.Error = erp.IssueStale.Error()
		withdraw(e)
		persistErr := s.persistLocked(e)
		view, viewErr := s.view(ctx, e)
		return view, errors.Join(err, persistErr, viewErr)
	}
	if err != nil {
		e.transition(models.ExecutionPhaseInReview, "Waiting for the Director")
		persistErr := s.persistLocked(e)
		view, viewErr := s.view(ctx, e)
		return view, errors.Join(err, persistErr, viewErr)
	}
	acceptedAt := time.Now().UTC()
	e.transition(models.ExecutionPhaseAccepted, "Accepted by the Director")
	e.row.AcceptedAt, e.row.Metadata.AcceptNote = &acceptedAt, note
	if err := s.persistLocked(e); err != nil {
		e.row.Phase, e.row.AcceptedAt = models.ExecutionPhaseInReview, nil
		e.row.Metadata.Detail = "Waiting for the Director"
		return none, err
	}
	s.traceAccepted(e)
	if err := s.settle(ctx, e.row.ID); err != nil {
		logger.Error(err, "settle", "execution_id", e.row.ID)
		e.row.Metadata.SettlementPending = true
		if err := s.persistLocked(e); err != nil {
			return none, err
		}
		view, viewErr := s.view(ctx, e)
		s.assessDelivery(ctx, &view)
		return view, errors.Join(erp.IssueSettlementPending, viewErr)
	}
	view, err := s.view(ctx, e)
	s.assessDelivery(ctx, &view)
	return view, err
}

func (s *service) admitAccept(ctx context.Context, issueID int64, note string) (*execution, *executionapi.Execution, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, err := s.executionLocked(ctx, issueID)
	if err != nil {
		return nil, nil, erp.IssueExecutionFailed
	}
	if e == nil {
		return nil, nil, erp.IssueNotFound
	}
	if !e.running && e.row.Phase == models.ExecutionPhaseAccepted {
		if e.row.Metadata.SettlementPending {
			if err := s.settle(context.WithoutCancel(ctx), e.row.ID); err != nil {
				s.log.WithName("Workflow.Accept").Error(err, "settle", "execution_id", e.row.ID)
				view, viewErr := s.view(ctx, e)
				return nil, &view, errors.Join(erp.IssueSettlementPending, viewErr)
			}
			e.row.Metadata.SettlementPending = false
			if err := s.persistLocked(e); err != nil {
				return nil, nil, err
			}
		}
		view, err := s.view(ctx, e)
		return nil, &view, err
	}
	pending, err := s.pendingCount(ctx, e)
	if err != nil {
		return nil, nil, erp.IssueExecutionFailed
	}
	if e.running || e.row.Phase != models.ExecutionPhaseInReview || e.row.Metadata.Verdict != models.ReviewVerdictApproved || pending > 0 || s.closing {
		return nil, nil, erp.IssueNotInReview
	}
	e.running = true
	e.transition(models.ExecutionPhaseAccepting, "Verifying the approved change")
	e.row.Metadata.AcceptNote = note
	if err := s.persistLocked(e); err != nil {
		e.running = false
		return nil, nil, err
	}
	s.workers++
	return e, nil, nil
}

func (s *service) verifyAcceptance(ctx context.Context, e *execution) (resultErr error) {
	leases, err := leaseWorkspaces(ctx, e)
	if err != nil {
		return err
	}
	defer func() {
		if err := closeLeases(leases); err != nil && resultErr == nil {
			resultErr = fmt.Errorf("release workspace lease: %w", err)
		}
	}()
	reviews, err := s.reviews(ctx, e)
	if err != nil {
		return err
	}
	if len(reviews) == 0 {
		return erp.IssueNotInReview
	}
	latest := reviews[len(reviews)-1]
	if strconv.FormatInt(latest.ID, 10) != e.row.Metadata.ApprovedReview || latest.Verdict != models.ReviewVerdictApproved {
		return erp.IssueNotInReview
	}
	return s.verifyUnchanged(ctx, e, slices.Clone(e.row.Metadata.Trees))
}

func (s *service) settle(ctx context.Context, executionID int64) error {
	ctx, cancel := s.checkpointContext(ctx)
	defer cancel()
	if err := s.store.CloseSessions(ctx, executionID); err != nil {
		return fmt.Errorf("close sessions: %w", err)
	}
	if err := s.releaseKnowledge(executionID); err != nil {
		return fmt.Errorf("release knowledge: %w", err)
	}
	return nil
}
