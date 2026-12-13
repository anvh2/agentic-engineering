package sqlite

import (
	"context"
	"database/sql"
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	configuration "github.com/anvh2/agentic-engineering/app/internal/service/configuration/model"
)

// settingsRow is the only key of desktop_settings.
const settingsRow = 1

// replaceSettings makes a create overwrite the saved values and leave the
// project selection as it is.
var replaceSettings = clause.OnConflict{
	Columns:   []clause.Column{{Name: "id"}},
	DoUpdates: clause.AssignmentColumns([]string{"budget_cents", "budget_enforcement", "native_profile", "knowledge_loading"}),
}

// replaceExecutable makes a create overwrite a harness's chosen executable.
var replaceExecutable = clause.OnConflict{
	Columns:   []clause.Column{{Name: "harness"}},
	DoUpdates: clause.AssignmentColumns([]string{"executable_path"}),
}

// DesktopSettings returns the stored settings; an installation that saved
// nothing gets the defaults.
func (s *Store) DesktopSettings(ctx context.Context) (configuration.DesktopSettings, error) {
	var settings configuration.DesktopSettings
	err := configuration.NewDesktopSettingsQuerySet(ctx, s.orm).IDEq(settingsRow).One(&settings)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return configuration.DefaultDesktopSettings(), nil
	}
	if err != nil {
		return configuration.DesktopSettings{}, err
	}
	// The key and the currency are storage details; a caller sees neither.
	settings.ID, settings.Currency = 0, configuration.CurrencyUSD
	return settings, nil
}

// SaveDesktopSettings stores the budget, profile and knowledge loading.
func (s *Store) SaveDesktopSettings(ctx context.Context, settings configuration.DesktopSettings) error {
	settings.ID, settings.SelectedProjectID = settingsRow, nil
	settings.BudgetEnforcement, settings.NativeProfile, settings.KnowledgeLoading = settings.Enforcement(), settings.Profile(), settings.Loading()
	return settings.Create(s.orm.WithContext(ctx).Clauses(replaceSettings))
}

// HarnessPaths returns the configured native executables by harness name.
func (s *Store) HarnessPaths(ctx context.Context) (map[string]string, error) {
	var rows []configuration.HarnessSetting
	if err := configuration.NewHarnessSettingQuerySet(ctx, s.orm).OrderAscByHarness().All(&rows); err != nil {
		return nil, err
	}
	paths := make(map[string]string, len(rows))
	for _, row := range rows {
		paths[row.Harness] = row.ExecutablePath
	}
	return paths, nil
}

// SaveHarnessPaths stores the given harnesses in one transaction.
func (s *Store) SaveHarnessPaths(ctx context.Context, paths map[string]string) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx).WithContext(ctx).Clauses(replaceExecutable)
		for harness, path := range paths {
			setting := configuration.HarnessSetting{Harness: harness, ExecutablePath: path}
			if err := setting.Create(db); err != nil {
				return err
			}
		}
		return nil
	})
}

// SelectedProject returns the project the Director last selected, or "".
func (s *Store) SelectedProject(ctx context.Context) (string, error) {
	var uid string
	err := s.db.QueryRowContext(ctx, `SELECT coalesce(p.uid, '') FROM desktop_settings d
		LEFT JOIN projects p ON p.id = d.selected_project_id WHERE d.id = ?`, settingsRow).Scan(&uid)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return uid, err
}

// SaveSelectedProject records the Director's project selection. Anything that
// is not a stored project, "all" among them, means every project.
func (s *Store) SaveSelectedProject(ctx context.Context, project string) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO desktop_settings(id, selected_project_id)
			VALUES (?, (SELECT id FROM projects WHERE uid = ?))
			ON CONFLICT(id) DO UPDATE SET selected_project_id = excluded.selected_project_id`, settingsRow, project)
		return err
	})
}
