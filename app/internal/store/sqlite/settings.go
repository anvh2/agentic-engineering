package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"

	configuration "github.com/anvh2/agentic-engineering/app/internal/service/configuration/model"
)

// Keys of the settings table: one JSON document per category.
const (
	desktopSettingsKey = "desktop"
	harnessPathsKey    = "harness_paths"
	selectedProjectKey = "selected_project"
)

// queryer is the read side of *sql.DB and *sql.Tx.
type queryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// execer is the write side of *sql.DB and *sql.Tx.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// readSetting decodes the document stored under key into value and reports
// whether one was stored.
func readSetting(ctx context.Context, db queryer, key string, value any) (bool, error) {
	var document string
	err := db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&document)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal([]byte(document), value)
}

// writeSetting stores value as the document of key.
func writeSetting(ctx context.Context, db execer, key string, value any) error {
	document, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO settings(key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, string(document))
	return err
}

// DesktopSettings returns the stored settings; an installation that saved
// nothing gets the defaults.
func (s *Store) DesktopSettings(ctx context.Context) (configuration.DesktopSettings, error) {
	settings := configuration.DefaultDesktopSettings()
	if _, err := readSetting(ctx, s.db, desktopSettingsKey, &settings); err != nil {
		return configuration.DesktopSettings{}, err
	}
	// Every budget is in one currency, which is therefore not stored.
	settings.Currency = configuration.CurrencyUSD
	return settings, nil
}

// SaveDesktopSettings stores the budget, profile and knowledge loading.
func (s *Store) SaveDesktopSettings(ctx context.Context, settings configuration.DesktopSettings) error {
	settings.BudgetEnforcement, settings.NativeProfile, settings.KnowledgeLoading = settings.Enforcement(), settings.Profile(), settings.Loading()
	return writeSetting(ctx, s.db, desktopSettingsKey, settings)
}

// HarnessPaths returns the configured native executables by harness name.
func (s *Store) HarnessPaths(ctx context.Context) (map[string]string, error) {
	paths := map[string]string{}
	if _, err := readSetting(ctx, s.db, harnessPathsKey, &paths); err != nil {
		return nil, err
	}
	return paths, nil
}

// SaveHarnessPaths adds the given executables to the stored ones in one
// transaction.
func (s *Store) SaveHarnessPaths(ctx context.Context, paths map[string]string) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		stored := map[string]string{}
		if _, err := readSetting(ctx, tx, harnessPathsKey, &stored); err != nil {
			return err
		}
		maps.Copy(stored, paths)
		return writeSetting(ctx, tx, harnessPathsKey, stored)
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
		if _, err := tx.ExecContext(ctx, `DELETE FROM settings WHERE key = ?`, selectedProjectKey); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO settings(key, value)
			SELECT ?, json_quote(uid) FROM projects WHERE uid = ?`, selectedProjectKey, project)
		return err
	})
}
