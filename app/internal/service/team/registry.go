// Package team validates and manages the persistent Team agent registry.
package team

import (
	"context"
	"errors"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	teamapi "github.com/anvh2/agentic-engineering/app/internal/service/team/api"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	model "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

var usernamePattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,39}$`)

// Repository is the Team's storage: agents, their lifecycle and activity, the
// roles and the role skill preferences.
type Repository interface {
	TeamAgents(context.Context) ([]teamapi.Profile, error)
	SaveTeamAgents(context.Context, []teamapi.Profile) error
	InactiveTeamAgents(context.Context) ([]teamapi.Profile, error)
	SetTeamAgentActive(context.Context, string, bool) error
	DeleteTeamAgent(context.Context, string) error
	TeamAgentActivity(context.Context) ([]teamapi.AgentActivity, error)
	Roles(context.Context) (map[string]string, error)
	SaveRoles(context.Context, map[string]string) error
	RoleRecords(context.Context) ([]model.Role, error)
	RoleSkillExclusions(context.Context, string, string) ([]string, error)
	SaveRoleSkillExclusions(context.Context, string, string, []string) error
}

type Registry struct {
	repository Repository
	log        logr.Logger
}

func NewRegistry(repository Repository, log logr.Logger) *Registry {
	return &Registry{repository: repository, log: log}
}

func (r *Registry) List(ctx context.Context) ([]teamapi.Profile, error) {
	agents, err := r.repository.TeamAgents(ctx)
	if err != nil {
		r.log.Error(err, "read Team registry")
		return nil, erp.IssueExecutionFailed
	}
	return agents, nil
}

// Activity reports the recorded native runs of each agent that has any.
func (r *Registry) Activity(ctx context.Context) ([]teamapi.AgentActivity, error) {
	activity, err := r.repository.TeamAgentActivity(ctx)
	if err != nil {
		r.log.Error(err, "read Team agent activity")
		return nil, erp.IssueExecutionFailed
	}
	return activity, nil
}

// Inactive lists the deactivated agents, which can be activated again.
func (r *Registry) Inactive(ctx context.Context) ([]teamapi.Profile, error) {
	agents, err := r.repository.InactiveTeamAgents(ctx)
	if err != nil {
		r.log.Error(err, "read inactive Team agents")
		return nil, erp.IssueExecutionFailed
	}
	return agents, nil
}

// SetActive deactivates or reactivates an agent without losing its history.
func (r *Registry) SetActive(ctx context.Context, id string, active bool) error {
	logger := r.log.WithName("Registry.SetActive")
	err := r.repository.SetTeamAgentActive(ctx, id, active)
	if errors.Is(err, store.ErrMissing) {
		return erp.NotFound
	}
	if errors.Is(err, store.ErrAgentBusy) {
		return erp.AgentBusy
	}
	if err != nil {
		logger.Error(err, "change Team agent status")
		return erp.IssueExecutionFailed
	}
	return nil
}

// Delete removes an agent that nothing refers to.
func (r *Registry) Delete(ctx context.Context, id string) error {
	logger := r.log.WithName("Registry.Delete")
	err := r.repository.DeleteTeamAgent(ctx, id)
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
		logger.Error(err, "delete Team agent")
		return erp.IssueExecutionFailed
	}
	return nil
}

func (r *Registry) Save(ctx context.Context, profiles []teamapi.Profile) error {
	for _, p := range profiles {
		if err := validate(p); err != nil {
			return err
		}
		if model.ValidateEffort(p.Harness, p.Effort) != nil {
			return erp.AgentEffortUnsupported
		}
	}
	err := r.repository.SaveTeamAgents(ctx, profiles)
	if errors.Is(err, store.ErrUsernameTaken) {
		return erp.AgentUsernameTaken
	}
	if errors.Is(err, store.ErrStale) {
		return erp.Conflict
	}
	if err != nil {
		r.log.Error(err, "save Team agents")
		return erp.IssueExecutionFailed
	}
	return nil
}

// validate names the first field of a profile that cannot be saved.
func validate(p teamapi.Profile) error {
	switch {
	case len(p.ID) == 0 || len(p.ID) > 128 || strings.TrimSpace(p.ID) != p.ID:
		return erp.IssueInvalid
	case strings.TrimSpace(p.Name) == "" || len(p.Name) > 80:
		return erp.Invalid(erp.AgentNameInvalid)
	case !usernamePattern.MatchString(p.Username) || p.Username == "human" || p.Username == "system":
		return erp.Invalid(erp.AgentUsernameInvalid)
	case strings.TrimSpace(p.Role) == "":
		return erp.Invalid(erp.AgentRoleRequired)
	case p.Harness != model.HarnessClaude && p.Harness != model.HarnessCodex:
		return erp.Invalid(erp.AgentHarnessInvalid)
	case p.KnowledgeRoot != "" && !filepath.IsAbs(p.KnowledgeRoot):
		return erp.IssueInvalid
	}
	return nil
}

func (r *Registry) Roles(ctx context.Context, records map[string]string) (map[string]string, error) {
	for name := range records {
		if strings.TrimSpace(name) != name || name == "" || len(name) > 128 || name == "__proto__" || name == "constructor" || name == "prototype" {
			return nil, erp.IssueInvalid
		}
	}
	if len(records) > 0 {
		err := r.repository.SaveRoles(ctx, records)
		if errors.Is(err, teamapi.ErrRoleReadOnly) || errors.Is(err, teamapi.ErrRoleNameTaken) {
			return nil, erp.Conflict
		}
		if err != nil {
			r.log.Error(err, "save roles")
			return nil, erp.IssueExecutionFailed
		}
	}
	return r.repository.Roles(ctx)
}

// RoleRecords lists the stored roles with their origin, so callers can tell
// read-only imported roles from editable custom ones.
func (r *Registry) RoleRecords(ctx context.Context) ([]model.Role, error) {
	records, err := r.repository.RoleRecords(ctx)
	if err != nil {
		r.log.Error(err, "read role records")
		return nil, erp.IssueExecutionFailed
	}
	return records, nil
}

// RoleSkillPreferences reads persisted intent, not effective native configuration.
func (r *Registry) RoleSkillPreferences(ctx context.Context, role, harness string) ([]string, error) {
	if harness != model.HarnessClaude && harness != model.HarnessCodex {
		return nil, erp.IssueInvalid
	}
	// A profile's role only has to be non-blank. One that preferences cannot
	// be saved for (padded or over 128 bytes) has none, so its turns inherit
	// native defaults instead of failing.
	if role == "" || strings.TrimSpace(role) != role || len(role) > 128 {
		return nil, nil
	}
	names, err := r.repository.RoleSkillExclusions(ctx, role, harness)
	if err != nil {
		r.log.Error(err, "read role skill preferences")
		return nil, erp.IssueExecutionFailed
	}
	return names, nil
}

// SaveRoleSkillPreferences stores explicit role intent independently of native
// enforcement. Callers must not report these preferences as effective settings.
func (r *Registry) SaveRoleSkillPreferences(ctx context.Context, role, harness string, names []string) error {
	if role == "" || strings.TrimSpace(role) != role || len(role) > 128 || (harness != model.HarnessClaude && harness != model.HarnessCodex) || len(names) > 1024 {
		return erp.IssueInvalid
	}
	for _, name := range names {
		if !nativeSkillName.MatchString(name) {
			return erp.IssueInvalid
		}
	}
	if harness == model.HarnessCodex {
		// Codex cannot enforce an exclusion and refuses the role's turns while
		// one is saved. Exclusions saved earlier stay visible and removable,
		// but a save may not introduce a new one.
		saved, err := r.repository.RoleSkillExclusions(ctx, role, harness)
		if err != nil {
			r.log.Error(err, "read role skill preferences")
			return erp.IssueExecutionFailed
		}
		for _, name := range names {
			if !slices.Contains(saved, name) {
				return erp.IssueInvalid
			}
		}
	}
	if err := r.repository.SaveRoleSkillExclusions(ctx, role, harness, names); err != nil {
		r.log.Error(err, "save role skill preferences")
		return erp.IssueExecutionFailed
	}
	return nil
}

var nativeSkillName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)
