package sqlite

import (
	"context"
	"database/sql"
	"strconv"
	"strings"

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

// DesktopSettings returns the stored settings; an installation that saved
// nothing gets the defaults.
func (s *Coordination) DesktopSettings(ctx context.Context) (configuration.DesktopSettings, error) {
	settings := configuration.DefaultDesktopSettings()
	rows, err := s.db.QueryContext(ctx, `SELECT key, value FROM settings WHERE key IN (?, ?, ?, ?)`,
		settingBudgetCents, settingBudgetEnforcement, settingNativeProfile, settingKnowledgeLoading)
	if err != nil {
		return configuration.DesktopSettings{}, err
	}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return configuration.DesktopSettings{}, finishRows(rows, "read settings", err)
		}
		switch key {
		case settingBudgetCents:
			cents, err := strconv.ParseInt(value, 10, 64)
			if err != nil {
				return configuration.DesktopSettings{}, finishRows(rows, "read budget setting", err)
			}
			settings.BudgetCents = cents
		case settingBudgetEnforcement:
			settings.BudgetEnforcement = value
		case settingNativeProfile:
			settings.NativeProfile = value
		case settingKnowledgeLoading:
			settings.KnowledgeLoading = value
		}
	}
	if err := finishRows(rows, "close settings", rows.Err()); err != nil {
		return configuration.DesktopSettings{}, err
	}
	return settings, nil
}

// SaveDesktopSettings stores all four values in one transaction.
func (s *Coordination) SaveDesktopSettings(ctx context.Context, settings configuration.DesktopSettings) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		for key, value := range map[string]string{
			settingBudgetCents:       strconv.FormatInt(settings.BudgetCents, 10),
			settingBudgetEnforcement: settings.Enforcement(),
			settingNativeProfile:     settings.Profile(),
			settingKnowledgeLoading:  settings.Loading(),
		} {
			if err := putSetting(ctx, tx, key, value); err != nil {
				return err
			}
		}
		return nil
	})
}

// HarnessPaths returns the configured native executables by harness name.
func (s *Coordination) HarnessPaths(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key, value FROM settings WHERE key LIKE 'harness.%' ORDER BY key`)
	if err != nil {
		return nil, err
	}
	paths := make(map[string]string)
	for rows.Next() {
		var key, path string
		if err := rows.Scan(&key, &path); err != nil {
			return nil, finishRows(rows, "read harness settings", err)
		}
		paths[strings.TrimSuffix(strings.TrimPrefix(key, harnessSettingPrefix), harnessSettingSuffix)] = path
	}
	return paths, finishRows(rows, "close harness settings", rows.Err())
}

// SaveHarnessPaths stores the given harnesses in one transaction.
func (s *Coordination) SaveHarnessPaths(ctx context.Context, paths map[string]string) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		for harness, path := range paths {
			if err := putSetting(ctx, tx, harnessSettingPrefix+harness+harnessSettingSuffix, path); err != nil {
				return err
			}
		}
		return nil
	})
}

// SelectedProject returns the project the Director last selected, or "".
func (s *Coordination) SelectedProject(ctx context.Context) (string, error) {
	var value string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, settingSelectedProject).Scan(&value)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return value, err
}

// SaveSelectedProject records the Director's project selection.
func (s *Coordination) SaveSelectedProject(ctx context.Context, project string) error {
	return putSetting(ctx, s.db, settingSelectedProject, project)
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func putSetting(ctx context.Context, db execer, key, value string) error {
	_, err := db.ExecContext(ctx, `INSERT INTO settings(key, value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`, key, value, utcNow())
	return err
}
