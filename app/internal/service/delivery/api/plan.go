package delivery

import (
	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"
)

type ChangedRepository struct {
	ID             string
	Name           string
	Path           string
	BaseCommit     string
	SnapshotCommit string
	PatchSHA256    string
}

type PlanInput struct {
	IssueUID     string
	IssueKey     string
	Title        string
	ProjectID    string
	Attempt      int
	Repositories []ChangedRepository
	Linked       []string
}

type Choice struct {
	Policy           delivery.Policy
	Note             string
	PlanRevision     string
	RemoteAuthorized bool
}
