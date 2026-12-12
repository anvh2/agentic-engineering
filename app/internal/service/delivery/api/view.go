package delivery

// GateView is one dependency gate as the Working UI shows it.
type GateView struct {
	Label        string `json:"label"`
	Status       string `json:"status"`
	UpstreamPath string `json:"upstreamPath"`
	Kind         string `json:"kind"`
}

// PlanRepositoryView is one changed repository of a plan preview.
type PlanRepositoryView struct {
	Path           string     `json:"path"`
	TargetBranch   string     `json:"targetBranch"`
	DeliveryBranch string     `json:"deliveryBranch"`
	Dependencies   []GateView `json:"dependencies"`
}

// PlanView is the plan the Director reviews before accepting. Blockers are the
// reasons a delivery under the policy would fail; acceptance is refused while
// any remain.
type PlanView struct {
	Revision     string               `json:"revision"`
	Policy       string               `json:"policy"`
	Stages       [][]string           `json:"stages"`
	Repositories []PlanRepositoryView `json:"repositories"`
	Blockers     []string             `json:"blockers"`
}

// RecoveryView says whether a failed or blocked repository can be retried.
type RecoveryView struct {
	RetryAllowed bool   `json:"retryAllowed"`
	Reason       string `json:"reason"`
	NextAction   string `json:"nextAction"`
	// Revision names this failure; a retry must send it back.
	Revision string `json:"revision"`
}

// RepositoryView is one repository delivery.
type RepositoryView struct {
	Path           string        `json:"path"`
	Name           string        `json:"name"`
	Status         string        `json:"status"`
	Stage          int           `json:"stage"`
	Recovery       *RecoveryView `json:"recovery,omitempty"`
	TargetBranch   string        `json:"targetBranch"`
	Blocker        string        `json:"blocker,omitempty"`
	Branch         string        `json:"branch"`
	Commit         string        `json:"commit,omitempty"`
	PatchPath      string        `json:"patchPath,omitempty"`
	PRURL          string        `json:"prUrl,omitempty"`
	PRHead         string        `json:"prHead,omitempty"`
	CI             string        `json:"ci,omitempty"`
	Approvals      string        `json:"approvals,omitempty"`
	Protection     string        `json:"protection,omitempty"`
	MergeAuthorize string        `json:"mergeAuthorizedHead,omitempty"`
	Dependencies   []GateView    `json:"dependencies"`
}

// EventView is one entry of the delivery activity timeline.
type EventView struct {
	ID         string `json:"id"`
	Text       string `json:"text"`
	At         string `json:"at"`
	Repository string `json:"repository,omitempty"`
	Kind       string `json:"kind"`
	Status     string `json:"status,omitempty"`
}

// GroupView is the delivery of one accepted attempt.
type GroupView struct {
	ID               string           `json:"id"`
	IssueID          string           `json:"issueId"`
	Attempt          int              `json:"attempt"`
	Status           string           `json:"status"`
	Policy           string           `json:"policy"`
	AcceptedAt       string           `json:"acceptedAt,omitempty"`
	CompletedAt      string           `json:"completedAt,omitempty"`
	RemoteAuthorized bool             `json:"remoteAuthorized"`
	Stages           [][]string       `json:"stages"`
	Repositories     []RepositoryView `json:"repositories"`
	Events           []EventView      `json:"events"`
}
