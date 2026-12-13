package delivery

import (
	"context"
	"errors"
	"path/filepath"

	api "github.com/anvh2/agentic-engineering/app/api/delivery"
	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func repositoryState(r models.DeliveryRepository, project projectapi.Project) api.RepositoryState {
	state := api.RepositoryState{DeliveryRepository: r, Name: filepath.Base(r.Path), RetryAllowed: retryable(r)}
	for _, linked := range project.Repositories {
		if linked.ID == r.RepositoryID {
			state.Name = linked.Name
		}
	}
	if result, ok := succeeded(r, models.DeliveryOperationKindCommit); ok {
		state.Commit = result.Commit
	}
	if result, ok := succeeded(r, models.DeliveryOperationKindExportPatch); ok {
		state.PatchPath = result.Path
	}
	if result, ok := succeeded(r, models.DeliveryOperationKindCreatePullRequest); ok {
		state.PullRequestURL, state.PullRequestHead = result.URL, result.Head
	}
	return state
}

func deliveryView(d api.Delivery, project projectapi.Project, events []api.Event) api.View {
	view := api.View{
		Delivery:      d.Delivery,
		IssueID:       d.IssueID,
		ProjectID:     d.ProjectID,
		AttemptNumber: d.AttemptNumber,
		Repositories:  make([]api.RepositoryState, 0, len(d.Repositories)),
		Events:        append([]api.Event{}, events...),
	}
	for _, repository := range d.Repositories {
		view.Repositories = append(view.Repositories, repositoryState(repository, project))
	}
	return view
}

func (s *service) views(ctx context.Context, projectID int64, deliveries []api.Delivery, events int) ([]api.View, error) {
	logger := s.log.WithName("Delivery.views").WithValues("project_id", projectID)
	views := []api.View{}
	project, err := s.store.Project(ctx, projectID)
	if errors.Is(err, store.ErrMissing) {
		return nil, erp.NotFound
	}
	if err != nil {
		logger.Error(err, "Store.Project")
		return nil, erp.Internal
	}
	if len(deliveries) == 0 {
		return views, nil
	}
	for _, delivery := range deliveries {
		if delivery.ProjectID != projectID {
			continue
		}
		var recorded []api.Event
		if events > 0 {
			if recorded, err = s.store.DeliveryEvents(ctx, delivery.ID, events); err != nil {
				logger.Error(err, "Store.DeliveryEvents", "delivery_id", delivery.ID)
				return nil, erp.Internal
			}
		}
		views = append(views, deliveryView(delivery, project, recorded))
	}
	return views, nil
}

func (s *service) Current(ctx context.Context, projectID, issueID int64) (api.View, bool, error) {
	logger := s.log.WithName("Delivery.Current").WithValues("issue_id", issueID)
	delivery, err := s.store.IssueDelivery(ctx, issueID, 0)
	if errors.Is(err, store.ErrMissing) {
		return api.View{}, false, nil
	}
	if err != nil {
		logger.Error(err, "Store.IssueDelivery")
		return api.View{}, false, erp.Internal
	}
	views, err := s.views(ctx, projectID, []api.Delivery{delivery}, eventWindow)
	if err != nil || len(views) == 0 {
		return api.View{}, false, err
	}
	return views[0], true, nil
}

func (s *service) History(ctx context.Context, projectID, issueID int64, beforeAttempt, limit int) ([]api.View, error) {
	logger := s.log.WithName("Delivery.History").WithValues("issue_id", issueID)
	if limit <= 0 || limit > maxHistory {
		limit = maxHistory
	}
	if beforeAttempt == 0 {
		latest, err := s.store.IssueDelivery(ctx, issueID, 0)
		if errors.Is(err, store.ErrMissing) {
			return []api.View{}, nil
		}
		if err != nil {
			logger.Error(err, "Store.IssueDelivery")
			return nil, erp.Internal
		}
		beforeAttempt = latest.AttemptNumber
	}
	deliveries, err := s.store.IssueDeliveries(ctx, issueID, beforeAttempt, limit)
	if err != nil {
		logger.Error(err, "Store.IssueDeliveries")
		return nil, erp.Internal
	}
	return s.views(ctx, projectID, deliveries, historyEvent)
}

func (s *service) Project(ctx context.Context, projectID int64) ([]api.View, error) {
	deliveries, err := s.store.ProjectDeliveries(ctx, projectID)
	if err != nil {
		s.log.WithName("Delivery.Project").Error(err, "Store.ProjectDeliveries", "project_id", projectID)
		return nil, erp.Internal
	}
	return s.views(ctx, projectID, deliveries, 0)
}
