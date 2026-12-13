package desktop

import (
	"context"

	deliveryapi "github.com/anvh2/agentic-engineering/app/internal/service/delivery/api"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow"
)

type DeliveryService interface {
	Current(ctx context.Context, projectID, issueUID string) (deliveryapi.GroupView, bool, error)
	History(ctx context.Context, projectID, issueUID string, beforeAttempt, limit int) ([]deliveryapi.GroupView, error)
	Project(ctx context.Context, projectID string) ([]deliveryapi.GroupView, error)
	Retry(ctx context.Context, issueUID, path, revision string) error
}

type DeliveryRuntime struct {
	session *Session
	ready   func() (DeliveryService, error)
}

func NewDeliveryRuntime(session *Session, ready func() (DeliveryService, error)) *DeliveryRuntime {
	return &DeliveryRuntime{session: session, ready: ready}
}

func (r *DeliveryRuntime) current() (DeliveryService, context.Context, error) {
	ctx, err := r.session.get()
	if err != nil {
		return nil, nil, err
	}
	service, err := r.ready()
	return service, ctx, err
}

func (r *DeliveryRuntime) IssueDelivery(projectID, issueID string) (*deliveryapi.GroupView, error) {
	service, ctx, err := r.current()
	if err != nil {
		return nil, err
	}
	view, ok, err := service.Current(ctx, projectID, issueID)
	if err != nil || !ok {
		return nil, workflow.PublicError(err)
	}
	return &view, nil
}

func (r *DeliveryRuntime) IssueDeliveryHistory(projectID, issueID string, beforeAttempt, limit int) ([]deliveryapi.GroupView, error) {
	service, ctx, err := r.current()
	if err != nil {
		return nil, err
	}
	result, err := service.History(ctx, projectID, issueID, beforeAttempt, limit)
	return result, workflow.PublicError(err)
}

func (r *DeliveryRuntime) ProjectDeliveries(projectID string) ([]deliveryapi.GroupView, error) {
	service, ctx, err := r.current()
	if err != nil {
		return nil, err
	}
	result, err := service.Project(ctx, projectID)
	return result, workflow.PublicError(err)
}

func (r *DeliveryRuntime) RetryDelivery(issueID, repositoryPath, revision string) error {
	service, ctx, err := r.current()
	if err != nil {
		return err
	}
	return workflow.PublicError(service.Retry(ctx, issueID, repositoryPath, revision))
}
