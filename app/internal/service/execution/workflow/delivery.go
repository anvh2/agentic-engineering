package workflow

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	deliveryapi "github.com/anvh2/agentic-engineering/app/api/delivery"
	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	exemodels "github.com/anvh2/agentic-engineering/app/internal/service/execution/models"
)

const isolatedOnly = "Delivery needs isolated workspaces. This issue ran in the selected checkout, so only Keep isolated applies."

var deliveryPolicies = []models.DeliveryPolicy{
	models.DeliveryPolicyKeepIsolated,
	models.DeliveryPolicyExportPatches,
	models.DeliveryPolicyLocalCommits,
	models.DeliveryPolicyPullRequests,
}

func (s *service) handoffInput(ctx context.Context, issueID int64) (in exemodels.DeliveryHandoff, inPlace, accepted bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, err := s.executionLocked(ctx, issueID)
	if err != nil {
		return in, false, false, erp.IssueExecutionFailed
	}
	if e == nil {
		return in, false, false, erp.IssueNotFound
	}
	view := s.snapshot(e)
	in = exemodels.DeliveryHandoff{
		IssueID:       issueID,
		IssueKey:      view.IssueKey,
		Title:         view.Title,
		ProjectID:     view.ProjectID,
		AttemptID:     e.attempt.ID,
		AttemptNumber: view.Attempt,
		BaseBranch:    view.Metadata.Request.BaseBranch,
	}
	for _, r := range view.Repositories {
		if len(r.Checkout.Files) == 0 {
			continue
		}
		in.Repositories = append(in.Repositories, exemodels.DeliveryHandoffRepository{
			RepositoryID:   r.Checkout.RepositoryID,
			Name:           r.Name,
			Path:           r.Path,
			BaseCommit:     r.Checkout.Base,
			StartBranch:    r.Checkout.StartBranch,
			SnapshotCommit: r.Checkout.SnapshotCommit,
			PatchChecksum:  r.Checkout.PatchChecksum,
		})
	}
	inPlace = view.Metadata.Request.WorkspacePolicy == models.WorkspacePolicyCurrent
	if view.Phase == models.ExecutionPhaseAccepted {
		return in, inPlace, true, nil
	}
	if view.Phase != models.ExecutionPhaseInReview {
		return in, inPlace, false, erp.IssueNotInReview
	}
	return in, inPlace, false, nil
}

func (s *service) PreviewDelivery(ctx context.Context, issueID int64, policy models.DeliveryPolicy) (deliveryapi.PlanView, error) {
	var none deliveryapi.PlanView
	if s.deliveries == nil || !slices.Contains(deliveryPolicies, policy) {
		return none, erp.DeliveryInvalid
	}
	in, inPlace, accepted, err := s.handoffInput(ctx, issueID)
	if err != nil {
		return none, err
	}
	if accepted {
		return none, erp.IssueNotInReview
	}
	in.Policy = policy
	view, err := s.deliveries.Preview(ctx, in)
	if err != nil {
		return none, err
	}
	if inPlace && policy != models.DeliveryPolicyKeepIsolated {
		view.Blockers = append(view.Blockers, isolatedOnly)
	}
	return view, nil
}

func (s *service) AcceptWithDelivery(ctx context.Context, issueID int64, note string, choice executionapi.DeliveryChoice) (executionapi.Execution, error) {
	logger := s.log.WithName("Workflow.AcceptWithDelivery").WithValues("issue_id", issueID)
	var none executionapi.Execution
	if s.deliveries == nil {
		if choice.Policy == models.DeliveryPolicyKeepIsolated {
			return s.Accept(ctx, issueID, note)
		}
		return none, erp.DeliveryInvalid
	}
	if !slices.Contains(deliveryPolicies, choice.Policy) {
		return none, erp.DeliveryInvalid
	}
	in, inPlace, accepted, err := s.handoffInput(ctx, issueID)
	if errors.Is(err, erp.IssueNotFound) || errors.Is(err, erp.IssueNotInReview) {
		return s.Accept(ctx, issueID, note)
	}
	if err != nil {
		return none, err
	}
	if accepted {
		return s.Accept(ctx, issueID, note)
	}
	if inPlace && choice.Policy != models.DeliveryPolicyKeepIsolated {
		return none, errors.Join(erp.DeliveryInvalid, errors.New(isolatedOnly))
	}
	in.Policy, in.Note = choice.Policy, strings.TrimSpace(note)
	in.PlanRevision, in.RemoteAuthorized = choice.PlanRevision, choice.RemoteAuthorized
	if err := s.deliveries.Prepare(ctx, in); err != nil {
		return none, err
	}
	result, err := s.Accept(ctx, issueID, note)
	if result.Phase != models.ExecutionPhaseAccepted {
		return result, err
	}
	if resumeErr := s.deliveries.Resume(context.WithoutCancel(ctx), in.AttemptID); resumeErr != nil {
		logger.Error(resumeErr, "Deliveries.Resume", "attempt_id", in.AttemptID)
	}
	return result, err
}

// retireDelivered removes an accepted attempt's isolated worktrees once its
// change has been delivered as commits, patches or pull requests. They sit
// inside each repository folder, where the Owner's own test runners (Jest,
// Vitest) would otherwise pick up the leftover copies. The reviewed snapshot
// stays in Git through its evidence ref, and a worktree that holds anything
// beyond it is kept and named in the Execution Log.
func (s *service) retireDelivered(issueID, attemptID int64, policy models.DeliveryPolicy) {
	if policy == models.DeliveryPolicyKeepIsolated {
		return
	}
	logger := s.log.WithName("Workflow.retireDelivered").WithValues("issue_id", issueID, "attempt_id", attemptID)
	ctx, cancel := context.WithTimeout(s.ctx, 30*time.Second)
	defer cancel()
	s.worktreeMu.Lock()
	defer s.worktreeMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	e, err := s.executionLocked(ctx, issueID)
	if err != nil || e == nil || e.running || e.attempt.ID != attemptID || e.row.Phase != models.ExecutionPhaseAccepted ||
		e.row.Metadata.Request.WorkspacePolicy == models.WorkspacePolicyCurrent {
		return
	}
	retired := false
	for i, checkout := range e.checkouts {
		if i >= len(e.row.Metadata.Repositories) || checkout.Dir == checkout.Repository.Path {
			continue
		}
		if err := workspace.Retire(ctx, checkout, e.row.Metadata.Repositories[i].SnapshotCommit); err != nil {
			logger.Error(err, "workspace.Retire", "repository", checkout.Repository.Name)
			s.notice(ctx, e, "kept-worktree", "Kept the worktree "+checkout.Dir+" after delivery because it holds changes that were not delivered")
			continue
		}
		e.row.Metadata.Repositories[i].Dir, e.row.Metadata.Repositories[i].GitDir = "", ""
		retired = true
	}
	if !retired {
		return
	}
	e.checkouts = s.checkouts(e)
	if err := s.persistLocked(e); err != nil {
		logger.Error(err, "persist")
		return
	}
	s.notice(ctx, e, "retired-worktrees", "Removed the issue worktrees after delivery; the reviewed change stays in Git")
}
