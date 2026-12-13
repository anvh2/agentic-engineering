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
	Repositories     []DeliveryHandoffRepository
}

type DeliveryHandoffRepository struct {
	RepositoryID   int64
	Name           string
	Path           string
	BaseCommit     string
	SnapshotCommit string
	PatchChecksum  string
}
