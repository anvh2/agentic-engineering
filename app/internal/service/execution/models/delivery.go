package models

import "github.com/anvh2/agentic-engineering/app/internal/models"

type DeliveryHandoff struct {
	IssueID          int64
	IssueKey         string
	Title            string
	ProjectID        int64
	AttemptID        int64
	AttemptNumber    int
	Policy           models.DeliveryPolicy
	Note             string
	PlanRevision     string
	RemoteAuthorized bool
	// BaseBranch is the issue's base branch. When set, delivery targets it
	// instead of each canonical checkout's current branch.
	BaseBranch   string
	Repositories []DeliveryHandoffRepository
}

type DeliveryHandoffRepository struct {
	RepositoryID int64
	Name         string
	Path         string
	BaseCommit   string
	// StartBranch is the branch the issue's worktree started from. With no
	// issue base branch, delivery targets it.
	StartBranch    string
	SnapshotCommit string
	PatchChecksum  string
}
