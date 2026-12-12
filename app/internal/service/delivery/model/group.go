package delivery

import (
	"encoding/json"
	"time"
)

// Actor is who caused an event.
type Actor string

const (
	// ActorDirector is the human who accepts, authorizes and retries.
	ActorDirector Actor = "DIRECTOR"
	// ActorRuntime is the delivery runtime.
	ActorRuntime Actor = "RUNTIME"
	// ActorProvider is the hosting provider's own state change.
	ActorProvider Actor = "PROVIDER"
)

// Evidence values stored for a pull request's exact head before anything is read.
const Unknown = "UNKNOWN"

// RemoteAuthorization is what the Director allowed to leave this machine.
type RemoteAuthorization string

const (
	// RemoteNone allows nothing remote.
	RemoteNone RemoteAuthorization = "NONE"
	// RemotePushAndDraftPR allows pushing the delivery branch and opening draft
	// pull requests. It never covers a merge.
	RemotePushAndDraftPR RemoteAuthorization = "PUSH_AND_DRAFT_PR"
)

// Recovery tells the Director why a repository stopped and what can be done.
type Recovery struct {
	Class      RecoveryClass `json:"class"`
	Reason     string        `json:"reason"`
	NextAction string        `json:"nextAction"`
	// Revision identifies this failure or block. A retry names the revision it
	// reviewed and is refused if another one was recorded since.
	Revision int `json:"revision"`
}

// RetryAllowed reports whether the Director may retry this repository.
func (r Recovery) RetryAllowed() bool { return r.Class == RecoveryRetryable }

// PullRequestRecord is what delivery keeps of a pull request.
type PullRequestRecord struct {
	Number int    `json:"number"`
	URL    string `json:"url"`
	// Head is the exact head last observed at the provider.
	Head string `json:"head"`
}

// Gate is one dependency gate of a repository delivery.
type Gate struct {
	Kind               GateKind   `json:"kind"`
	Status             GateStatus `json:"status"`
	UpstreamUID        string     `json:"upstreamUid"`
	UpstreamRepository string     `json:"upstreamRepository"`
	UpstreamPath       string     `json:"upstreamPath"`
	Module             string     `json:"module"`
	Version            string     `json:"version"`
	Detail             string     `json:"detail"`
	CheckedAt          string     `json:"checkedAt"`
}

// RepositoryDelivery is the delivery of one changed repository.
type RepositoryDelivery struct {
	UID            string            `json:"uid"`
	GroupUID       string            `json:"groupUid"`
	RepositoryID   string            `json:"repositoryId"`
	Path           string            `json:"path"`
	Stage          int               `json:"stage"`
	BaseCommit     string            `json:"baseCommit"`
	SnapshotCommit string            `json:"snapshotCommit"`
	PatchSHA256    string            `json:"patchSha256"`
	TargetBranch   string            `json:"targetBranch"`
	DeliveryBranch string            `json:"deliveryBranch"`
	Status         RepositoryStatus  `json:"status"`
	Recovery       Recovery          `json:"recovery"`
	PatchPath      string            `json:"patchPath"`
	DeliveryCommit string            `json:"deliveryCommit"`
	PullRequest    PullRequestRecord `json:"pullRequest"`
	CI             string            `json:"ci"`
	Approvals      string            `json:"approvals"`
	Protection     string            `json:"protection"`
	// MergeAuthorizedHead is the exact pull request head the Director authorized.
	MergeAuthorizedHead string `json:"mergeAuthorizedHead"`
	MergedCommit        string `json:"mergedCommit"`
	NextCheckAt         string `json:"nextCheckAt"`
	Gates               []Gate `json:"gates"`
	Version             int64  `json:"version"`
	CompletedAt         string `json:"completedAt"`
}

// Group is the delivery of one accepted execution attempt.
type Group struct {
	UID                   string               `json:"uid"`
	IssueUID              string               `json:"issueUid"`
	ProjectID             string               `json:"projectId"`
	Attempt               int                  `json:"attempt"`
	Policy                Policy               `json:"policy"`
	Status                GroupStatus          `json:"status"`
	PlanRevision          string               `json:"planRevision"`
	Plan                  Plan                 `json:"plan"`
	RemoteAuthorization   RemoteAuthorization  `json:"remoteAuthorization"`
	DependencyConfirmedAt string               `json:"dependencyConfirmedAt"`
	Note                  string               `json:"note"`
	Version               int64                `json:"version"`
	CreatedAt             string               `json:"createdAt"`
	AcceptedAt            string               `json:"acceptedAt"`
	CompletedAt           string               `json:"completedAt"`
	Repositories          []RepositoryDelivery `json:"repositories"`
}

// Repository returns the delivery of the repository at path.
func (g Group) Repository(path string) (RepositoryDelivery, bool) {
	for _, repository := range g.Repositories {
		if repository.Path == path {
			return repository, true
		}
	}
	return RepositoryDelivery{}, false
}

// RepositoryByUID returns the repository delivery with the public ID.
func (g Group) RepositoryByUID(uid string) (RepositoryDelivery, bool) {
	for _, repository := range g.Repositories {
		if repository.UID == uid {
			return repository, true
		}
	}
	return RepositoryDelivery{}, false
}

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

// Operation is the durable record of one external operation of a repository.
type Operation struct {
	Kind     OperationKind   `json:"kind"`
	Status   OperationStatus `json:"status"`
	Intent   json.RawMessage `json:"intent"`
	Result   json.RawMessage `json:"result"`
	Error    string          `json:"error"`
	Attempts int             `json:"attempts"`
	// Resumed is true when StartOperation found an earlier unfinished or failed
	// record instead of creating one: the caller reconciles before repeating.
	Resumed bool `json:"resumed"`
}

// PendingOperation is an unresolved operation found at startup.
type PendingOperation struct {
	RepositoryUID string
	GroupUID      string
	Kind          OperationKind
}

// Event is one entry of the audit trail and activity timeline.
type Event struct {
	Seq            int64  `json:"seq"`
	GroupUID       string `json:"groupUid"`
	RepositoryUID  string `json:"repositoryUid"`
	RepositoryPath string `json:"repositoryPath"`
	Kind           string `json:"kind"`
	Status         string `json:"status"`
	Actor          Actor  `json:"actor"`
	Summary        string `json:"summary"`
	At             string `json:"at"`
}

// RepositoryRef names a repository delivery.
type RepositoryRef struct {
	GroupUID      string
	RepositoryUID string
}

// Fields are the columns a change may set. A nil pointer leaves the column as is.
type Fields struct {
	PatchPath           *string
	DeliveryCommit      *string
	PullRequest         *PullRequestRecord
	CI                  *string
	Approvals           *string
	Protection          *string
	MergeAuthorizedHead *string
	MergedCommit        *string
	// Recovery records a failure or block and advances the recovery revision.
	Recovery *Recovery
	// NextCheckAt schedules the next provider read; the zero time clears it.
	NextCheckAt *time.Time
}

// Change is one atomic write to a repository delivery: its status transition,
// fields, audit event, the group's recomputed status and, when the whole group
// completes, the issue's move to Done.
type Change struct {
	UID  string
	From RepositoryStatus
	To   RepositoryStatus
	Set  Fields
	// ExpectedRecoveryRevision, when set, makes the change fail with a stale
	// error unless the repository still has that recovery revision.
	ExpectedRecoveryRevision *int
	Event                    Event
}

// GateChange updates one dependency gate.
type GateChange struct {
	DownstreamUID string
	UpstreamUID   string
	Kind          GateKind
	Status        GateStatus
	Detail        string
	Event         *Event
}
