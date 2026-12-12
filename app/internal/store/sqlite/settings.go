package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	configuration "github.com/anvh2/agentic-engineering/app/internal/service/configuration/model"
)

// Keys of the settings table; the table's CHECK constraint holds the same closed set.
const (
	settingBudgetCents       = "budget_cents"
	settingBudgetEnforcement = "budget_enforcement"
	settingNativeProfile     = "native_profile"
	settingKnowledgeLoading  = "knowledge_loading"
	settingSelectedProject   = "selected_project"
	harnessSettingPrefix     = "harness."
	harnessSettingSuffix     = ".executable_path"
)

// replaceSetting makes a create overwrite the value of an existing setting.
var replaceSetting = clause.OnConflict{
	Columns:   []clause.Column{{Name: "key"}},
	DoUpdates: clause.AssignmentColumns([]string{"value", "updated_at"}),
}

// DesktopSettings returns the stored settings; an installation that saved
// nothing gets the defaults.
func (s *Store) DesktopSettings(ctx context.Context) (configuration.DesktopSettings, error) {
	settings := configuration.DefaultDesktopSettings()
	var rows []configuration.Setting
	err := configuration.NewSettingQuerySet(ctx, s.orm).
		KeyIn(settingBudgetCents, settingBudgetEnforcement, settingNativeProfile, settingKnowledgeLoading).
		All(&rows)
	if err != nil {
		return configuration.DesktopSettings{}, err
	}
	for _, row := range rows {
		switch row.Key {
		case settingBudgetCents:
			cents, err := strconv.ParseInt(row.Value, 10, 64)
			if err != nil {
				return configuration.DesktopSettings{}, fmt.Errorf("read budget setting: %w", err)
			}
			settings.BudgetCents = cents
		case settingBudgetEnforcement:
			settings.BudgetEnforcement = row.Value
		case settingNativeProfile:
			settings.NativeProfile = row.Value
		case settingKnowledgeLoading:
			settings.KnowledgeLoading = row.Value
		}
	}
	return settings, nil
}

// SaveDesktopSettings stores all four values in one transaction.
func (s *Store) SaveDesktopSettings(ctx context.Context, settings configuration.DesktopSettings) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx).WithContext(ctx)
		for key, value := range map[string]string{
			settingBudgetCents:       strconv.FormatInt(settings.BudgetCents, 10),
			settingBudgetEnforcement: settings.Enforcement(),
			settingNativeProfile:     settings.Profile(),
			settingKnowledgeLoading:  settings.Loading(),
		} {
			if err := putSetting(db, key, value); err != nil {
				return err
			}
		}
		return nil
	})
}

// HarnessPaths returns the configured native executables by harness name.
func (s *Store) HarnessPaths(ctx context.Context) (map[string]string, error) {
	var rows []configuration.Setting
	if err := configuration.NewSettingQuerySet(ctx, s.orm).KeyLike(harnessSettingPrefix + "%").OrderAscByKey().All(&rows); err != nil {
		return nil, err
	}
	paths := make(map[string]string, len(rows))
	for _, row := range rows {
		paths[strings.TrimSuffix(strings.TrimPrefix(row.Key, harnessSettingPrefix), harnessSettingSuffix)] = row.Value
	}
	return paths, nil
}

// SaveHarnessPaths stores the given harnesses in one transaction.
func (s *Store) SaveHarnessPaths(ctx context.Context, paths map[string]string) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx).WithContext(ctx)
		for harness, path := range paths {
			if err := putSetting(db, harnessSettingPrefix+harness+harnessSettingSuffix, path); err != nil {
				return err
			}
		}
		return nil
	})
}

// SelectedProject returns the project the Director last selected, or "".
func (s *Store) SelectedProject(ctx context.Context) (string, error) {
	var row configuration.Setting
	err := configuration.NewSettingQuerySet(ctx, s.orm).KeyEq(settingSelectedProject).One(&row)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", nil
	}
	return row.Value, err
}

// SaveSelectedProject records the Director's project selection.
func (s *Store) SaveSelectedProject(ctx context.Context, project string) error {
	return putSetting(s.orm.WithContext(ctx), settingSelectedProject, project)
}

func putSetting(db *gorm.DB, key, value string) error {
	setting := configuration.Setting{Key: key, Value: value, UpdatedAt: utcNow()}
	return setting.Create(db.Clauses(replaceSetting))
}
