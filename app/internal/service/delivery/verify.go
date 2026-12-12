package delivery

import (
	"context"
	"fmt"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/remote"
	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"
)

// gatesPassed reports whether every dependency gate of a repository holds.
// A gate that does not apply under the policy never blocks.
func gatesPassed(r delivery.RepositoryDelivery) bool {
	for _, gate := range r.Gates {
		if gate.Status != delivery.GatePassed && gate.Status != delivery.GateNotRequired {
			return false
		}
	}
	return true
}

// evidenceChanged reports whether the provider's answer differs from what is stored.
func evidenceChanged(r delivery.RepositoryDelivery, status remote.Status) bool {
	return r.PullRequest.Head != status.Head || r.CI != status.CI || r.Approvals != status.Approvals || r.Protection != status.Protection
}

// mismatch explains why a pull request is not the delivery the Director
// reviewed: it holds another commit or targets another branch. Nil means it is.
func mismatch(r delivery.RepositoryDelivery, pr remote.PullRequest) *delivery.Recovery {
	merged := pr.State == remote.Merged
	switch {
	case pr.Head != r.DeliveryCommit && merged:
		return &delivery.Recovery{
			Class:      delivery.RecoveryReviewRequired,
			Reason:     fmt.Sprintf("Pull request #%d was merged at %s, not at the reviewed commit %s.", r.PullRequest.Number, shortID(pr.Head), shortID(r.DeliveryCommit)),
			NextAction: "The merged content was not reviewed. Inspect what was merged, then run the issue again so it is reviewed.",
		}
	case pr.Head != r.DeliveryCommit:
		return &delivery.Recovery{
			Class:      delivery.RecoveryReviewRequired,
			Reason:     fmt.Sprintf("The pull request head changed to %s after review. The reviewed commit is %s.", shortID(pr.Head), shortID(r.DeliveryCommit)),
			NextAction: "The content changed after review. Run the issue again so it is reviewed.",
		}
	case pr.BaseBranch != r.TargetBranch && merged:
		return &delivery.Recovery{
			Class:      delivery.RecoveryReviewRequired,
			Reason:     fmt.Sprintf("Pull request #%d was merged into %q, not into the approved branch %q.", r.PullRequest.Number, pr.BaseBranch, r.TargetBranch),
			NextAction: "Run the issue again to deliver it to the approved branch.",
		}
	case pr.BaseBranch != r.TargetBranch:
		return &delivery.Recovery{
			Class:      delivery.RecoveryRetryable,
			Reason:     fmt.Sprintf("Pull request #%d now targets %q, not the approved branch %q.", r.PullRequest.Number, pr.BaseBranch, r.TargetBranch),
			NextAction: "Change the pull request back to the approved branch, then retry.",
		}
	}
	return nil
}

// verify reads CI, approvals and branch protection for the pull request's
// exact head and decides whether the repository may be merged. A provider
// outage is not a delivery failure: the repository goes back to waiting and
// is read again later. Content that no longer is the reviewed content blocks
// the repository for good, because only a new review can clear it.
func (s *Service) verify(ctx context.Context, g delivery.Group, r delivery.RepositoryDelivery) (stepResult, error) {
	logger := s.log.WithName("Service.verify").WithValues("repository", r.Path)
	if !s.due(r) {
		return stepResult{}, nil
	}
	previous := r.Status
	if previous != delivery.Verifying {
		var err error
		if r, err = s.move(ctx, g, r, delivery.Verifying, delivery.Fields{}, delivery.Event{}); err != nil {
			return stepResult{}, err
		}
	}
	_, repository, err := s.repositoryOf(ctx, r)
	if err != nil {
		return s.block(ctx, g, r, delivery.RecoveryRetryable, "The repository has no usable GitHub remote: "+sanitize(err), "Configure a GitHub remote for the target branch, then retry.")
	}
	status, err := s.provider.Status(ctx, repository, r.PullRequest.Number)
	if err != nil {
		logger.Error(err, "Provider.Status", "pullRequest", r.PullRequest.Number)
		// The provider was unreachable. Wait and read again; nothing failed.
		_, err = s.move(ctx, g, r, delivery.PROpen, delivery.Fields{NextCheckAt: s.nextCheck(s.interval)}, delivery.Event{})
		return stepResult{moved: true}, err
	}
	evidence := delivery.Fields{
		PullRequest: &delivery.PullRequestRecord{Number: r.PullRequest.Number, URL: r.PullRequest.URL, Head: status.Head},
		CI:          pointer(status.CI),
		Approvals:   pointer(status.Approvals),
		Protection:  pointer(status.Protection),
		NextCheckAt: s.nextCheck(s.interval),
	}
	foreign := mismatch(r, status.PullRequest)
	switch {
	case status.State == remote.Closed:
		return s.block(ctx, g, r, delivery.RecoveryReviewRequired, fmt.Sprintf("Pull request #%d was closed without merging.", r.PullRequest.Number), "Open a new delivery from a new review.")
	case foreign != nil:
		return s.block(ctx, g, r, foreign.Class, foreign.Reason, foreign.NextAction)
	case status.State == remote.Merged:
		evidence.MergedCommit = pointer(status.MergeCommit)
		evidence.Recovery = &delivery.Recovery{Class: delivery.RecoveryNone}
		_, err := s.move(ctx, g, r, delivery.Completed, evidence, delivery.Event{
			Kind:    "MERGED",
			Actor:   delivery.ActorProvider,
			Summary: fmt.Sprintf("Pull request #%d was merged.", r.PullRequest.Number),
		})
		return stepResult{moved: true}, err
	case status.CI == remote.CIFailed:
		return s.blockWithEvidence(ctx, g, r, evidence, "The checks failed for the exact pull request head.", "Fix or re-run the failing checks. A new commit needs a new review. Then retry.")
	case status.Approvals == remote.ChangesRequested:
		return s.blockWithEvidence(ctx, g, r, evidence, "Changes were requested on the pull request.", "Resolve the requested changes. A new commit needs a new review. Then retry.")
	case status.Protection == remote.Blocked:
		return s.blockWithEvidence(ctx, g, r, evidence, "Branch protection blocks the merge: "+status.Detail, "Resolve the protection requirement, then retry.")
	}
	if status.CI == remote.CIPassed && status.Approvals == remote.Satisfied && status.Protection == remote.Satisfied && gatesPassed(r) {
		event := delivery.Event{}
		if previous != delivery.ReadyToMerge {
			event = delivery.Event{
				Kind:    "READY_TO_MERGE",
				Actor:   delivery.ActorProvider,
				Summary: fmt.Sprintf("Pull request #%d passed every check for its exact head %s. Merging needs your authorization.", r.PullRequest.Number, shortID(status.Head)),
			}
		}
		_, err := s.move(ctx, g, r, delivery.ReadyToMerge, evidence, event)
		return stepResult{moved: previous != delivery.ReadyToMerge}, err
	}
	event := delivery.Event{}
	if evidenceChanged(r, status) {
		event = delivery.Event{
			Kind:    "CHECKED",
			Actor:   delivery.ActorProvider,
			Summary: fmt.Sprintf("Pull request #%d: checks %s, approvals %s, protection %s.", r.PullRequest.Number, status.CI, status.Approvals, status.Protection),
		}
	}
	_, err = s.move(ctx, g, r, delivery.PROpen, evidence, event)
	return stepResult{moved: previous != delivery.PROpen || event.Kind != ""}, err
}

// blockWithEvidence blocks a repository and keeps the evidence that blocked it.
func (s *Service) blockWithEvidence(ctx context.Context, g delivery.Group, r delivery.RepositoryDelivery, evidence delivery.Fields, reason, next string) (stepResult, error) {
	if err := ctx.Err(); err != nil {
		return stepResult{}, err
	}
	evidence.Recovery = &delivery.Recovery{Class: delivery.RecoveryRetryable, Reason: reason, NextAction: next}
	evidence.MergeAuthorizedHead = pointer("")
	evidence.NextCheckAt = pointer(time.Time{})
	_, err := s.move(ctx, g, r, delivery.Blocked, evidence, delivery.Event{Kind: "BLOCKED", Actor: delivery.ActorProvider, Summary: reason})
	return stepResult{moved: true}, err
}

type mergeIntent struct {
	Head string `json:"head"`
}

// merge carries out an authorized merge, and also resumes one that a restart
// interrupted. It merges only the head the Director authorized, which must
// still be the reviewed commit, and it lets the provider enforce that match.
func (s *Service) merge(ctx context.Context, g delivery.Group, r delivery.RepositoryDelivery) (stepResult, error) {
	logger := s.log.WithName("Service.merge").WithValues("repository", r.Path)
	authorized := r.MergeAuthorizedHead
	if authorized == "" || g.RemoteAuthorization != delivery.RemotePushAndDraftPR || authorized != r.DeliveryCommit {
		return s.fail(ctx, g, r, delivery.RecoveryRetryable, "The merge is not authorized for the reviewed head.", "Authorize the merge of the exact pull request head again.")
	}
	_, repository, err := s.repositoryOf(ctx, r)
	if err != nil {
		return s.fail(ctx, g, r, delivery.RecoveryRetryable, "The repository has no usable GitHub remote: "+sanitize(err), "Configure a GitHub remote for the target branch, then retry.")
	}
	if _, err := s.begin(ctx, r, delivery.Merge, mergeIntent{Head: authorized}); err != nil {
		return stepResult{}, err
	}
	status, err := s.provider.Status(ctx, repository, r.PullRequest.Number)
	if err != nil {
		logger.Error(err, "Provider.Status")
		return s.failOperation(ctx, g, r, delivery.Merge, err)
	}
	// The authorized head is the reviewed commit, checked above.
	if foreign := mismatch(r, status.PullRequest); foreign != nil {
		return s.refuseOperation(ctx, g, r, delivery.Merge, *foreign)
	}
	if status.State == remote.Merged {
		return s.mergeDone(ctx, g, r, status.MergeCommit)
	}
	if status.State != remote.Open {
		return s.failOperation(ctx, g, r, delivery.Merge, fmt.Errorf("the pull request is %s at head %s, not open at the authorized head %s", status.State, shortID(status.Head), shortID(authorized)))
	}
	if status.CI != remote.CIPassed || status.Approvals != remote.Satisfied || !gatesPassed(r) {
		return s.failOperation(ctx, g, r, delivery.Merge, fmt.Errorf("the checks %s, approvals %s or dependency gates no longer allow the merge", status.CI, status.Approvals))
	}
	if status.Draft {
		if err := s.provider.MarkReady(ctx, repository, r.PullRequest.Number); err != nil {
			logger.Error(err, "Provider.MarkReady")
			return s.failOperation(ctx, g, r, delivery.Merge, err)
		}
		if status, err = s.provider.Status(ctx, repository, r.PullRequest.Number); err != nil {
			logger.Error(err, "Provider.Status")
			return s.failOperation(ctx, g, r, delivery.Merge, err)
		}
		if foreign := mismatch(r, status.PullRequest); foreign != nil {
			return s.refuseOperation(ctx, g, r, delivery.Merge, *foreign)
		}
		if status.Protection != remote.Satisfied {
			return s.failOperation(ctx, g, r, delivery.Merge, fmt.Errorf("the pull request cannot be merged once ready: protection %s", status.Protection))
		}
	}
	merged, err := s.provider.Merge(ctx, repository, r.PullRequest.Number, authorized)
	if err != nil {
		logger.Error(err, "Provider.Merge")
		return s.failOperation(ctx, g, r, delivery.Merge, err)
	}
	// The target branch can change between the check above and the merge.
	if foreign := mismatch(r, merged); foreign != nil {
		return s.refuseOperation(ctx, g, r, delivery.Merge, *foreign)
	}
	return s.mergeDone(ctx, g, r, merged.MergeCommit)
}

func (s *Service) mergeDone(ctx context.Context, g delivery.Group, r delivery.RepositoryDelivery, commit string) (stepResult, error) {
	if err := s.finish(ctx, r, delivery.Merge, commitResult{Commit: commit}); err != nil {
		return stepResult{}, err
	}
	set := delivery.Fields{
		MergedCommit: pointer(commit),
		Recovery:     &delivery.Recovery{Class: delivery.RecoveryNone},
	}
	_, err := s.move(ctx, g, r, delivery.Completed, set, delivery.Event{
		Kind:    "MERGED",
		Actor:   delivery.ActorRuntime,
		Summary: fmt.Sprintf("Merged pull request #%d at the authorized head %s.", r.PullRequest.Number, shortID(r.MergeAuthorizedHead)),
	})
	return stepResult{moved: true}, err
}
