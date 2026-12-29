package configuration

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"github.com/go-logr/logr"

	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

const maxExecutablePath = 4096

type Service interface {
	SaveDesktop(ctx context.Context, desktop models.DesktopSettings) (models.Settings, error)
	// SaveClaudeIsolation stores the Owner's choice for how far Antra narrows
	// a Claude session. It applies to sessions started afterwards; a live
	// session keeps the set it started under.
	SaveClaudeIsolation(ctx context.Context, mode models.ClaudeIsolation, levers []string) (models.Settings, error)
	// SaveLaunchPolicy stores two Owner policies. requireExclusions makes a
	// role's saved skill exclusions requirements (a turn on a harness that
	// cannot enforce them is refused) instead of preferences (reported as not
	// applied). inlineChatKnowledge puts the mandatory knowledge in a chat
	// session's first message instead of leaving the agent to read it.
	SaveLaunchPolicy(ctx context.Context, requireExclusions, inlineChatKnowledge bool) (models.Settings, error)
	SaveHarnessPaths(ctx context.Context, paths map[models.Harness]string) (models.Settings, error)
	SelectProject(ctx context.Context, projectID int64) (models.Settings, error)
}

type Store interface {
	UpdateSettings(ctx context.Context, change func(*models.Settings) error) (models.Settings, error)
	Project(ctx context.Context, id int64) (projectapi.Project, error)
}

type service struct {
	store Store
	log   logr.Logger
}

func New(store Store, log logr.Logger) Service {
	return &service{store: store, log: log}
}

func (s *service) SaveDesktop(ctx context.Context, desktop models.DesktopSettings) (models.Settings, error) {
	logger := s.log.WithName("Configuration.SaveDesktop")
	defaults := models.DefaultDesktopSettings()
	if desktop.Currency == "" {
		desktop.Currency = defaults.Currency
	}
	if desktop.BudgetEnforcement == "" {
		desktop.BudgetEnforcement = defaults.BudgetEnforcement
	}
	if desktop.NativeProfile == "" {
		desktop.NativeProfile = defaults.NativeProfile
	}
	if desktop.KnowledgeLoading == "" {
		desktop.KnowledgeLoading = defaults.KnowledgeLoading
	}
	if desktop.KnowledgeLoading != models.KnowledgeLoadingManifestFirst && desktop.KnowledgeLoading != models.KnowledgeLoadingFullBootstrap {
		return models.Settings{}, erp.Invalid(erp.SettingInvalid)
	}
	if desktop.NativeProfile != models.NativeProfileNative && desktop.NativeProfile != models.NativeProfileLean {
		return models.Settings{}, erp.Invalid(erp.SettingInvalid)
	}
	if desktop.BudgetEnforcement != models.BudgetEnforcementWarn && desktop.BudgetEnforcement != models.BudgetEnforcementHard {
		return models.Settings{}, erp.Invalid(erp.SettingInvalid)
	}
	if desktop.Currency != models.CurrencyUSD {
		return models.Settings{}, erp.Invalid(erp.SettingInvalid)
	}
	if desktop.BudgetCents < 0 || desktop.BudgetCents > models.MaxBudgetCents {
		return models.Settings{}, erp.Invalid(erp.BudgetInvalid)
	}
	saved, err := s.store.UpdateSettings(ctx, func(settings *models.Settings) error {
		// The budget form does not carry the isolation choice; keep it.
		desktop.ClaudeIsolation = settings.Metadata.Desktop.ClaudeIsolation
		desktop.ClaudeIsolationLevers = settings.Metadata.Desktop.ClaudeIsolationLevers
		desktop.RequireSkillExclusions = settings.Metadata.Desktop.RequireSkillExclusions
		desktop.InlineChatKnowledge = settings.Metadata.Desktop.InlineChatKnowledge
		settings.Metadata.Desktop = desktop
		return nil
	})
	if err != nil {
		logger.Error(err, "Store.UpdateSettings")
		return models.Settings{}, erp.Internal
	}
	return saved, nil
}

func (s *service) SaveClaudeIsolation(ctx context.Context, mode models.ClaudeIsolation, levers []string) (models.Settings, error) {
	logger := s.log.WithName("Configuration.SaveClaudeIsolation")
	if mode == "" {
		mode = models.ClaudeIsolationOptimized
	}
	if mode != models.ClaudeIsolationCustom {
		levers = nil
	}
	choice := agent.SettingsOf(models.DesktopSettings{ClaudeIsolation: mode, ClaudeIsolationLevers: levers}).Isolation
	if err := choice.Validate(); err != nil {
		return models.Settings{}, erp.Invalid(erp.SettingInvalid)
	}
	saved, err := s.store.UpdateSettings(ctx, func(settings *models.Settings) error {
		settings.Metadata.Desktop.ClaudeIsolation = mode
		settings.Metadata.Desktop.ClaudeIsolationLevers = slices.Compact(slices.Sorted(slices.Values(levers)))
		return nil
	})
	if err != nil {
		logger.Error(err, "Store.UpdateSettings")
		return models.Settings{}, erp.Internal
	}
	return saved, nil
}

func (s *service) SaveLaunchPolicy(ctx context.Context, requireExclusions, inlineChatKnowledge bool) (models.Settings, error) {
	logger := s.log.WithName("Configuration.SaveLaunchPolicy")
	saved, err := s.store.UpdateSettings(ctx, func(settings *models.Settings) error {
		settings.Metadata.Desktop.RequireSkillExclusions = requireExclusions
		settings.Metadata.Desktop.InlineChatKnowledge = inlineChatKnowledge
		return nil
	})
	if err != nil {
		logger.Error(err, "Store.UpdateSettings")
		return models.Settings{}, erp.Internal
	}
	return saved, nil
}

func (s *service) SaveHarnessPaths(ctx context.Context, paths map[models.Harness]string) (models.Settings, error) {
	logger := s.log.WithName("Configuration.SaveHarnessPaths")
	for harness, path := range paths {
		known := harness == models.HarnessClaude || harness == models.HarnessCodex
		usable := path == "" || filepath.IsAbs(path) || strings.HasPrefix(path, "~/")
		if !known || !usable || len(path) > maxExecutablePath {
			return models.Settings{}, erp.Invalid(erp.HarnessPathInvalid)
		}
	}
	saved, err := s.store.UpdateSettings(ctx, func(settings *models.Settings) error {
		merged := make(map[models.Harness]string, len(settings.Metadata.HarnessPaths)+len(paths))
		for harness, path := range settings.Metadata.HarnessPaths {
			merged[harness] = path
		}
		for harness, path := range paths {
			if path == "" {
				delete(merged, harness)
				continue
			}
			merged[harness] = path
		}
		settings.Metadata.HarnessPaths = merged
		return nil
	})
	if err != nil {
		logger.Error(err, "Store.UpdateSettings")
		return models.Settings{}, erp.Internal
	}
	return saved, nil
}

func (s *service) SelectProject(ctx context.Context, projectID int64) (models.Settings, error) {
	logger := s.log.WithName("Configuration.SelectProject")
	if projectID < 0 {
		return models.Settings{}, erp.IssueInvalid
	}
	var selected *int64
	if projectID > 0 {
		_, err := s.store.Project(ctx, projectID)
		if errors.Is(err, store.ErrMissing) {
			return models.Settings{}, erp.NotFound
		}
		if err != nil {
			logger.Error(err, "Store.Project")
			return models.Settings{}, erp.Internal
		}
		selected = &projectID
	}
	saved, err := s.store.UpdateSettings(ctx, func(settings *models.Settings) error {
		settings.ProjectID = selected
		return nil
	})
	if err != nil {
		logger.Error(err, "Store.UpdateSettings")
		return models.Settings{}, erp.Internal
	}
	return saved, nil
}
