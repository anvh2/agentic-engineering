package work

import (
	"context"

	"github.com/go-logr/logr"

	api "github.com/anvh2/agentic-engineering/app/api/work"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

type Service interface {
	SyncIssue(ctx context.Context, req api.SyncRequest) (api.RemoteIssue, error)
	Save(ctx context.Context, issue models.Issue) (api.Issue, error)
	CompleteManually(ctx context.Context, id, version int64, reason string) (api.Issue, error)
}

type Store interface {
	LinkedIssue(ctx context.Context, projectID int64, identity string) (int64, error)
	ImportIssue(ctx context.Context, issue models.Issue, identity, ref string) (int64, error)
	Issue(ctx context.Context, id int64) (api.Issue, error)
	CreateIssue(ctx context.Context, issue models.Issue) (int64, error)
	UpdateIssue(ctx context.Context, issue models.Issue) error
	CompleteIssueManually(ctx context.Context, id, version int64, reason string) error
}

type Executions interface {
	WhileEditable(issueID int64, edit func() error) error
	WhileIdle(issueID int64, complete func() error) error
}

type service struct {
	store      Store
	executions Executions
	log        logr.Logger
}

func New(store Store, executions Executions, log logr.Logger) Service {
	return &service{store: store, executions: executions, log: log}
}
