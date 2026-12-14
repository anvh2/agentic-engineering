package desktop

import (
	"context"

	deliveryapi "github.com/anvh2/agentic-engineering/app/api/delivery"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow"
)

type DeliveryService interface {
	Current(ctx context.Context, projectID, issueID int64) (deliveryapi.View, bool, error)
	History(ctx context.Context, projectID, issueID int64, beforeAttempt, limit int) ([]deliveryapi.View, error)
	Project(ctx context.Context, projectID int64) ([]deliveryapi.View, error)
	Retry(ctx context.Context, issueID, repositoryID, version int64) error
	PullRequestStatus(ctx context.Context, projectID, issueID, repositoryID int64) (deliveryapi.PullRequestStatus, error)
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

func (r *DeliveryRuntime) IssueDelivery(projectID, issueID int64) (*deliveryapi.View, error) {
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

func (r *DeliveryRuntime) IssueDeliveryHistory(projectID, issueID int64, beforeAttempt, limit int) ([]deliveryapi.View, error) {
	service, ctx, err := r.current()
	if err != nil {
		return nil, err
	}
	result, err := service.History(ctx, projectID, issueID, beforeAttempt, limit)
	return result, workflow.PublicError(err)
}

func (r *DeliveryRuntime) ProjectDeliveries(projectID int64) ([]deliveryapi.View, error) {
	service, ctx, err := r.current()
	if err != nil {
		return nil, err
	}
	result, err := service.Project(ctx, projectID)
	return result, workflow.PublicError(err)
}

func (r *DeliveryRuntime) RetryDelivery(issueID, repositoryID, version int64) error {
	service, ctx, err := r.current()
	if err != nil {
		return err
	}
	return workflow.PublicError(service.Retry(ctx, issueID, repositoryID, version))
}

// PullRequestStatus reads what GitHub reports for a delivered pull request. It
// changes nothing.
func (r *DeliveryRuntime) PullRequestStatus(projectID, issueID, repositoryID int64) (deliveryapi.PullRequestStatus, error) {
	service, ctx, err := r.current()
	if err != nil {
		return deliveryapi.PullRequestStatus{}, err
	}
	status, err := service.PullRequestStatus(ctx, projectID, issueID, repositoryID)
	return status, workflow.PublicError(err)
}
