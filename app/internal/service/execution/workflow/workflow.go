package workflow

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"

	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"

	workmodel "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
)

const (
	maxPatchPreview = 200 << 10
	captureTimeout  = 3 * time.Minute

	purposeImplement = "implement"
	purposeRevise    = "revise"
	purposeReview    = "review"
	purposeRespond   = "respond to Director"
)

// step is what the worker must do next.
type step int

const (
	stepImplement step = iota
	stepAnswerAssignee
	stepReview
	stepStopped
	stepDone
)

// execute drives an issue until its change is approved. The order is fixed:
// the assignee submits and hands off, the reviewer judges that exact
// snapshot, and requested changes return to the assignee.
func (s *Service) execute(ctx context.Context, e *execution) (resultErr error) {
	s.mu.Lock()
	prepared := e.prepared
	s.mu.Unlock()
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
	if e.request.WorkspacePolicy == workmodel.Current && len(e.view.Runs) == e.priorRuns {
		for _, checkout := range e.checkouts {
			if err := checkout.VerifyClean(ctx); err != nil {
				return fmt.Errorf("%w: %w", erp.IssueWorkspaceDirty, err)
			}
		}
	}
	if err := s.deliverQueued(ctx, e); err != nil {
		return err
	}
	s.mu.Lock()
	if e.restartRounds {
		e.restartRounds = false
		e.view.ReviewRounds = 0
	}
	s.mu.Unlock()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		next, err := s.next(e)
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
		switch {
		case next == stepAnswerAssignee:
			kind, name = "RESPONSE", "director.response"
		case next == stepReview:
			kind, name = "REVIEW", "review"
		case e.view.ReviewRounds > 0:
			kind, name = "REVISION", "revision"
		}
		span, parent := s.startStep(e, kind, name, map[string]string{"round": strconv.Itoa(e.view.ReviewRounds)})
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

// next decides the next step. Completion is published under the same lock that
// reads the pending comments, so a comment can never be lost between them.
func (s *Service) next(e *execution) (step, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e.view.Phase == workflowapi.PhaseStopping {
		return stepStopped, nil
	}
	if !e.submitted {
		return stepImplement, nil
	}
	if len(e.pending[runtimemodel.DutyAssignee]) > 0 {
		return stepAnswerAssignee, nil
	}
	if e.verdict != collmodel.VerdictApproved || len(e.pending[runtimemodel.DutyReviewer]) > 0 {
		return stepReview, nil
	}
	e.transition(workflowapi.PhaseInReview, "Waiting for the Director")
	s.recordLocked(e, "lifecycle", "Runtime", "Implementation and independent review complete; waiting for the Director")
	if err := s.persistLocked(e); err != nil {
		return stepDone, err
	}
	return stepDone, nil
}

// implement runs the assignee on the change, captures it and hands it off.
func (s *Service) implement(ctx context.Context, e *execution) error {
	s.mu.Lock()
	revising := e.verdict == collmodel.VerdictChangesRequested
	s.mu.Unlock()
	purpose, phase, prompt := purposeImplement, workflowapi.PhaseImplementing, implementPrompt(e)
	if revising {
		findings, err := s.reviewFindings(ctx, e)
		if err != nil {
			return err
		}
		purpose, phase, prompt = purposeRevise, workflowapi.PhaseRevising, revisePrompt(e, findings)
	}
	s.mu.Lock()
	trees := slices.Clone(e.trees)
	s.mu.Unlock()
	changed, err := changedSince(ctx, e.checkouts, trees)
	if err != nil {
		return err
	}
	if changed != "" {
		prompt += "\n\nThese files changed after the runtime captured your last turn, for example during a review or by an interrupted turn: " + changed +
			". Inspect them and keep or undo each change deliberately. What you leave is captured as your work and reviewed again."
	}
	report, err := s.turn(ctx, e, &e.assignee, phase, purpose, prompt, "")
	if err != nil {
		return err
	}
	return s.handOff(ctx, e, report)
}

// answer lets the assignee respond to the Director. A change to the code
// withdraws the approval and needs a new handoff.
func (s *Service) answer(ctx context.Context, e *execution) error {
	s.mu.Lock()
	reviewed := slices.Clone(e.trees)
	s.mu.Unlock()
	prompt := respondPrompt + "\nIf answering changes files in your worktree, the change is reviewed again, and " + handoffRule(e)
	report, err := s.turn(ctx, e, &e.assignee, workflowapi.PhaseResponding, purposeRespond, prompt, "")
	if err != nil {
		s.withdrawIfChanged(e, reviewed)
		return err
	}
	if !s.withdrawIfChanged(e, reviewed) {
		return nil
	}
	return s.handOff(ctx, e, report)
}

// withdrawIfChanged drops the handoff and approval when the captured content
// differs from what was handed off.
func (s *Service) withdrawIfChanged(e *execution, reviewed []string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if slices.Equal(reviewed, e.trees) {
		return false
	}
	e.submitted, e.verdict, e.view.ApprovedReview = false, "", ""
	s.recordLocked(e, "lifecycle", "Runtime", "Implementation changed; the previous review no longer applies")
	// A failed checkpoint cancels the worker before its next native launch.
	_ = s.persistLocked(e)
	return true
}

func (s *Service) progress(e *execution, phase workflowapi.Phase, detail string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e.view.Phase == workflowapi.PhaseStopping {
		return context.Canceled
	}
	e.transition(phase, detail)
	return s.persistLocked(e)
}
