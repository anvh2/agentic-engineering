package workflow

import (
	"context"
	"slices"

	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	workmodel "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
)

// assessDelivery checks every changed repository against the Director's
// checkout. A failed check leaves that repository's delivery unknown: it informs
// the Director and gates nothing.
func (s *Service) assessDelivery(ctx context.Context, e *execution) []workspace.Delivery {
	logger := s.log.WithName("Service.assessDelivery")
	s.mu.Lock()
	policy := e.request.WorkspacePolicy
	repositories := slices.Clone(e.view.Repositories)
	s.mu.Unlock()
	out := make([]workspace.Delivery, len(repositories))
	for i, repository := range repositories {
		if len(repository.Files) == 0 {
			continue
		}
		if policy == workmodel.Current {
			out[i] = workspace.DeliveryInPlace
			continue
		}
		delivery, err := workspace.CheckDelivery(ctx, repository.Path, repository.SnapshotCommit, repository.Files)
		if err != nil {
			logger.Error(err, "workspace.CheckDelivery", "repository", repository.ID)
			continue
		}
		out[i] = delivery
	}
	return out
}

// recordDelivery stores an assessment. Service.mu is held.
func (e *execution) recordDelivery(deliveries []workspace.Delivery) {
	for i := range e.view.Repositories {
		if i < len(deliveries) {
			e.view.Repositories[i].Delivery = deliveries[i]
		}
	}
}
