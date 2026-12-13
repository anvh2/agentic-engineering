package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	knowledgemodel "github.com/anvh2/agentic-engineering/app/internal/service/knowledge/model"
)

// The row of the knowledge table that is not a document.
const (
	sourceType = "SOURCE"
	sourceName = "selected"
)

// knowledgeUpsert makes a write replace the content of an existing document.
var knowledgeUpsert = clause.OnConflict{
	Columns:   []clause.Column{{Name: "type"}, {Name: "name"}},
	DoUpdates: clause.AssignmentColumns([]string{"content"}),
}

// GlobalKnowledge returns the global documents of one kind by name.
func (s *Store) GlobalKnowledge(ctx context.Context, kind knowledgemodel.Kind) (map[string]string, error) {
	var records []knowledgemodel.Document
	if err := knowledgemodel.NewDocumentQuerySet(ctx, s.orm).TypeEq(string(kind)).OrderAscByName().All(&records); err != nil {
		return nil, err
	}
	documents := make(map[string]string, len(records))
	for _, record := range records {
		documents[record.Name] = record.Content
	}
	return documents, nil
}

// SaveGlobalKnowledge stores the documents of one kind in one transaction.
func (s *Store) SaveGlobalKnowledge(ctx context.Context, kind knowledgemodel.Kind, documents map[string]string) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		for name, content := range documents {
			record := knowledgemodel.Document{Type: string(kind), Name: name, Content: content}
			if err := record.Create(db.WithContext(ctx).Clauses(knowledgeUpsert)); err != nil {
				return err
			}
		}
		return nil
	})
}

// DeleteGlobalKnowledge removes one document; removing a missing one succeeds.
func (s *Store) DeleteGlobalKnowledge(ctx context.Context, kind knowledgemodel.Kind, name string) error {
	return knowledgemodel.NewDocumentQuerySet(ctx, s.orm).TypeEq(string(kind)).NameEq(name).Delete()
}

// KnowledgeSource returns the selected knowledge source, zero when none is.
func (s *Store) KnowledgeSource(ctx context.Context) (knowledgemodel.Source, error) {
	var record knowledgemodel.Document
	err := knowledgemodel.NewDocumentQuerySet(ctx, s.orm).TypeEq(sourceType).NameEq(sourceName).One(&record)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return knowledgemodel.Source{}, nil
	}
	if err != nil {
		return knowledgemodel.Source{}, err
	}
	var source knowledgemodel.Source
	return source, json.Unmarshal([]byte(record.Content), &source)
}

// SaveKnowledgeSource records the selected knowledge source.
func (s *Store) SaveKnowledgeSource(ctx context.Context, source knowledgemodel.Source) error {
	return putKnowledgeSource(ctx, s.orm, source)
}

func putKnowledgeSource(ctx context.Context, db *gorm.DB, source knowledgemodel.Source) error {
	content, err := json.Marshal(source)
	if err != nil {
		return err
	}
	record := knowledgemodel.Document{Type: sourceType, Name: sourceName, Content: string(content)}
	return record.Create(db.WithContext(ctx).Clauses(knowledgeUpsert))
}
