package delivery

import (
	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"
)

// ChangedRepository is one repository an execution attempt changed, with the
// exact reviewed identity of its change. Unchanged repositories are not listed.
type ChangedRepository struct {
	ID             string
	Name           string
	Path           string
	BaseCommit     string
	SnapshotCommit string
	PatchSHA256    string
}

// PlanInput is what the issue service knows about an accepted attempt.
type PlanInput struct {
	IssueUID     string
	IssueKey     string
	Title        string
	ProjectID    string
	Attempt      int
	Repositories []ChangedRepository
	// Linked are the project's repository keys; Dependencies are its declared
	// repository dependencies.
	Linked       []string
	Dependencies []delivery.Dependency
}

// Choice is what the Director decided in the acceptance dialog.
type Choice struct {
	Policy delivery.Policy
	Note   string
	// PlanRevision is the revision of the plan the Director reviewed.
	PlanRevision string
	// RemoteAuthorized allows the push and draft pull requests, not merges.
	RemoteAuthorized    bool
	DependencyConfirmed bool
}
