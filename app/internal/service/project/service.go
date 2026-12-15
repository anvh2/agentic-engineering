package project

import (
	"context"

	"github.com/go-logr/logr"

	api "github.com/anvh2/agentic-engineering/app/api/project"
)

type Service interface {
	Save(ctx context.Context, input api.Project) (api.Project, error)
}

type Store interface {
	Project(ctx context.Context, id int64) (api.Project, error)
	Projects(ctx context.Context) ([]api.Project, error)
	SaveProject(ctx context.Context, input api.Project) (int64, error)
}

type service struct {
	store Store
	log   logr.Logger
}

func New(store Store, log logr.Logger) Service {
	return &service{store: store, log: log}
}
