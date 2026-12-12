package delivery

import (
	"context"
	"errors"

	deliveryapi "github.com/anvh2/agentic-engineering/app/internal/service/delivery/api"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

const maxHistory = 20

// Current returns the issue's latest delivery, or false when it has none or
// the issue belongs to another project. A delivery keeps its own events,
// newest last, bounded.
func (s *Service) Current(ctx context.Context, projectID, issueUID string) (deliveryapi.GroupView, bool, error) {
	logger := s.log.WithName("Service.Current").WithValues("issue", issueUID)
	group, err := s.store.IssueDelivery(ctx, issueUID, 0)
	if errors.Is(err, store.ErrMissing) {
		return deliveryapi.GroupView{}, false, nil
	}
	if err != nil {
		logger.Error(err, "Store.IssueDelivery")
		return deliveryapi.GroupView{}, false, err
	}
	if group.ProjectID != projectID {
		return deliveryapi.GroupView{}, false, nil
	}
	events, err := s.store.DeliveryEvents(ctx, group.UID, eventWindow)
	if err != nil {
		logger.Error(err, "Store.DeliveryEvents")
		return deliveryapi.GroupView{}, false, err
	}
	return groupView(group, events), true, nil
}

// History returns the deliveries of earlier attempts, newest first and read
// only. Passing the lowest attempt already shown continues the listing; zero
// starts below the current attempt. The page is bounded.
func (s *Service) History(ctx context.Context, projectID, issueUID string, beforeAttempt, limit int) ([]deliveryapi.GroupView, error) {
	logger := s.log.WithName("Service.History").WithValues("issue", issueUID)
	if limit <= 0 || limit > maxHistory {
		limit = maxHistory
	}
	if beforeAttempt == 0 {
		latest, err := s.store.IssueDelivery(ctx, issueUID, 0)
		if errors.Is(err, store.ErrMissing) {
			return []deliveryapi.GroupView{}, nil
		}
		if err != nil {
			logger.Error(err, "Store.IssueDelivery")
			return nil, err
		}
		if latest.ProjectID != projectID {
			return []deliveryapi.GroupView{}, nil
		}
		beforeAttempt = latest.Attempt
	}
	groups, err := s.store.IssueDeliveries(ctx, issueUID, beforeAttempt, limit)
	if err != nil {
		logger.Error(err, "Store.IssueDeliveries")
		return nil, err
	}
	views := make([]deliveryapi.GroupView, 0, len(groups))
	for _, group := range groups {
		if group.ProjectID != projectID {
			continue
		}
		events, err := s.store.DeliveryEvents(ctx, group.UID, historyEvent)
		if err != nil {
			logger.Error(err, "Store.DeliveryEvents", "group", group.UID)
			return nil, err
		}
		views = append(views, groupView(group, events))
	}
	return views, nil
}

// Project returns the latest delivery of each issue of a project, without
// events, for the Working board's delivery indicators.
func (s *Service) Project(ctx context.Context, projectID string) ([]deliveryapi.GroupView, error) {
	logger := s.log.WithName("Service.Project").WithValues("project", projectID)
	groups, err := s.store.ProjectDeliveries(ctx, projectID)
	if err != nil {
		logger.Error(err, "Store.ProjectDeliveries")
		return nil, err
	}
	views := make([]deliveryapi.GroupView, 0, len(groups))
	for _, group := range groups {
		views = append(views, groupView(group, nil))
	}
	return views, nil
}
