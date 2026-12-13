package delivery

// Actor is who caused an event.
type Actor string

const (
	// ActorDirector is the human who accepts, authorizes and retries.
	ActorDirector Actor = "DIRECTOR"
	// ActorRuntime is the delivery runtime.
	ActorRuntime Actor = "RUNTIME"
)

// RemoteAuthorization is what the Director allowed to leave this machine.
type RemoteAuthorization string

const (
	// RemoteNone allows nothing remote.
	RemoteNone RemoteAuthorization = "NONE"
	// RemotePushAndDraftPR allows pushing the delivery branch and opening draft
	// pull requests. It never covers a merge.
	RemotePushAndDraftPR RemoteAuthorization = "PUSH_AND_DRAFT_PR"
)

// OperationStatus is the outcome state of an external operation.
type OperationStatus string

const (
	// OperationPending means the intent was recorded and the outcome is unknown.
	OperationPending OperationStatus = "PENDING"
	// OperationSucceeded means the outcome was confirmed.
	OperationSucceeded OperationStatus = "SUCCEEDED"
	// OperationFailed means the operation failed and may be started again.
	OperationFailed OperationStatus = "FAILED"
)
