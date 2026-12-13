package delivery

import (
	"context"
	"errors"
	"strconv"

	deliveryapi "github.com/anvh2/agentic-engineering/app/internal/service/delivery/api"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// current loads the issue's latest delivery group and one of its repositories.
func (s *Service) current(ctx context.Context, issueUID, path string) (deliveryapi.Group, deliveryapi.RepositoryDelivery, error) {
	logger := s.log.WithName("Service.current").WithValues("issue", issueUID)
	if s.isHeld(issueUID) {
		return deliveryapi.Group{}, deliveryapi.RepositoryDelivery{}, erp.IssueRecordUnreadable
	}
	group, err := s.store.IssueDelivery(ctx, issueUID, 0)
	if errors.Is(err, store.ErrMissing) {
		return deliveryapi.Group{}, deliveryapi.RepositoryDelivery{}, erp.DeliveryNotFound
	}
	if err != nil {
		logger.Error(err, "Store.IssueDelivery")
		return deliveryapi.Group{}, deliveryapi.RepositoryDelivery{}, err
	}
	repository, ok := group.Repository(path)
	if !ok {
		return deliveryapi.Group{}, deliveryapi.RepositoryDelivery{}, erp.DeliveryNotFound
	}
	return group, repository, nil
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
	change := store.Change{
		UID:                      repository.UID,
		From:                     repository.Status,
		To:                       delivery.Pending,
		ExpectedRecoveryRevision: &expected,
		Set:                      store.Fields{Recovery: &deliveryapi.Recovery{Class: delivery.RecoveryNone}},
		Event: deliveryapi.Event{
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
