package delivery

type Actor string

const (
	ActorDirector Actor = "DIRECTOR"
	ActorRuntime  Actor = "RUNTIME"
)

type RemoteAuthorization string

const (
	RemoteNone           RemoteAuthorization = "NONE"
	RemotePushAndDraftPR RemoteAuthorization = "PUSH_AND_DRAFT_PR"
)

type OperationStatus string

const (
	OperationPending   OperationStatus = "PENDING"
	OperationSucceeded OperationStatus = "SUCCEEDED"
	OperationFailed    OperationStatus = "FAILED"
)
