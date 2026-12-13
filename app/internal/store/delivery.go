package store

import (
	"context"
	"encoding/json"

	deliveryapi "github.com/anvh2/agentic-engineering/app/internal/service/delivery/api"

	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"
)

type Deliveries interface {
	SaveDeliveryPlan(ctx context.Context, issueUID string, attempt int, group deliveryapi.Group) error
	DeliveryGroup(ctx context.Context, groupUID string) (deliveryapi.Group, error)
	IssueDelivery(ctx context.Context, issueUID string, attempt int) (deliveryapi.Group, error)
	IssueDeliveries(ctx context.Context, issueUID string, beforeAttempt, limit int) ([]deliveryapi.Group, error)
	ProjectDeliveries(ctx context.Context, projectID string) ([]deliveryapi.Group, error)
	OpenDeliveries(ctx context.Context) ([]deliveryapi.Group, error)
	DeliveryEvents(ctx context.Context, groupUID string, limit int) ([]deliveryapi.Event, error)

	ChangeRepository(ctx context.Context, change Change) (deliveryapi.RepositoryDelivery, error)

	StartOperation(ctx context.Context, repositoryUID string, kind delivery.OperationKind, intent json.RawMessage) (deliveryapi.Operation, error)
	FinishOperation(ctx context.Context, repositoryUID string, kind delivery.OperationKind, status delivery.OperationStatus, result json.RawMessage, failure string) error
}

type PendingOperation struct {
	RepositoryUID string
	GroupUID      string
	Kind          delivery.OperationKind
}

type Fields struct {
	PatchPath      *string
	DeliveryCommit *string
	PullRequest    *deliveryapi.PullRequest
	Recovery       *deliveryapi.Recovery
}

type Change struct {
	UID                      string
	From                     delivery.RepositoryStatus
	To                       delivery.RepositoryStatus
	Set                      Fields
	ExpectedRecoveryRevision *int
	Event                    deliveryapi.Event
}
