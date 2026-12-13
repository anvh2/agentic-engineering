package team

import (
	"context"
	"errors"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/harness"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

var usernamePattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,39}$`)

func (s *service) SaveAgent(ctx context.Context, agent models.Agent) (models.Agent, error) {
	logger := s.log.WithName("Team.SaveAgent")
	if err := validateAgent(agent); err != nil {
		return models.Agent{}, err
	}
	if harness.ValidateEffort(agent.Harness, agent.Effort) != nil {
		return models.Agent{}, erp.AgentEffortUnsupported
	}
	agent.Name = strings.TrimSpace(agent.Name)

	_, err := s.store.Role(ctx, agent.RoleID)
	if errors.Is(err, store.ErrMissing) {
		return models.Agent{}, erp.Invalid(erp.AgentRoleRequired)
	}
	if err != nil {
		logger.Error(err, "Store.Role")
		return models.Agent{}, erp.IssueExecutionFailed
	}

	if agent.ID != 0 {
		stored, err := s.store.Agent(ctx, agent.ID)
		if errors.Is(err, store.ErrMissing) {
			return models.Agent{}, erp.NotFound
		}
		if err != nil {
			logger.Error(err, "Store.Agent")
			return models.Agent{}, erp.IssueExecutionFailed
		}
		agent.Status = stored.Status
		agent.CreatedAt = stored.CreatedAt
	}
	if agent.ID == 0 {
		agent.Status = models.AgentStatusActive
	}

	id, err := s.store.SaveAgent(ctx, agent)
	if errors.Is(err, store.ErrUsernameTaken) {
		return models.Agent{}, erp.AgentUsernameTaken
	}
	if errors.Is(err, store.ErrMissing) {
		return models.Agent{}, erp.NotFound
	}
	if err != nil {
		logger.Error(err, "Store.SaveAgent")
		return models.Agent{}, erp.IssueExecutionFailed
	}
	saved, err := s.store.Agent(ctx, id)
	if err != nil {
		logger.Error(err, "Store.Agent")
		return models.Agent{}, erp.IssueExecutionFailed
	}
	return saved, nil
}

func (s *service) SetAgentStatus(ctx context.Context, id int64, status models.AgentStatus) error {
	logger := s.log.WithName("Team.SetAgentStatus")
	if status != models.AgentStatusActive && status != models.AgentStatusInactive {
		return erp.IssueInvalid
	}
	err := s.store.SetAgentStatus(ctx, id, status)
	if errors.Is(err, store.ErrMissing) {
		return erp.NotFound
	}
	if errors.Is(err, store.ErrAgentBusy) {
		return erp.AgentBusy
	}
	if err != nil {
		logger.Error(err, "Store.SetAgentStatus")
		return erp.IssueExecutionFailed
	}
	return nil
}

func (s *service) DeleteAgent(ctx context.Context, id int64) error {
	logger := s.log.WithName("Team.DeleteAgent")
	err := s.store.DeleteAgent(ctx, id)
	if errors.Is(err, store.ErrMissing) {
		return erp.NotFound
	}
	if errors.Is(err, store.ErrAgentBusy) {
		return erp.AgentBusy
	}
	if errors.Is(err, store.ErrAgentReferenced) {
		return erp.AgentReferenced
	}
	if err != nil {
		logger.Error(err, "Store.DeleteAgent")
		return erp.IssueExecutionFailed
	}
	return nil
}

func validateAgent(agent models.Agent) error {
	switch {
	case strings.TrimSpace(agent.Name) == "" || len(agent.Name) > 80:
		return erp.Invalid(erp.AgentNameInvalid)
	case !usernamePattern.MatchString(agent.Username) || agent.Username == "human" || agent.Username == "system":
		return erp.Invalid(erp.AgentUsernameInvalid)
	case agent.RoleID <= 0:
		return erp.Invalid(erp.AgentRoleRequired)
	case agent.Harness != models.HarnessClaude && agent.Harness != models.HarnessCodex:
		return erp.Invalid(erp.AgentHarnessInvalid)
	case agent.Metadata.KnowledgeRoot != "" && !filepath.IsAbs(agent.Metadata.KnowledgeRoot):
		return erp.IssueInvalid
	}
	return nil
}
