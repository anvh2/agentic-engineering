// Package team validates and manages the persistent Team agent registry.
package team

import (
	"context"
	"errors"
	"math"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/models/apperr"
	model "github.com/anvh2/agentic-engineering/app/internal/models/team"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

const (
	HarnessClaude = "Claude"
	HarnessCodex  = "Codex"
)

var usernamePattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,39}$`)

type Profile = model.Profile

type Repository interface {
	TeamAgents(context.Context) ([]Profile, error)
	SaveTeamAgents(context.Context, []Profile, bool) error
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
		return nil, apperr.IssueExecutionFailed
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

func (r *Registry) Save(ctx context.Context, profiles []Profile) error {
	return r.save(ctx, profiles, false)
}

func (r *Registry) save(ctx context.Context, profiles []Profile, importing bool) error {
	for _, p := range profiles {
		if !valid(p) {
			return apperr.IssueInvalid
		}
	}
	err := r.repository.SaveTeamAgents(ctx, profiles, importing)
	if errors.Is(err, store.ErrStale) {
		return apperr.Conflict
	}
	if err != nil {
		r.log.Error(err, "save Team agents")
		return apperr.IssueExecutionFailed
	}
	return nil
}

func valid(p Profile) bool {
	return len(p.ID) > 0 && len(p.ID) <= 128 && strings.TrimSpace(p.ID) == p.ID &&
		strings.TrimSpace(p.Name) != "" && len(p.Name) <= 80 &&
		usernamePattern.MatchString(p.Username) && p.Username != "human" && p.Username != "system" &&
		strings.TrimSpace(p.Role) != "" &&
		(p.Harness == HarnessClaude || p.Harness == HarnessCodex) &&
		(p.KnowledgeRoot == "" || filepath.IsAbs(p.KnowledgeRoot))
}

type roleRepository interface {
	Roles(context.Context) (map[string]string, error)
	SaveRoles(context.Context, map[string]string, bool) error
}

func (r *Registry) Roles(ctx context.Context, records map[string]string, importing bool) (map[string]string, error) {
	repository, ok := r.repository.(roleRepository)
	if !ok {
		return nil, apperr.IssueExecutionFailed
	}
	for name := range records {
		if strings.TrimSpace(name) != name || name == "" || len(name) > 128 || name == "__proto__" || name == "constructor" || name == "prototype" {
			return nil, apperr.IssueInvalid
		}
	}
	if len(records) > 0 {
		if err := repository.SaveRoles(ctx, records, importing); err != nil {
			r.log.Error(err, "save roles")
			return nil, apperr.IssueExecutionFailed
		}
	}
	return repository.Roles(ctx)
}

type globalKnowledgeRepository interface {
	GlobalKnowledge(context.Context, string) (map[string]string, error)
	SaveGlobalKnowledge(context.Context, string, map[string]string, bool) error
}

func (r *Registry) GlobalKnowledge(ctx context.Context, kind string, records map[string]string, importing bool) (map[string]string, error) {
	repository, ok := r.repository.(globalKnowledgeRepository)
	if !ok {
		return nil, apperr.IssueExecutionFailed
	}
	if kind != "DOCUMENT" && kind != "DRAFT" {
		return nil, apperr.IssueInvalid
	}
	for name := range records {
		if strings.TrimSpace(name) == "" || name == "__proto__" || name == "constructor" || name == "prototype" {
			return nil, apperr.IssueInvalid
		}
	}
	if len(records) > 0 {
		if err := repository.SaveGlobalKnowledge(ctx, kind, records, importing); err != nil {
			r.log.Error(err, "save global knowledge")
			return nil, apperr.IssueExecutionFailed
		}
	}
	return repository.GlobalKnowledge(ctx, kind)
}

type knowledgeSourceRepository interface {
	KnowledgeSource(context.Context) (map[string]string, error)
	SaveKnowledgeSource(context.Context, map[string]string, bool) error
}

func (r *Registry) KnowledgeSource(ctx context.Context, source map[string]string, importing bool) (map[string]string, error) {
	repository, ok := r.repository.(knowledgeSourceRepository)
	if !ok {
		return nil, apperr.IssueExecutionFailed
	}
	if len(source) > 0 {
		if !filepath.IsAbs(source["root"]) {
			return nil, apperr.IssueInvalid
		}
		if err := repository.SaveKnowledgeSource(ctx, source, importing); err != nil {
			r.log.Error(err, "save knowledge source")
			return nil, apperr.IssueExecutionFailed
		}
	}
	return repository.KnowledgeSource(ctx)
}

type desktopSettingsRepository interface {
	DesktopSettings(context.Context) (map[string]float64, error)
	SaveDesktopSettings(context.Context, map[string]float64, bool) error
}

func (r *Registry) DesktopSettings(ctx context.Context, settings map[string]float64, importing bool) (map[string]float64, error) {
	repository, ok := r.repository.(desktopSettingsRepository)
	if !ok {
		return nil, apperr.IssueExecutionFailed
	}
	if len(settings) > 0 {
		approval, hasApproval := settings["approval"]
		budget, hasBudget := settings["budget"]
		if !hasApproval || !hasBudget || (approval != 0 && approval != 1) || budget < 0 || math.IsNaN(budget) || math.IsInf(budget, 0) {
			return nil, apperr.IssueInvalid
		}
		if err := repository.SaveDesktopSettings(ctx, settings, importing); err != nil {
			r.log.Error(err, "save desktop settings")
			return nil, apperr.IssueExecutionFailed
		}
	}
	return repository.DesktopSettings(ctx)
}
