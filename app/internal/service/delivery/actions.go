package delivery

import (
	"context"
	"errors"

	api "github.com/anvh2/agentic-engineering/app/api/delivery"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func retryable(r models.DeliveryRepository) bool {
	stopped := r.Status == models.DeliveryRepositoryStatusFailed || r.Status == models.DeliveryRepositoryStatusBlocked
	return stopped && r.Metadata.Recovery != nil && r.Metadata.Recovery.Class == models.RecoveryClassRetryable
}

func (s *service) Retry(ctx context.Context, issueID, repositoryID, version int64) error {
	logger := s.log.WithName("Delivery.Retry").WithValues("issue_id", issueID, "repository_id", repositoryID)
	unlock := s.lockRepository(repositoryID)
	defer unlock()
	delivery, err := s.store.IssueDelivery(ctx, issueID, 0)
	if errors.Is(err, store.ErrMissing) {
		return erp.DeliveryNotFound
	}
	if err != nil {
		logger.Error(err, "Store.IssueDelivery")
		return erp.Internal
	}
	var target *models.DeliveryRepository
	for i := range delivery.Repositories {
		if delivery.Repositories[i].ID == repositoryID {
			target = &delivery.Repositories[i]
		}
	}
	if target == nil {
		return erp.DeliveryNotFound
	}
	if !retryable(*target) || target.Version != version {
		return erp.DeliveryRetryRefused
	}
	change := api.Change{
		ID:              target.ID,
		From:            target.Status,
		To:              models.DeliveryRepositoryStatusPending,
		ExpectedVersion: &version,
		Recovery:        recovered(),
		Event: &models.DeliveryEvent{
			Kind:    models.DeliveryEventKindRetryRequested,
			Actor:   models.ActorHuman,
			Summary: "Retrying the reviewed delivery of " + target.Path + ". No agent is started.",
		},
	}
	_, err = s.store.ChangeRepository(ctx, change)
	if errors.Is(err, store.ErrStale) {
		return erp.DeliveryRetryRefused
	}
	if err != nil {
		logger.Error(err, "Store.ChangeRepository")
		return erp.Internal
	}
	s.notify(issueID)
	s.kick(delivery.ID)
	return nil
}

func (s *service) Resume(ctx context.Context, attemptID int64) error {
	logger := s.log.WithName("Delivery.Resume").WithValues("attempt_id", attemptID)
	delivery, err := s.store.AttemptDelivery(ctx, attemptID)
	if errors.Is(err, store.ErrMissing) {
		return erp.DeliveryNotFound
	}
	if err != nil {
		logger.Error(err, "Store.AttemptDelivery")
		return erp.Internal
	}
	s.notify(delivery.IssueID)
	s.kick(delivery.ID)
	return nil
}
