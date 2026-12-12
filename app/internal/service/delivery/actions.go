package delivery

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/anvh2/agentic-engineering/app/internal/external/remote"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// current loads the issue's latest delivery group and one of its repositories.
func (s *Service) current(ctx context.Context, issueUID, path string) (delivery.Group, delivery.RepositoryDelivery, error) {
	logger := s.log.WithName("Service.current").WithValues("issue", issueUID)
	if s.isHeld(issueUID) {
		return delivery.Group{}, delivery.RepositoryDelivery{}, erp.IssueRecordUnreadable
	}
	group, err := s.store.IssueDelivery(ctx, issueUID, 0)
	if errors.Is(err, store.ErrMissing) {
		return delivery.Group{}, delivery.RepositoryDelivery{}, erp.DeliveryNotFound
	}
	if err != nil {
		logger.Error(err, "Store.IssueDelivery")
		return delivery.Group{}, delivery.RepositoryDelivery{}, err
	}
	repository, ok := group.Repository(path)
	if !ok {
		return delivery.Group{}, delivery.RepositoryDelivery{}, erp.DeliveryNotFound
	}
	return group, repository, nil
}

// Merge authorizes and runs the merge of one repository's pull request. The
// Director names the exact head they reviewed. It is refused unless that is
// the head the provider reports now, the reviewed delivery commit, and every
// check, approval, protection rule and dependency gate holds for it. The
// authorization covers that head only: it is cleared by any failure.
func (s *Service) Merge(ctx context.Context, issueUID, path, head string) error {
	logger := s.log.WithName("Service.Merge").WithValues("issue", issueUID, "repository", path)
	group, repository, err := s.current(ctx, issueUID, path)
	if err != nil {
		return err
	}
	unlock := s.lockRepository(repository.UID)
	defer unlock()
	// Reload under the lock: the poller may have moved the repository.
	if group, repository, err = s.current(ctx, issueUID, path); err != nil {
		return err
	}
	if group.RemoteAuthorization != delivery.RemotePushAndDraftPR {
		return erp.DeliveryNotAuthorized
	}
	if repository.Status != delivery.ReadyToMerge || head == "" || head != repository.PullRequest.Head || head != repository.DeliveryCommit {
		return erp.DeliveryNotMergeable
	}
	_, provider, err := s.repositoryOf(ctx, repository)
	if err != nil {
		return erp.DeliveryFailed
	}
	status, err := s.provider.Status(ctx, provider, repository.PullRequest.Number)
	if err != nil {
		logger.Error(err, "Provider.Status", "pullRequest", repository.PullRequest.Number)
		return erp.DeliveryFailed
	}
	if status.State != remote.Open || mismatch(repository, status.PullRequest) != nil || status.CI != remote.CIPassed || status.Approvals != remote.Satisfied || status.Protection != remote.Satisfied || !gatesPassed(repository) {
		logger.Info("the merge was refused", "ci", status.CI, "approvals", status.Approvals, "protection", status.Protection, "head", shortID(status.Head))
		return erp.DeliveryNotMergeable
	}
	set := delivery.Fields{MergeAuthorizedHead: pointer(head), NextCheckAt: pointer(s.now())}
	authorizedEvent := delivery.Event{
		Kind:    "MERGE_AUTHORIZED",
		Actor:   delivery.ActorDirector,
		Summary: fmt.Sprintf("Authorized the merge of pull request #%d at its exact head %s.", repository.PullRequest.Number, shortID(head)),
	}
	merging, err := s.move(ctx, group, repository, delivery.Merging, set, authorizedEvent)
	if err != nil {
		return err
	}
	if _, err := s.merge(ctx, group, merging); err != nil {
		return err
	}
	// Downstream repositories wait on this one's merge.
	s.Kick(group.UID)
	after, err := s.store.DeliveryGroup(ctx, group.UID)
	if err != nil {
		logger.Error(err, "Store.DeliveryGroup")
		return err
	}
	if merged, ok := after.RepositoryByUID(repository.UID); !ok || merged.Status != delivery.Completed {
		return erp.DeliveryFailed
	}
	return nil
}

// Retry returns a failed or blocked repository to delivery. It names the
// recovery revision the Director reviewed: a newer failure needs a new look.
// It repeats the delivery of the same reviewed snapshot and never runs an agent.
func (s *Service) Retry(ctx context.Context, issueUID, path, revision string) error {
	logger := s.log.WithName("Service.Retry").WithValues("issue", issueUID, "repository", path)
	expected, err := strconv.Atoi(revision)
	if err != nil {
		return erp.DeliveryInvalid
	}
	group, repository, err := s.current(ctx, issueUID, path)
	if err != nil {
		return err
	}
	unlock := s.lockRepository(repository.UID)
	defer unlock()
	if group, repository, err = s.current(ctx, issueUID, path); err != nil {
		return err
	}
	if (repository.Status != delivery.Failed && repository.Status != delivery.Blocked) || !repository.Recovery.RetryAllowed() || repository.Recovery.Revision != expected {
		return erp.DeliveryRetryRefused
	}
	change := delivery.Change{
		UID:                      repository.UID,
		From:                     repository.Status,
		To:                       delivery.Pending,
		ExpectedRecoveryRevision: &expected,
		Set: delivery.Fields{
			Recovery:            &delivery.Recovery{Class: delivery.RecoveryNone},
			MergeAuthorizedHead: pointer(""),
		},
		Event: delivery.Event{
			Kind:    "RETRY_REQUESTED",
			Actor:   delivery.ActorDirector,
			Summary: "Retrying the reviewed delivery of " + repository.Path + ". No agent is started.",
		},
	}
	if _, err := s.store.ChangeRepository(ctx, change); errors.Is(err, store.ErrStale) {
		return erp.DeliveryRetryRefused
	} else if err != nil {
		logger.Error(err, "Store.ChangeRepository")
		return err
	}
	s.notify(group.IssueUID)
	s.Kick(group.UID)
	return nil
}

// Refresh reads the providers and registries again now, instead of at the next
// scheduled check, and settles whatever that unblocks.
func (s *Service) Refresh(ctx context.Context, issueUID string) error {
	logger := s.log.WithName("Service.Refresh").WithValues("issue", issueUID)
	if s.isHeld(issueUID) {
		return erp.IssueRecordUnreadable
	}
	group, err := s.store.IssueDelivery(ctx, issueUID, 0)
	if errors.Is(err, store.ErrMissing) {
		return erp.DeliveryNotFound
	}
	if err != nil {
		logger.Error(err, "Store.IssueDelivery")
		return err
	}
	for _, repository := range group.Repositories {
		if repository.Status != delivery.PROpen && repository.Status != delivery.ReadyToMerge {
			continue
		}
		unlock := s.lockRepository(repository.UID)
		_, err := s.move(ctx, group, repository, repository.Status, delivery.Fields{NextCheckAt: pointer(s.now())}, delivery.Event{})
		unlock()
		if err != nil {
			return err
		}
	}
	return s.pass(ctx, group.UID, true)
}

// Resume starts the delivery of an issue's latest group in the background. It
// is what acceptance calls once the attempt is recorded as accepted.
func (s *Service) Resume(ctx context.Context, issueUID string) error {
	logger := s.log.WithName("Service.Resume").WithValues("issue", issueUID)
	group, err := s.store.IssueDelivery(ctx, issueUID, 0)
	if errors.Is(err, store.ErrMissing) {
		return erp.DeliveryNotFound
	}
	if err != nil {
		logger.Error(err, "Store.IssueDelivery")
		return err
	}
	s.notify(issueUID)
	s.Kick(group.UID)
	return nil
}
