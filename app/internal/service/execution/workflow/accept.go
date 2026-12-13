package workflow

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	collaborationapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/api"
	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
)

func (s *Service) Accept(ctx context.Context, issueID, note string) (workflowapi.Execution, error) {
	if err := s.readable(issueID); err != nil {
		return workflowapi.Execution{}, err
	}
	note = strings.TrimSpace(note)
	if len(note) > collaborationapi.MaxSummaryBytes/2 {
		return workflowapi.Execution{}, erp.Invalid(erp.AcceptNoteTooLong)
	}
	s.mu.Lock()
	e := s.executions[issueID]
	if e == nil {
		s.mu.Unlock()
		return workflowapi.Execution{}, erp.IssueNotFound
	}
	if !e.running && e.view.Phase == workflowapi.PhaseAccepted {
		if e.view.SettlementPending {
			if err := s.reconcileSettlement(context.WithoutCancel(ctx), e); err != nil {
				view := s.cloneLocked(e)
				s.mu.Unlock()
				return view, erp.IssueSettlementPending
			}
			e.view.SettlementPending = false
			if err := s.persistLocked(e); err != nil {
				s.mu.Unlock()
				return workflowapi.Execution{}, err
			}
		}
		view := s.cloneLocked(e)
		s.mu.Unlock()
		return view, nil
	}
	if e.running || e.view.Phase != workflowapi.PhaseInReview || e.verdict != collmodel.VerdictApproved || e.pendingCount() > 0 || s.closing {
		s.mu.Unlock()
		return workflowapi.Execution{}, erp.IssueNotInReview
	}
	e.running = true
	e.transition(workflowapi.PhaseAccepting, "Verifying the approved change")
	e.view.AcceptNote = note
	if err := s.persistLocked(e); err != nil {
		e.running = false
		s.mu.Unlock()
		return workflowapi.Execution{}, err
	}
	s.workers++
	s.mu.Unlock()

	defer s.finishWorker()
	acceptCtx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(s.ctx, cancel)
	defer cancel()
	defer stop()
	err := s.accept(acceptCtx, e, note)

	s.mu.Lock()
	defer s.mu.Unlock()
	e.running = false
	if errors.Is(err, erp.IssueStale) {
		e.transition(workflowapi.PhaseFailed, "Acceptance refused")
		e.view.Error, e.view.ApprovedReview = erp.IssueStale.Error(), ""
		e.submitted, e.verdict = false, ""
		s.recordLocked(e, "lifecycle", "Runtime", "Acceptance refused: "+err.Error())
		return s.cloneLocked(e), errors.Join(err, s.persistLocked(e))
	}
	if err != nil {
		e.transition(workflowapi.PhaseInReview, "Waiting for the Director")
		return s.cloneLocked(e), errors.Join(err, s.persistLocked(e))
	}
	e.transition(workflowapi.PhaseAccepted, "Accepted by the Director")
	e.view.AcceptedAt, e.view.AcceptNote = now(), note
	s.traceAccepted(e)
	s.recordLocked(e, "lifecycle", "Director", "Accepted the reviewed change")
	err = s.persistLocked(e)
	if err != nil {
		return s.cloneLocked(e), err
	}
	if e.view.SettlementPending {
		return s.cloneLocked(e), erp.IssueSettlementPending
	}
	return s.cloneLocked(e), nil
}

func (s *Service) accept(ctx context.Context, e *execution, note string) (resultErr error) {
	leases, err := leaseWorkspaces(ctx, e)
	if err != nil {
		return err
	}
	defer func() {
		if err := closeLeases(leases); err != nil && resultErr == nil {
			resultErr = fmt.Errorf("release workspace lease: %w", err)
		}
	}()
	s.mu.Lock()
	objectiveID, approved := e.view.ObjectiveID, e.view.ApprovedReview
	trees := slices.Clone(e.trees)
	s.mu.Unlock()

	reviews, err := s.mailbox.ListReviews(ctx, objectiveID)
	if err != nil {
		return err
	}
	if len(reviews) == 0 || reviews[len(reviews)-1].ID != approved || reviews[len(reviews)-1].Verdict != collmodel.VerdictApproved {
		return erp.IssueNotInReview
	}
	if err := s.verifyUnchanged(ctx, e, trees); err != nil {
		return err
	}
	deliveries := s.assessDelivery(ctx, e)
	if err := s.runtime.AcceptObjective(ctx, objectiveID, approved); err != nil {
		return err
	}
	if err := s.settleAccepted(e); err != nil {
		s.mu.Lock()
		e.view.SettlementPending = true
		s.recordLocked(e, "lifecycle", "Runtime", "Acceptance recorded; knowledge cleanup needs reconciliation")
		s.mu.Unlock()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	e.recordDelivery(deliveries)
	return nil
}

func (s *Service) settleAccepted(e *execution) error {
	return s.releaseKnowledgeGeneration(e, e.firstAttempt())
}

func (s *Service) reconcileSettlement(ctx context.Context, e *execution) error {
	if err := s.settleObjectives(ctx, e.history...); err != nil {
		return err
	}
	if err := s.releaseHistoricalKnowledge(e); err != nil {
		return err
	}
	if e.view.Phase == workflowapi.PhaseAccepted {
		status, err := s.runtime.ObjectiveStatus(ctx, e.view.ObjectiveID)
		if err != nil {
			return err
		}
		if status != runtimeapi.ObjectiveDone {
			if err := s.runtime.SettleAccepted(ctx, e.view.ObjectiveID); err != nil {
				s.log.Error(err, "settle accepted objective", "objective_id", e.view.ObjectiveID)
				return err
			}
		}
		return s.settleAccepted(e)
	}
	return nil
}
