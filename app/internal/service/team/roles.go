package team

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

var (
	nativeSkillName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)
	reservedNames   = map[string]bool{"__proto__": true, "constructor": true, "prototype": true}
)

func (s *service) SaveRole(ctx context.Context, role models.Role) (models.Role, error) {
	logger := s.log.WithName("Team.SaveRole")
	role.Name = strings.TrimSpace(role.Name)
	if role.Name == "" || len(role.Name) > 128 || reservedNames[role.Name] {
		return models.Role{}, erp.IssueInvalid
	}
	if role.Status == "" {
		role.Status = models.RoleStatusActive
	}
	if role.Status != models.RoleStatusActive && role.Status != models.RoleStatusInactive {
		return models.Role{}, erp.IssueInvalid
	}
	if role.ID != 0 {
		stored, err := s.store.Role(ctx, role.ID)
		if errors.Is(err, store.ErrMissing) {
			return models.Role{}, erp.NotFound
		}
		if err != nil {
			logger.Error(err, "Store.Role")
			return models.Role{}, erp.IssueExecutionFailed
		}
		role.Metadata = stored.Metadata
		role.CreatedAt = stored.CreatedAt
	}
	id, err := s.store.SaveRole(ctx, role)
	if errors.Is(err, store.ErrRoleNameTaken) {
		return models.Role{}, erp.Conflict
	}
	if err != nil {
		logger.Error(err, "Store.SaveRole")
		return models.Role{}, erp.IssueExecutionFailed
	}
	saved, err := s.store.Role(ctx, id)
	if err != nil {
		logger.Error(err, "Store.Role")
		return models.Role{}, erp.IssueExecutionFailed
	}
	return saved, nil
}

func (s *service) SaveRoleSkillExclusions(ctx context.Context, roleID int64, harness models.Harness, names []string) error {
	logger := s.log.WithName("Team.SaveRoleSkillExclusions")
	if roleID <= 0 || (harness != models.HarnessClaude && harness != models.HarnessCodex) || len(names) > 1024 {
		return erp.IssueInvalid
	}
	for _, name := range names {
		if !nativeSkillName.MatchString(name) {
			return erp.IssueInvalid
		}
	}
	role, err := s.store.Role(ctx, roleID)
	if errors.Is(err, store.ErrMissing) {
		return erp.NotFound
	}
	if err != nil {
		logger.Error(err, "Store.Role")
		return erp.IssueExecutionFailed
	}
	if role.Status != models.RoleStatusActive {
		return erp.NotFound
	}
	if harness == models.HarnessCodex {
		saved := role.Metadata.SkillExclusions[models.HarnessCodex]
		for _, name := range names {
			if !slices.Contains(saved, name) {
				return erp.IssueInvalid
			}
		}
	}
	err = s.store.SaveRoleSkillExclusions(ctx, roleID, harness, names)
	if errors.Is(err, store.ErrMissing) {
		return erp.NotFound
	}
	if err != nil {
		logger.Error(err, "Store.SaveRoleSkillExclusions")
		return erp.IssueExecutionFailed
	}
	return nil
}
