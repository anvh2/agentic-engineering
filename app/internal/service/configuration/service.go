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
	harnessClaude     = "CLAUDE"
	harnessCodex      = "CODEX"
	maxExecutablePath = 4096
)

type Store interface {
	DesktopSettings(context.Context) (model.DesktopSettings, error)
	SaveDesktopSettings(context.Context, model.DesktopSettings) error
	HarnessPaths(context.Context) (map[string]string, error)
	SaveHarnessPaths(context.Context, map[string]string) error
	SelectedProject(context.Context) (string, error)
	SaveSelectedProject(context.Context, string) error
}

type Service struct {
	store Store
	log   logr.Logger
}

func New(store Store, log logr.Logger) *Service {
	return &Service{store: store, log: log}
}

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
