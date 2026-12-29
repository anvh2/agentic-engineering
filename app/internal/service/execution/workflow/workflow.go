package workflow

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

const (
	maxPatchPreview = 200 << 10
	captureTimeout  = 3 * time.Minute

	purposeImplement = "implement"
	purposeRevise    = "revise"
	purposeReview    = "review"
	purposeRespond   = "respond to Director"
)

type step int

const (
	stepImplement step = iota
	stepAnswerAssignee
	stepReview
	stepStopped
	stepDone
)

func triggerOf(purpose string) models.TurnTrigger {
	if purpose == purposeRespond {
		return models.TurnTriggerHuman
	}
	if purpose == purposeImplement {
		return models.TurnTriggerStart
	}
	return models.TurnTriggerWake
}

func purposeOf(turn executionapi.Turn) string {
	if turn.Trigger == models.TurnTriggerHuman {
		return purposeRespond
	}
	if turn.Participant.Duty == models.DutyReviewer {
		return purposeReview
	}
	if turn.Trigger == models.TurnTriggerStart {
		return purposeImplement
	}
	return purposeRevise
}

func (s *service) execute(ctx context.Context, e *execution) (resultErr error) {
	s.mu.Lock()
	issueID, prepared := e.row.IssueID, e.prepared()
	s.mu.Unlock()
	logger := s.log.WithName("Workflow.execute").WithValues("issue_id", issueID)
	if !prepared {
		span, parent := s.startStep(e, "PREPARATION", "execution.prepare", nil)
		err := s.prepare(ctx, e)
		s.endStep(e, span, parent, err)
		if err != nil {
			return err
		}
	}
	leases, err := leaseWorkspaces(ctx, e)
	if err != nil {
		return err
	}
	defer func() {
		if err := closeLeases(leases); err != nil && resultErr == nil {
			resultErr = fmt.Errorf("release workspace lease: %w", err)
		}
	}()
	e.leases = leases
	defer func() { e.leases = nil }()
	if e.row.Metadata.Request.WorkspacePolicy == models.WorkspacePolicyCurrent {
		turns, err := s.store.Turns(ctx, e.row.ID, 1)
		if err != nil {
			logger.Error(err, "Store.Turns", "execution_id", e.row.ID)
			return err
		}
		if len(turns) == 0 && e.row.Metadata.ContinuedFrom == 0 {
			for _, checkout := range e.checkouts {
				if err := checkout.VerifyClean(ctx); err != nil {
					return fmt.Errorf("%w: %w", erp.IssueWorkspaceDirty, err)
				}
			}
		}
	}
	if err := s.deliverQueued(ctx, e); err != nil {
		return err
	}
	s.mu.Lock()
	if e.restartRounds {
		e.restartRounds = false
		e.row.Metadata.ReviewRounds = 0
	}
	s.mu.Unlock()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		next, err := s.next(ctx, e)
		if err != nil {
			return err
		}
		if next == stepDone {
			return nil
		}
		if next == stepStopped {
			return context.Canceled
		}
		kind, name := "IMPLEMENTATION", "implementation"
		if next == stepAnswerAssignee {
			kind, name = "RESPONSE", "director.response"
		} else if next == stepReview {
			kind, name = "REVIEW", "review"
		} else if e.row.Metadata.ReviewRounds > 0 {
			kind, name = "REVISION", "revision"
		}
		span, parent := s.startStep(e, kind, name, map[string]string{"round": strconv.Itoa(e.row.Metadata.ReviewRounds)})
		if next == stepImplement {
			err = s.implement(ctx, e)
		} else if next == stepAnswerAssignee {
			err = s.answer(ctx, e)
		} else {
			err = s.review(ctx, e)
		}
		s.endStep(e, span, parent, err)
		if err != nil {
			return err
		}
	}
}

func (s *service) next(ctx context.Context, e *execution) (step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e.row.Phase == models.ExecutionPhaseStopping {
		return stepStopped, nil
	}
	if !e.row.Metadata.Submitted {
		return stepImplement, nil
	}
	pending, err := s.pendingByDuty(ctx, e)
	if err != nil {
		return stepDone, err
	}
	if len(pending[models.DutyAssignee]) > 0 {
		return stepAnswerAssignee, nil
	}
	if e.row.Metadata.Verdict != models.ReviewVerdictApproved || len(pending[models.DutyReviewer]) > 0 {
		return stepReview, nil
	}
	e.transition(models.ExecutionPhaseInReview, "Waiting for the Director")
	if err := s.persistLocked(e); err != nil {
		return stepDone, err
	}
	return stepDone, nil
}

func (s *service) implement(ctx context.Context, e *execution) error {
	purpose, detail, prompt := purposeImplement, executionapi.DetailImplementing, implementPrompt(e)
	if e.row.Metadata.Verdict == models.ReviewVerdictChangesRequested {
		findings, err := s.reviewFindings(ctx, e)
		if err != nil {
			return err
		}
		purpose, detail, prompt = purposeRevise, executionapi.DetailRevising, revisePrompt(e, findings)
	}
	changed, err := changedSince(ctx, e.checkouts, slices.Clone(e.row.Metadata.Trees))
	if err != nil {
		return err
	}
	if changed != "" {
		prompt += "\n\nThese files changed after the runtime captured your last turn, for example during a review or by an interrupted turn: " + changed +
			". Inspect them and keep or undo each change deliberately. What you leave is captured as your work and reviewed again."
	}
	report, err := s.turn(ctx, e, &e.assignee, detail, purpose, prompt, "")
	if err != nil {
		return err
	}
	return s.handOff(ctx, e, report)
}

func (s *service) answer(ctx context.Context, e *execution) error {
	reviewed := slices.Clone(e.row.Metadata.Trees)
	prompt := respondPrompt + "\nIf answering changes files in your worktree, the change is reviewed again, and " + handoffRule(e)
	report, err := s.turn(ctx, e, &e.assignee, executionapi.DetailResponding, purposeRespond, prompt, "")
	if err != nil {
		s.withdrawIfChanged(e, reviewed)
		return err
	}
	if !s.withdrawIfChanged(e, reviewed) {
		return nil
	}
	return s.handOff(ctx, e, report)
}

func (s *service) withdrawIfChanged(e *execution, reviewed []string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if slices.Equal(reviewed, e.row.Metadata.Trees) {
		return false
	}
	withdraw(e)
	_ = s.persistLocked(e)
	return true
}

func withdraw(e *execution) {
	e.row.Metadata.Submitted, e.row.Metadata.Verdict, e.row.Metadata.ApprovedReview = false, "", ""
}
