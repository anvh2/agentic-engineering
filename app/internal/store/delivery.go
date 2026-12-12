package store

import (
	"context"
	"encoding/json"
	"time"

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
	SaveDeliveryPlan(ctx context.Context, issueUID string, attempt int, group delivery.Group) error
	// DeliveryGroup returns one group by its public ID.
	DeliveryGroup(ctx context.Context, groupUID string) (delivery.Group, error)
	// IssueDelivery returns an issue's group of the attempt; attempt 0 selects
	// the latest activated one. It returns ErrMissing when there is none.
	IssueDelivery(ctx context.Context, issueUID string, attempt int) (delivery.Group, error)
	// IssueDeliveries returns activated groups older than beforeAttempt (0 for
	// no bound), newest first, at most limit.
	IssueDeliveries(ctx context.Context, issueUID string, beforeAttempt, limit int) ([]delivery.Group, error)
	// ProjectDeliveries returns the latest activated group of each issue of a project.
	ProjectDeliveries(ctx context.Context, projectID string) ([]delivery.Group, error)
	// OpenDeliveries returns activated groups that are not completed.
	OpenDeliveries(ctx context.Context) ([]delivery.Group, error)
	// DeliveryEvents returns the newest limit events of a group, oldest first.
	DeliveryEvents(ctx context.Context, groupUID string, limit int) ([]delivery.Event, error)
	// DueDeliveries returns repository deliveries whose provider read is due.
	DueDeliveries(ctx context.Context, now time.Time, limit int) ([]delivery.RepositoryRef, error)

	// ChangeRepository applies one atomic change to a repository delivery.
	ChangeRepository(ctx context.Context, change delivery.Change) (delivery.RepositoryDelivery, error)
	// ChangeGate updates one dependency gate.
	ChangeGate(ctx context.Context, change delivery.GateChange) error
	// AppendDeliveryEvent records a group-wide event.
	AppendDeliveryEvent(ctx context.Context, groupUID string, event delivery.Event) error

	// StartOperation records the intent of an external operation before it runs
	// and returns the stored record. A repeat returns the original intent with
	// Resumed set; the caller reconciles before running it again.
	StartOperation(ctx context.Context, repositoryUID string, kind delivery.OperationKind, intent json.RawMessage) (delivery.Operation, error)
	// FinishOperation records the confirmed outcome of a started operation.
	FinishOperation(ctx context.Context, repositoryUID string, kind delivery.OperationKind, status delivery.OperationStatus, result json.RawMessage, failure string) error
	// PendingOperations returns operations whose outcome was never recorded.
	PendingOperations(ctx context.Context) ([]delivery.PendingOperation, error)
}
