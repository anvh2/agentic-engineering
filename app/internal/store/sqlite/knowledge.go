package sqlite

import (
	"context"
	"database/sql"
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	knowledgemodel "github.com/anvh2/agentic-engineering/app/internal/service/knowledge/model"
)

// sourceRow is the only key of knowledge_source.
const sourceRow = 1

// replaceContent makes a create overwrite the content of an existing document.
var replaceContent = clause.OnConflict{
	Columns:   []clause.Column{{Name: "kind"}, {Name: "name"}},
	DoUpdates: clause.AssignmentColumns([]string{"content"}),
}

// replaceSource makes a create overwrite the selected source.
var replaceSource = clause.OnConflict{
	Columns:   []clause.Column{{Name: "id"}},
	DoUpdates: clause.AssignmentColumns([]string{"root", "repository", "ref", "manifest"}),
}

// GlobalKnowledge returns the global documents of one kind by name.
func (s *Store) GlobalKnowledge(ctx context.Context, kind knowledgemodel.Kind) (map[string]string, error) {
	var rows []knowledgemodel.Document
	if err := knowledgemodel.NewDocumentQuerySet(ctx, s.orm).KindEq(kind).OrderAscByName().All(&rows); err != nil {
		return nil, err
	}
	documents := make(map[string]string, len(rows))
	for _, row := range rows {
		documents[row.Name] = row.Content
	}
	return documents, nil
}

// SaveGlobalKnowledge stores the documents of one kind in one transaction.
func (s *Store) SaveGlobalKnowledge(ctx context.Context, kind knowledgemodel.Kind, documents map[string]string) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx).WithContext(ctx).Clauses(replaceContent)
		for name, content := range documents {
			document := knowledgemodel.Document{Kind: kind, Name: name, Content: content}
			if err := document.Create(db); err != nil {
				return err
			}
		}
		return nil
	})
}

// DeleteGlobalKnowledge removes one document; removing a missing one succeeds.
func (s *Store) DeleteGlobalKnowledge(ctx context.Context, kind knowledgemodel.Kind, name string) error {
	return knowledgemodel.NewDocumentQuerySet(ctx, s.orm).KindEq(kind).NameEq(name).Delete()
}

// KnowledgeSource returns the selected knowledge source, zero when none is.
func (s *Store) KnowledgeSource(ctx context.Context) (knowledgemodel.Source, error) {
	var source knowledgemodel.Source
	err := knowledgemodel.NewSourceQuerySet(ctx, s.orm).IDEq(sourceRow).One(&source)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return knowledgemodel.Source{}, nil
	}
	return source, err
}

// SaveKnowledgeSource records the selected knowledge source.
func (s *Store) SaveKnowledgeSource(ctx context.Context, source knowledgemodel.Source) error {
	return putKnowledgeSource(s.orm.WithContext(ctx), source)
}

func putKnowledgeSource(db *gorm.DB, source knowledgemodel.Source) error {
	source.ID = sourceRow
	return source.Create(db.Clauses(replaceSource))
}
