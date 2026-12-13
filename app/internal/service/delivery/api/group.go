package delivery

import (
	"encoding/json"

	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"
)

// Recovery tells the Director why a repository stopped and what can be done.
type Recovery struct {
	Class      delivery.RecoveryClass `json:"class"`
	Reason     string                 `json:"reason"`
	NextAction string                 `json:"nextAction"`
	// Revision identifies this failure or block. A retry names the revision it
	// reviewed and is refused if another one was recorded since.
	Revision int `json:"revision"`
}

// RetryAllowed reports whether the Director may retry this repository.
func (r Recovery) RetryAllowed() bool { return r.Class == delivery.RecoveryRetryable }

// PullRequest is what delivery keeps of a pull request.
type PullRequest struct {
	Number int    `json:"number"`
	URL    string `json:"url"`
	// Head is the head of the delivery branch the pull request was opened for.
	Head string `json:"head"`
}

// RepositoryDelivery is the delivery of one changed repository.
type RepositoryDelivery struct {
	UID            string                    `json:"uid"`
	GroupUID       string                    `json:"groupUid"`
	RepositoryID   string                    `json:"repositoryId"`
	Path           string                    `json:"path"`
	BaseCommit     string                    `json:"baseCommit"`
	SnapshotCommit string                    `json:"snapshotCommit"`
	PatchSHA256    string                    `json:"patchSha256"`
	TargetBranch   string                    `json:"targetBranch"`
	DeliveryBranch string                    `json:"deliveryBranch"`
	Status         delivery.RepositoryStatus `json:"status"`
	Recovery       Recovery                  `json:"recovery"`
	PatchPath      string                    `json:"patchPath"`
	DeliveryCommit string                    `json:"deliveryCommit"`
	PullRequest    PullRequest               `json:"pullRequest"`
	Version        int64                     `json:"version"`
	CompletedAt    string                    `json:"completedAt"`
}

// Group is the delivery of one accepted execution attempt.
type Group struct {
	UID                 string                       `json:"uid"`
	IssueUID            string                       `json:"issueUid"`
	ProjectID           string                       `json:"projectId"`
	Attempt             int                          `json:"attempt"`
	Policy              delivery.Policy              `json:"policy"`
	Status              delivery.GroupStatus         `json:"status"`
	PlanRevision        string                       `json:"planRevision"`
	Plan                delivery.Plan                `json:"plan"`
	RemoteAuthorization delivery.RemoteAuthorization `json:"remoteAuthorization"`
	Note                string                       `json:"note"`
	Version             int64                        `json:"version"`
	CreatedAt           string                       `json:"createdAt"`
	AcceptedAt          string                       `json:"acceptedAt"`
	CompletedAt         string                       `json:"completedAt"`
	Repositories        []RepositoryDelivery         `json:"repositories"`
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

// Operation is the durable record of one external operation of a repository.
type Operation struct {
	Kind     delivery.OperationKind   `json:"kind"`
	Status   delivery.OperationStatus `json:"status"`
	Intent   json.RawMessage          `json:"intent"`
	Result   json.RawMessage          `json:"result"`
	Error    string                   `json:"error"`
	Attempts int                      `json:"attempts"`
	// Resumed is true when StartOperation found an earlier unfinished or failed
	// record instead of creating one: the caller reconciles before repeating.
	Resumed bool `json:"resumed"`
}

// Event is one entry of the audit trail and activity timeline.
type Event struct {
	Seq            int64          `json:"seq"`
	GroupUID       string         `json:"groupUid"`
	RepositoryUID  string         `json:"repositoryUid"`
	RepositoryPath string         `json:"repositoryPath"`
	Kind           string         `json:"kind"`
	Status         string         `json:"status"`
	Actor          delivery.Actor `json:"actor"`
	Summary        string         `json:"summary"`
	At             string         `json:"at"`
}
