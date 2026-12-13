package store

import (
	"context"
	"encoding/json"

	deliveryapi "github.com/anvh2/agentic-engineering/app/internal/service/delivery/api"

	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"
)

// Deliveries persists Delivery Management. Every method that changes state is
// one transaction, and every status write is checked against the declared
// transition table and the expected current status (DB-03).
type Deliveries interface {
	// SaveDeliveryPlan stores the plan of an attempt as a PLANNED group. A group
	// that is still PLANNED is replaced; one already activated is ErrStale.
	// Activation happens inside SaveExecution, in the same transaction that
	// records the attempt as ACCEPTED.
	SaveDeliveryPlan(ctx context.Context, issueUID string, attempt int, group deliveryapi.Group) error
	// DeliveryGroup returns one group by its public ID.
	DeliveryGroup(ctx context.Context, groupUID string) (deliveryapi.Group, error)
	// IssueDelivery returns an issue's group of the attempt; attempt 0 selects
	// the latest activated one. It returns ErrMissing when there is none.
	IssueDelivery(ctx context.Context, issueUID string, attempt int) (deliveryapi.Group, error)
	// IssueDeliveries returns activated groups older than beforeAttempt (0 for
	// no bound), newest first, at most limit.
	IssueDeliveries(ctx context.Context, issueUID string, beforeAttempt, limit int) ([]deliveryapi.Group, error)
	// ProjectDeliveries returns the latest activated group of each issue of a project.
	ProjectDeliveries(ctx context.Context, projectID string) ([]deliveryapi.Group, error)
	// OpenDeliveries returns activated groups that are not completed.
	OpenDeliveries(ctx context.Context) ([]deliveryapi.Group, error)
	// DeliveryEvents returns the newest limit events of a group, oldest first.
	DeliveryEvents(ctx context.Context, groupUID string, limit int) ([]deliveryapi.Event, error)

	// ChangeRepository applies one atomic change to a repository delivery.
	ChangeRepository(ctx context.Context, change Change) (deliveryapi.RepositoryDelivery, error)

	// StartOperation records the intent of an external operation before it runs
	// and returns the stored record. A repeat returns the original intent with
	// Resumed set; the caller reconciles before running it again.
	StartOperation(ctx context.Context, repositoryUID string, kind delivery.OperationKind, intent json.RawMessage) (deliveryapi.Operation, error)
	// FinishOperation records the confirmed outcome of a started operation.
	FinishOperation(ctx context.Context, repositoryUID string, kind delivery.OperationKind, status delivery.OperationStatus, result json.RawMessage, failure string) error
}

// PendingOperation is an unresolved operation found at startup.
type PendingOperation struct {
	RepositoryUID string
	GroupUID      string
	Kind          delivery.OperationKind
}

// Fields are the columns a change may set. A nil pointer leaves the column as is.
type Fields struct {
	PatchPath      *string
	DeliveryCommit *string
	PullRequest    *deliveryapi.PullRequest
	// Recovery records a failure or block and advances the recovery revision.
	Recovery *deliveryapi.Recovery
}

// Change is one atomic write to a repository delivery: its status transition,
// fields, audit event, the group's recomputed status and, when the whole group
// completes, the issue's move to Done.
type Change struct {
	UID  string
	From delivery.RepositoryStatus
	To   delivery.RepositoryStatus
	Set  Fields
	// ExpectedRecoveryRevision, when set, makes the change fail with a stale
	// error unless the repository still has that recovery revision.
	ExpectedRecoveryRevision *int
	Event                    deliveryapi.Event
}
