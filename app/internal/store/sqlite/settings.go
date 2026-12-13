package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	configuration "github.com/anvh2/agentic-engineering/app/internal/service/configuration/model"
)

// Keys of the settings table: one JSON document per category.
const (
	desktopSettingsKey = "desktop"
	harnessPathsKey    = "harness_paths"
	selectedProjectKey = "selected_project"
)

// settingUpsert makes a write replace the document of an existing key.
var settingUpsert = clause.OnConflict{
	Columns:   []clause.Column{{Name: "key"}},
	DoUpdates: clause.AssignmentColumns([]string{"value"}),
}

// readSetting decodes the document stored under key into value and reports
// whether one was stored.
func readSetting(ctx context.Context, db *gorm.DB, key string, value any) (bool, error) {
	var record configuration.Setting
	err := configuration.NewSettingQuerySet(ctx, db).KeyEq(key).One(&record)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal([]byte(record.Value), value)
}

// writeSetting stores value as the document of key.
func writeSetting(ctx context.Context, db *gorm.DB, key string, value any) error {
	document, err := json.Marshal(value)
	if err != nil {
		return err
	}
	record := configuration.Setting{Key: key, Value: string(document)}
	return record.Create(db.WithContext(ctx).Clauses(settingUpsert))
}

// DesktopSettings returns the stored settings; an installation that saved
// nothing gets the defaults.
func (s *Store) DesktopSettings(ctx context.Context) (configuration.DesktopSettings, error) {
	settings := configuration.DefaultDesktopSettings()
	if _, err := readSetting(ctx, s.orm, desktopSettingsKey, &settings); err != nil {
		return configuration.DesktopSettings{}, err
	}
	// Every budget is in one currency, which is therefore not stored.
	settings.Currency = configuration.CurrencyUSD
	return settings, nil
}

// SaveDesktopSettings stores the budget, profile and knowledge loading.
func (s *Store) SaveDesktopSettings(ctx context.Context, settings configuration.DesktopSettings) error {
	settings.BudgetEnforcement, settings.NativeProfile, settings.KnowledgeLoading = settings.Enforcement(), settings.Profile(), settings.Loading()
	return writeSetting(ctx, s.orm, desktopSettingsKey, settings)
}

// HarnessPaths returns the configured native executables by harness name.
func (s *Store) HarnessPaths(ctx context.Context) (map[string]string, error) {
	paths := map[string]string{}
	if _, err := readSetting(ctx, s.orm, harnessPathsKey, &paths); err != nil {
		return nil, err
	}
	return paths, nil
}

// SaveHarnessPaths adds the given executables to the stored ones in one
// transaction.
func (s *Store) SaveHarnessPaths(ctx context.Context, paths map[string]string) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		stored := map[string]string{}
		if _, err := readSetting(ctx, db, harnessPathsKey, &stored); err != nil {
			return err
		}
		maps.Copy(stored, paths)
		return writeSetting(ctx, db, harnessPathsKey, stored)
	})
}

// SelectedProject returns the project the Director last selected, or "" when
// none is selected or the selected project no longer exists.
func (s *Store) SelectedProject(ctx context.Context) (string, error) {
	var uid string
	err := s.db.QueryRowContext(ctx, `SELECT p.uid FROM settings s
		JOIN projects p ON p.uid = json_extract(s.value, '$') WHERE s.key = ?`, selectedProjectKey).Scan(&uid)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return uid, err
}

// SaveSelectedProject records the Director's project selection. Anything that
// is not a stored project, "all" among them, means every project.
func (s *Store) SaveSelectedProject(ctx context.Context, project string) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		if err := configuration.NewSettingQuerySet(ctx, bind(tx)).KeyEq(selectedProjectKey).Delete(); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO settings(key, value)
			SELECT ?, json_quote(uid) FROM projects WHERE uid = ?`, selectedProjectKey, project)
		return err
	})
}
