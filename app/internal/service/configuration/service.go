// Package configuration owns the Director's application settings: the
// execution budget, native profile and knowledge loading mode, the native
// executable choices and the selected project.
package configuration

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	model "github.com/anvh2/agentic-engineering/app/internal/service/configuration/model"
)

const (
	harnessClaude     = "Claude"
	harnessCodex      = "Codex"
	maxExecutablePath = 4096
)

// Store persists the settings.
type Store interface {
	DesktopSettings(context.Context) (model.DesktopSettings, error)
	SaveDesktopSettings(context.Context, model.DesktopSettings) error
	HarnessPaths(context.Context) (map[string]string, error)
	SaveHarnessPaths(context.Context, map[string]string) error
	SelectedProject(context.Context) (string, error)
	SaveSelectedProject(context.Context, string) error
}

// Service validates and stores settings.
type Service struct {
	store Store
	log   logr.Logger
}

// New returns a Service over store.
func New(store Store, log logr.Logger) *Service {
	return &Service{store: store, log: log}
}

// DesktopSettings saves the given settings when save is set and returns the
// stored ones. Empty fields take their defaults before validation.
func (s *Service) DesktopSettings(ctx context.Context, settings model.DesktopSettings, save bool) (model.DesktopSettings, error) {
	if save {
		defaults := model.DefaultDesktopSettings()
		if settings.Currency == "" {
			settings.Currency = defaults.Currency
		}
		if settings.BudgetEnforcement == "" {
			settings.BudgetEnforcement = defaults.BudgetEnforcement
		}
		if settings.NativeProfile == "" {
			settings.NativeProfile = defaults.NativeProfile
		}
		if settings.KnowledgeLoading == "" {
			settings.KnowledgeLoading = defaults.KnowledgeLoading
		}
		if settings.KnowledgeLoading != model.KnowledgeManifestFirst && settings.KnowledgeLoading != model.KnowledgeFullBootstrap {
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
		if err := s.store.SaveDesktopSettings(ctx, settings); err != nil {
			s.log.Error(err, "save desktop settings")
			return model.DesktopSettings{}, erp.IssueExecutionFailed
		}
	}
	return s.store.DesktopSettings(ctx)
}

// HarnessPaths saves any given executable choices and returns all of them.
func (s *Service) HarnessPaths(ctx context.Context, paths map[string]string) (map[string]string, error) {
	for harness, path := range paths {
		known := harness == harnessClaude || harness == harnessCodex
		usable := path == "" || filepath.IsAbs(path) || strings.HasPrefix(path, "~/")
		if !known || !usable || len(path) > maxExecutablePath {
			return nil, erp.Invalid(erp.HarnessPathInvalid)
		}
	}
	if len(paths) > 0 {
		if err := s.store.SaveHarnessPaths(ctx, paths); err != nil {
			s.log.Error(err, "save harness settings")
			return nil, erp.IssueExecutionFailed
		}
	}
	saved, err := s.store.HarnessPaths(ctx)
	if err != nil {
		s.log.Error(err, "read harness settings")
		return nil, erp.IssueExecutionFailed
	}
	return saved, nil
}

// SelectedProject saves the Director's project selection when asked, and
// returns the stored one.
func (s *Service) SelectedProject(ctx context.Context, project string, save bool) (string, error) {
	if save {
		if project == "" || len(project) > 128 {
			return "", erp.IssueInvalid
		}
		if err := s.store.SaveSelectedProject(ctx, project); err != nil {
			s.log.Error(err, "save selected project")
			return "", erp.IssueExecutionFailed
		}
	}
	saved, err := s.store.SelectedProject(ctx)
	if err != nil {
		s.log.Error(err, "read selected project")
		return "", erp.IssueExecutionFailed
	}
	return saved, nil
}
