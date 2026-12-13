package team

import (
	"context"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/models"
)

type Service interface {
	SaveAgent(ctx context.Context, agent models.Agent) (models.Agent, error)
	SetAgentStatus(ctx context.Context, id int64, status models.AgentStatus) error
	DeleteAgent(ctx context.Context, id int64) error
	SaveRole(ctx context.Context, role models.Role) (models.Role, error)
	SaveRoleSkillExclusions(ctx context.Context, roleID int64, harness models.Harness, names []string) error
}

type Store interface {
	Agent(ctx context.Context, id int64) (models.Agent, error)
	SaveAgent(ctx context.Context, agent models.Agent) (int64, error)
	SetAgentStatus(ctx context.Context, id int64, status models.AgentStatus) error
	DeleteAgent(ctx context.Context, id int64) error
	Role(ctx context.Context, id int64) (models.Role, error)
	SaveRole(ctx context.Context, role models.Role) (int64, error)
	SaveRoleSkillExclusions(ctx context.Context, roleID int64, harness models.Harness, names []string) error
}

type service struct {
	store Store
	log   logr.Logger
}

func New(store Store, log logr.Logger) Service {
	return &service{store: store, log: log}
}
