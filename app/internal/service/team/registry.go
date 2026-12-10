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

	model "github.com/anvh2/agentic-engineering/app/internal/models/team"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

const (
	HarnessClaude = model.HarnessClaude
	HarnessCodex  = model.HarnessCodex

	maxExecutablePath = 4096
)

var usernamePattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,39}$`)

type Profile = model.Profile
type DesktopSettings = model.DesktopSettings

type Repository interface {
	TeamAgents(context.Context) ([]Profile, error)
	SaveTeamAgents(context.Context, []Profile, bool) error
}

type Registry struct {
	repository Repository
	log        logr.Logger
	roles      RoleLoader
}

// RoleLoader reads the role definitions of the knowledge pack at root. It is
// injected, so the Team registry does not depend on the knowledge service.
type RoleLoader func(ctx context.Context, root string) (model.RoleSource, []model.RoleDefinition, error)

// WithRoleLoader makes a knowledge source change import the roles of its pack.
func (r *Registry) WithRoleLoader(load RoleLoader) *Registry {
	r.roles = load
	return r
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

// Import seeds the registry exactly once from the desktop's previous local
// profiles. The adapter checks the marker and inserts in the same transaction.
func (r *Registry) Import(ctx context.Context, profiles []Profile) ([]Profile, error) {
	if len(profiles) == 0 {
		return r.List(ctx)
	}
	if err := r.save(ctx, profiles, true); err != nil {
		return nil, err
	}
	return r.List(ctx)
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
	return r.save(ctx, profiles, false)
}

func (r *Registry) save(ctx context.Context, profiles []Profile, importing bool) error {
	for _, p := range profiles {
		if err := validate(p); err != nil {
			return err
		}
		if model.ValidateEffort(p.Harness, p.Effort) != nil {
			return erp.AgentEffortUnsupported
		}
	}
	err := r.repository.SaveTeamAgents(ctx, profiles, importing)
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
	SaveRoles(context.Context, map[string]string, bool) error
}

func (r *Registry) Roles(ctx context.Context, records map[string]string, importing bool) (map[string]string, error) {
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
		if err := repository.SaveRoles(ctx, records, importing); err != nil {
			if errors.Is(err, model.ErrRoleReadOnly) {
				return nil, erp.Conflict
			}
			r.log.Error(err, "save roles")
			return nil, erp.IssueExecutionFailed
		}
	}
	return repository.Roles(ctx)
}

type globalKnowledgeRepository interface {
	GlobalKnowledge(context.Context, string) (map[string]string, error)
	SaveGlobalKnowledge(context.Context, string, map[string]string, bool) error
	DeleteGlobalKnowledge(context.Context, string, string) error
}

func (r *Registry) GlobalKnowledge(ctx context.Context, kind string, records map[string]string, importing bool) (map[string]string, error) {
	repository, ok := r.repository.(globalKnowledgeRepository)
	if !ok {
		return nil, erp.IssueExecutionFailed
	}
	if kind != "DOCUMENT" && kind != "DRAFT" {
		return nil, erp.IssueInvalid
	}
	for name := range records {
		if strings.TrimSpace(name) == "" || name == "__proto__" || name == "constructor" || name == "prototype" {
			return nil, erp.IssueInvalid
		}
	}
	if len(records) > 0 {
		if err := repository.SaveGlobalKnowledge(ctx, kind, records, importing); err != nil {
			r.log.Error(err, "save global knowledge")
			return nil, erp.IssueExecutionFailed
		}
	}
	return repository.GlobalKnowledge(ctx, kind)
}

// DeleteGlobalKnowledge removes one record and returns the remaining ones.
// Removing a missing record succeeds, so a repeated request is safe.
func (r *Registry) DeleteGlobalKnowledge(ctx context.Context, kind, name string) (map[string]string, error) {
	repository, ok := r.repository.(globalKnowledgeRepository)
	if !ok {
		return nil, erp.IssueExecutionFailed
	}
	if (kind != "DOCUMENT" && kind != "DRAFT") || strings.TrimSpace(name) == "" {
		return nil, erp.IssueInvalid
	}
	if err := repository.DeleteGlobalKnowledge(ctx, kind, name); err != nil {
		r.log.Error(err, "delete global knowledge")
		return nil, erp.IssueExecutionFailed
	}
	records, err := repository.GlobalKnowledge(ctx, kind)
	if err != nil {
		r.log.Error(err, "read global knowledge")
		return nil, erp.IssueExecutionFailed
	}
	return records, nil
}

type knowledgeSourceRepository interface {
	KnowledgeSource(context.Context) (map[string]string, error)
	SaveKnowledgeSource(context.Context, map[string]string, bool) error
}

// KnowledgeSource stores the selected knowledge source and, in the same
// transaction, reconciles the roles its manifest defines.
func (r *Registry) KnowledgeSource(ctx context.Context, source map[string]string, importing bool) (map[string]string, error) {
	saved, _, err := r.SyncKnowledgeSource(ctx, source, importing)
	return saved, err
}

type roleSyncRepository interface {
	SaveKnowledgeSourceAndRoles(context.Context, map[string]string, bool, model.RoleSource, []model.RoleDefinition) (model.RoleSyncResult, error)
	RoleRecords(context.Context) ([]model.RoleRecord, error)
}

// SyncKnowledgeSource is KnowledgeSource that also reports what the role
// import changed. The manifest is read before anything is written, so an
// unreadable or invalid pack leaves the previous source and roles in place.
func (r *Registry) SyncKnowledgeSource(ctx context.Context, source map[string]string, importing bool) (map[string]string, model.RoleSyncResult, error) {
	var result model.RoleSyncResult
	repository, ok := r.repository.(knowledgeSourceRepository)
	if !ok {
		return nil, result, erp.IssueExecutionFailed
	}
	if len(source) > 0 {
		if !filepath.IsAbs(source["root"]) {
			return nil, result, erp.IssueInvalid
		}
		if syncer, ok := r.repository.(roleSyncRepository); ok && r.roles != nil {
			from, definitions, err := r.roles(ctx, source["root"])
			if err != nil {
				r.log.Error(err, "read knowledge roles", "root", source["root"])
				return nil, result, erp.KnowledgeFailed
			}
			result, err = syncer.SaveKnowledgeSourceAndRoles(ctx, source, importing, from, definitions)
			if err != nil {
				r.log.Error(err, "save knowledge source and roles")
				return nil, result, erp.IssueExecutionFailed
			}
		} else if err := repository.SaveKnowledgeSource(ctx, source, importing); err != nil {
			r.log.Error(err, "save knowledge source")
			return nil, result, erp.IssueExecutionFailed
		}
	}
	saved, err := repository.KnowledgeSource(ctx)
	return saved, result, err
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

type desktopSettingsRepository interface {
	DesktopSettings(context.Context) (model.DesktopSettings, error)
	SaveDesktopSettings(context.Context, model.DesktopSettings, bool) error
}

func (r *Registry) DesktopSettings(ctx context.Context, settings model.DesktopSettings, importing bool, save bool) (model.DesktopSettings, error) {
	repository, ok := r.repository.(desktopSettingsRepository)
	if !ok {
		return model.DesktopSettings{}, erp.IssueExecutionFailed
	}
	if save {
		if settings.Currency == "" {
			settings.Currency = model.CurrencyUSD
		}
		if settings.BudgetEnforcement == "" {
			settings.BudgetEnforcement = model.BudgetEnforcementWarn
		}
		if settings.NativeProfile == "" {
			settings.NativeProfile = model.NativeProfileNative
		}
		if settings.KnowledgeLoading == "" {
			settings.KnowledgeLoading = model.KnowledgeManifestFirst
		}
		if settings.PersistentSessions == "" {
			settings.PersistentSessions = model.PersistentSessionsOff
		}
		if settings.KnowledgeLoading != model.KnowledgeManifestFirst && settings.KnowledgeLoading != model.KnowledgeFullBootstrap {
			return model.DesktopSettings{}, erp.Invalid(erp.SettingInvalid)
		}
		if settings.PersistentSessions != model.PersistentSessionsOff && settings.PersistentSessions != model.PersistentSessionsOn {
			return model.DesktopSettings{}, erp.Invalid(erp.SettingInvalid)
		}
		if settings.NativeProfile != model.NativeProfileNative && settings.NativeProfile != model.NativeProfileLean {
			return model.DesktopSettings{}, erp.Invalid(erp.SettingInvalid)
		}
		if settings.BudgetEnforcement != model.BudgetEnforcementWarn && settings.BudgetEnforcement != model.BudgetEnforcementHard {
			return model.DesktopSettings{}, erp.Invalid(erp.SettingInvalid)
		}
		if settings.Currency != model.CurrencyUSD {
			return model.DesktopSettings{}, erp.Invalid(erp.SettingInvalid)
		}
		if settings.BudgetCents < 0 || settings.BudgetCents > model.MaxBudgetCents {
			return model.DesktopSettings{}, erp.Invalid(erp.BudgetInvalid)
		}
		if err := repository.SaveDesktopSettings(ctx, settings, importing); err != nil {
			r.log.Error(err, "save desktop settings")
			return model.DesktopSettings{}, erp.IssueExecutionFailed
		}
	}
	return repository.DesktopSettings(ctx)
}

type harnessSettingsRepository interface {
	HarnessPaths(context.Context) (map[string]string, error)
	SaveHarnessPaths(context.Context, map[string]string, bool) error
}

// HarnessPaths saves any given executable choices and returns all of them.
func (r *Registry) HarnessPaths(ctx context.Context, paths map[string]string, importing bool) (map[string]string, error) {
	repository, ok := r.repository.(harnessSettingsRepository)
	if !ok {
		return nil, erp.IssueExecutionFailed
	}
	for harness, path := range paths {
		known := harness == HarnessClaude || harness == HarnessCodex
		usable := path == "" || filepath.IsAbs(path) || strings.HasPrefix(path, "~/")
		if !known || !usable || len(path) > maxExecutablePath {
			return nil, erp.Invalid(erp.HarnessPathInvalid)
		}
	}
	if len(paths) > 0 {
		if err := repository.SaveHarnessPaths(ctx, paths, importing); err != nil {
			r.log.Error(err, "save harness settings")
			return nil, erp.IssueExecutionFailed
		}
	}
	saved, err := repository.HarnessPaths(ctx)
	if err != nil {
		r.log.Error(err, "read harness settings")
		return nil, erp.IssueExecutionFailed
	}
	return saved, nil
}

type preferenceRepository interface {
	SelectedProject(context.Context) (string, error)
	SaveSelectedProject(context.Context, string) error
}

// SelectedProject saves the Director's project selection when asked, and
// returns the stored one.
func (r *Registry) SelectedProject(ctx context.Context, project string, save bool) (string, error) {
	repository, ok := r.repository.(preferenceRepository)
	if !ok {
		return "", erp.IssueExecutionFailed
	}
	if save {
		if project == "" || len(project) > 128 {
			return "", erp.IssueInvalid
		}
		if err := repository.SaveSelectedProject(ctx, project); err != nil {
			r.log.Error(err, "save selected project")
			return "", erp.IssueExecutionFailed
		}
	}
	saved, err := repository.SelectedProject(ctx)
	if err != nil {
		r.log.Error(err, "read selected project")
		return "", erp.IssueExecutionFailed
	}
	return saved, nil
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
