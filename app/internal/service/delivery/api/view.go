package delivery

type PlanRepositoryView struct {
	Path           string `json:"path"`
	TargetBranch   string `json:"targetBranch"`
	DeliveryBranch string `json:"deliveryBranch"`
}

type PlanView struct {
	Revision     string               `json:"revision"`
	Policy       string               `json:"policy"`
	Repositories []PlanRepositoryView `json:"repositories"`
	Blockers     []string             `json:"blockers"`
}

type RecoveryView struct {
	RetryAllowed bool   `json:"retryAllowed"`
	Reason       string `json:"reason"`
	NextAction   string `json:"nextAction"`
	Revision     string `json:"revision"`
}

type RepositoryView struct {
	Path         string        `json:"path"`
	Name         string        `json:"name"`
	Status       string        `json:"status"`
	Recovery     *RecoveryView `json:"recovery,omitempty"`
	TargetBranch string        `json:"targetBranch"`
	Blocker      string        `json:"blocker,omitempty"`
	Branch       string        `json:"branch"`
	Commit       string        `json:"commit,omitempty"`
	PatchPath    string        `json:"patchPath,omitempty"`
	PRURL        string        `json:"prUrl,omitempty"`
	PRHead       string        `json:"prHead,omitempty"`
}

type EventView struct {
	ID         string `json:"id"`
	Text       string `json:"text"`
	At         string `json:"at"`
	Repository string `json:"repository,omitempty"`
	Kind       string `json:"kind"`
	Status     string `json:"status,omitempty"`
}

type GroupView struct {
	ID               string           `json:"id"`
	IssueID          string           `json:"issueId"`
	Attempt          int              `json:"attempt"`
	Status           string           `json:"status"`
	Policy           string           `json:"policy"`
	AcceptedAt       string           `json:"acceptedAt,omitempty"`
	CompletedAt      string           `json:"completedAt,omitempty"`
	RemoteAuthorized bool             `json:"remoteAuthorized"`
	Repositories     []RepositoryView `json:"repositories"`
	Events           []EventView      `json:"events"`
}
