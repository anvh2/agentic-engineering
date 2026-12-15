package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/anvh2/agentic-engineering/app/internal/models"
)

const settingsID = 1

func (s *Store) Settings(ctx context.Context) (models.Settings, error) {
	return readSettings(ctx, s.orm)
}

func (s *Store) UpdateSettings(ctx context.Context, change func(*models.Settings) error) (models.Settings, error) {
	var saved models.Settings
	err := withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		var err error
		saved, err = updateSettings(ctx, bind(tx), change)
		return err
	})
	return saved, err
}

func readSettings(ctx context.Context, db *gorm.DB) (models.Settings, error) {
	var settings models.Settings
	err := models.NewSettingsQuerySet(ctx, db).IDEq(settingsID).One(&settings)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return models.Settings{ID: settingsID, Metadata: models.SettingsMetadata{Desktop: models.DefaultDesktopSettings()}}, nil
	}
	if err != nil {
		return models.Settings{}, err
	}
	settings.Metadata.Desktop.Currency = models.CurrencyUSD
	return settings, nil
}

func updateSettings(ctx context.Context, db *gorm.DB, change func(*models.Settings) error) (models.Settings, error) {
	settings, err := readSettings(ctx, db)
	if err != nil {
		return models.Settings{}, err
	}
	if err := change(&settings); err != nil {
		return models.Settings{}, err
	}
	now := time.Now().UTC()
	settings.ID = settingsID
	settings.UpdatedAt = now
	stored := models.NewSettingsQuerySet(ctx, db).IDEq(settingsID)
	count, err := stored.Count()
	if err != nil {
		return models.Settings{}, err
	}
	if count == 0 {
		settings.CreatedAt = now
		return settings, settings.Create(db.WithContext(ctx))
	}
	columns := []string{"project_id", "metadata", "updated_at"}
	return settings, db.WithContext(ctx).Model(&settings).Select(columns).Updates(&settings).Error
}
