package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"gorm.io/gorm"

	api "github.com/anvh2/agentic-engineering/app/api/team"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

func (s *Store) Knowledge(ctx context.Context, status models.KnowledgeStatus) ([]models.Knowledge, error) {
	var documents []models.Knowledge
	err := models.NewKnowledgeQuerySet(ctx, s.orm).StatusEq(status).OrderAscByName().All(&documents)
	return documents, err
}

func (s *Store) SaveKnowledge(ctx context.Context, status models.KnowledgeStatus, documents map[string]string) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		now := time.Now().UTC()
		for name, content := range documents {
			var stored models.Knowledge
			err := models.NewKnowledgeQuerySet(ctx, db).StatusEq(status).NameEq(name).One(&stored)
			if errors.Is(err, gorm.ErrRecordNotFound) {
				row := models.Knowledge{Name: name, Status: status, Content: content, CreatedAt: now, UpdatedAt: now}
				if err := row.Create(db.WithContext(ctx)); err != nil {
					return err
				}
				continue
			}
			if err != nil {
				return err
			}
			updater := models.NewKnowledgeQuerySet(ctx, db).IDEq(stored.ID).GetUpdater()
			if err := updater.SetContent(content).SetUpdatedAt(now).Update(); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) DeleteKnowledge(ctx context.Context, status models.KnowledgeStatus, name string) error {
	return models.NewKnowledgeQuerySet(ctx, s.orm).StatusEq(status).NameEq(name).Delete()
}

func (s *Store) SaveKnowledgeSourceAndRoles(ctx context.Context, source models.KnowledgeSource, from api.RoleSource, definitions []api.RoleDefinition) (api.RoleSyncResult, error) {
	result := api.RoleSyncResult{Conflicts: []string{}}
	err := withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		_, err := updateSettings(ctx, db, func(settings *models.Settings) error {
			settings.Metadata.KnowledgeSource = &source
			return nil
		})
		if err != nil {
			return err
		}
		result, err = syncRoles(ctx, db, from, definitions)
		return err
	})
	return result, err
}
