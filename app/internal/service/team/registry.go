// Package team validates and manages the persistent Team agent registry.
package team

import (
	"context"
	"errors"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	model "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

const (
	HarnessClaude = model.HarnessClaude
	HarnessCodex  = model.HarnessCodex
)

var usernamePattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,39}$`)

type Profile = model.Profile

type Repository interface {
	TeamAgents(context.Context) ([]Profile, error)
	SaveTeamAgents(context.Context, []Profile) error
}

type Registry struct {
	repository Repository
	log        logr.Logger
}

func NewRegistry(repository Repository, log logr.Logger) *Registry {
	return &Registry{repository: repository, log: log}
}

func (r *Registry) List(ctx context.Context) ([]Profile, error) {
	agents, err := r.repository.TeamAgents(ctx)
	if err != nil {
		r.log.Error(err, "read Team registry")
		return nil, erp.IssueExecutionFailed
	}
	return agents, nil
}

type lifecycleRepository interface {
	InactiveTeamAgents(context.Context) ([]Profile, error)
	SetTeamAgentActive(context.Context, string, bool) error
	DeleteTeamAgent(context.Context, string) error
}

func (r *Registry) lifecycle() (lifecycleRepository, error) {
	repository, ok := r.repository.(lifecycleRepository)
	if !ok {
		return nil, erp.IssueExecutionFailed
	}
	return repository, nil
}

type activityRepository interface {
	TeamAgentActivity(context.Context) ([]model.AgentActivity, error)
}

// Activity reports the recorded native runs of each agent that has any.
func (r *Registry) Activity(ctx context.Context) ([]model.AgentActivity, error) {
	repository, ok := r.repository.(activityRepository)
	if !ok {
		return nil, erp.IssueExecutionFailed
	}
	activity, err := repository.TeamAgentActivity(ctx)
	if err != nil {
		r.log.Error(err, "read Team agent activity")
		return nil, erp.IssueExecutionFailed
	}
	return activity, nil
}

// Inactive lists the deactivated agents, which can be activated again.
func (r *Registry) Inactive(ctx context.Context) ([]Profile, error) {
	repository, err := r.lifecycle()
	if err != nil {
		return nil, err
	}
	agents, err := repository.InactiveTeamAgents(ctx)
	if err != nil {
		r.log.Error(err, "read inactive Team agents")
		return nil, erp.IssueExecutionFailed
	}
	return agents, nil
}

// SetActive deactivates or reactivates an agent without losing its history.
func (r *Registry) SetActive(ctx context.Context, id string, active bool) error {
	repository, err := r.lifecycle()
	if err != nil {
		return err
	}
	return r.lifecycleError(repository.SetTeamAgentActive(ctx, id, active), "change Team agent status")
}

// Delete removes an agent that nothing refers to.
func (r *Registry) Delete(ctx context.Context, id string) error {
	repository, err := r.lifecycle()
	if err != nil {
		return err
	}
	return r.lifecycleError(repository.DeleteTeamAgent(ctx, id), "delete Team agent")
}

func (r *Registry) lifecycleError(err error, action string) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, store.ErrMissing):
		return erp.NotFound
	case errors.Is(err, store.ErrAgentBusy):
		return erp.AgentBusy
	case errors.Is(err, store.ErrAgentReferenced):
		return erp.AgentReferenced
	}
	r.log.Error(err, action)
	return erp.IssueExecutionFailed
}

func (r *Registry) Save(ctx context.Context, profiles []Profile) error {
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
func validate(p Profile) error {
	switch {
	case len(p.ID) == 0 || len(p.ID) > 128 || strings.TrimSpace(p.ID) != p.ID:
		return erp.IssueInvalid
	case strings.TrimSpace(p.Name) == "" || len(p.Name) > 80:
		return erp.Invalid(erp.AgentNameInvalid)
	case !usernamePattern.MatchString(p.Username) || p.Username == "human" || p.Username == "system":
		return erp.Invalid(erp.AgentUsernameInvalid)
	case strings.TrimSpace(p.Role) == "":
		return erp.Invalid(erp.AgentRoleRequired)
	case p.Harness != HarnessClaude && p.Harness != HarnessCodex:
		return erp.Invalid(erp.AgentHarnessInvalid)
	case p.KnowledgeRoot != "" && !filepath.IsAbs(p.KnowledgeRoot):
		return erp.IssueInvalid
	}
	return nil
}

type roleRepository interface {
	Roles(context.Context) (map[string]string, error)
	SaveRoles(context.Context, map[string]string) error
}

func (r *Registry) Roles(ctx context.Context, records map[string]string) (map[string]string, error) {
	repository, ok := r.repository.(roleRepository)
	if !ok {
		return nil, erp.IssueExecutionFailed
	}
	for name := range records {
		if strings.TrimSpace(name) != name || name == "" || len(name) > 128 || name == "__proto__" || name == "constructor" || name == "prototype" {
			return nil, erp.IssueInvalid
		}
	}
	if len(records) > 0 {
		if err := repository.SaveRoles(ctx, records); err != nil {
			if errors.Is(err, model.ErrRoleReadOnly) {
				return nil, erp.Conflict
			}
			r.log.Error(err, "save roles")
			return nil, erp.IssueExecutionFailed
		}
	}
	return repository.Roles(ctx)
}

type roleSyncRepository interface {
	RoleRecords(context.Context) ([]model.RoleRecord, error)
}

// RoleRecords lists the stored roles with their origin, so callers can tell
// read-only imported roles from editable custom ones.
func (r *Registry) RoleRecords(ctx context.Context) ([]model.RoleRecord, error) {
	repository, ok := r.repository.(roleSyncRepository)
	if !ok {
		return nil, erp.IssueExecutionFailed
	}
	records, err := repository.RoleRecords(ctx)
	if err != nil {
		r.log.Error(err, "read role records")
		return nil, erp.IssueExecutionFailed
	}
	return records, nil
}

type roleSkillRepository interface {
	RoleSkillExclusions(context.Context, string, string) ([]string, error)
	SaveRoleSkillExclusions(context.Context, string, string, []string) error
}

// RoleSkillPreferences reads persisted intent, not effective native configuration.
func (r *Registry) RoleSkillPreferences(ctx context.Context, role, harness string) ([]string, error) {
	repository, ok := r.repository.(roleSkillRepository)
	if !ok {
		return nil, erp.IssueExecutionFailed
	}
	if harness != "CLAUDE" && harness != "CODEX" {
		return nil, erp.IssueInvalid
	}
	// A profile's role only has to be non-blank. One that preferences cannot
	// be saved for (padded or over 128 bytes) has none, so its turns inherit
	// native defaults instead of failing.
	if role == "" || strings.TrimSpace(role) != role || len(role) > 128 {
		return nil, nil
	}
	names, err := repository.RoleSkillExclusions(ctx, role, harness)
	if err != nil {
		r.log.Error(err, "read role skill preferences")
		return nil, erp.IssueExecutionFailed
	}
	return names, nil
}

// SaveRoleSkillPreferences stores explicit role intent independently of native
// enforcement. Callers must not report these preferences as effective settings.
func (r *Registry) SaveRoleSkillPreferences(ctx context.Context, role, harness string, names []string) error {
	repository, ok := r.repository.(roleSkillRepository)
	if !ok {
		return erp.IssueExecutionFailed
	}
	if role == "" || strings.TrimSpace(role) != role || len(role) > 128 || (harness != "CLAUDE" && harness != "CODEX") || len(names) > 1024 {
		return erp.IssueInvalid
	}
	for _, name := range names {
		if !nativeSkillName.MatchString(name) {
			return erp.IssueInvalid
		}
	}
	if harness == "CODEX" {
		// Codex cannot enforce an exclusion and refuses the role's turns while
		// one is saved. Exclusions saved earlier stay visible and removable,
		// but a save may not introduce a new one.
		saved, err := repository.RoleSkillExclusions(ctx, role, harness)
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
	if err := repository.SaveRoleSkillExclusions(ctx, role, harness, names); err != nil {
		r.log.Error(err, "save role skill preferences")
		return erp.IssueExecutionFailed
	}
	return nil
}

var nativeSkillName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)
