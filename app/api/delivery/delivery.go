package delivery

import (
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/models"
)

type Delivery struct {
	models.Delivery
	IssueID       int64                       `json:"issue_id"`
	ProjectID     int64                       `json:"project_id"`
	AttemptNumber int                         `json:"attempt_number"`
	Repositories  []models.DeliveryRepository `json:"repositories" gorm:"-"`
}

type Event struct {
	models.DeliveryEvent
	RepositoryPath string `json:"repository_path,omitempty"`
}

type Change struct {
	ID              int64
	From            models.DeliveryRepositoryStatus
	To              models.DeliveryRepositoryStatus
	Recovery        *models.DeliveryRecovery
	ExpectedVersion *int64
	Event           *models.DeliveryEvent
}

type Operation struct {
	models.DeliveryOperationState
	Resumed bool `json:"resumed"`
}

type PendingOperation struct {
	DeliveryID           int64
	DeliveryRepositoryID int64
	Kind                 models.DeliveryOperationKind
}

type PlanRepository struct {
	Path           string `json:"path"`
	TargetBranch   string `json:"target_branch"`
	DeliveryBranch string `json:"delivery_branch"`
}

type PlanView struct {
	Revision     string                `json:"revision"`
	Policy       models.DeliveryPolicy `json:"policy"`
	Repositories []PlanRepository      `json:"repositories"`
	Blockers     []string              `json:"blockers"`
}

type RepositoryState struct {
	models.DeliveryRepository
	Name            string `json:"name"`
	Commit          string `json:"commit,omitempty"`
	PatchPath       string `json:"patch_path,omitempty"`
	PullRequestURL  string `json:"pull_request_url,omitempty"`
	PullRequestHead string `json:"pull_request_head,omitempty"`
	RetryAllowed    bool   `json:"retry_allowed"`
}

type View struct {
	models.Delivery
	IssueID       int64             `json:"issue_id"`
	ProjectID     int64             `json:"project_id"`
	AttemptNumber int               `json:"attempt_number"`
	Repositories  []RepositoryState `json:"repositories"`
	Events        []Event           `json:"events"`
}

// PullRequestStatus is what GitHub reports for a delivered pull request when
// the Director asks. Reading it changes nothing in Antra or on GitHub.
type PullRequestStatus struct {
	RepositoryID int64  `json:"repository_id"`
	Number       int    `json:"number"`
	URL          string `json:"url"`
	State        string `json:"state"`
	Draft        bool   `json:"draft"`
	Head         string `json:"head"`
	// HeadMoved says the pull request no longer points at the delivered commit.
	HeadMoved  bool      `json:"head_moved"`
	CI         string    `json:"ci"`
	Approvals  string    `json:"approvals"`
	Protection string    `json:"protection"`
	Detail     string    `json:"detail,omitempty"`
	CheckedAt  time.Time `json:"checked_at"`
}
