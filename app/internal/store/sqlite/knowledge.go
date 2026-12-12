package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	knowledgemodel "github.com/anvh2/agentic-engineering/app/internal/service/knowledge/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// replaceContent makes a create overwrite the content of an existing record.
var replaceContent = clause.OnConflict{
	Columns:   []clause.Column{{Name: "kind"}, {Name: "name"}},
	DoUpdates: clause.AssignmentColumns([]string{"content"}),
}

// GlobalKnowledge returns the global records of one kind by name.
func (s *Store) GlobalKnowledge(ctx context.Context, kind string) (map[string]string, error) {
	var rows []knowledgemodel.Record
	if err := knowledgemodel.NewRecordQuerySet(ctx, s.orm).KindEq(kind).OrderAscByName().All(&rows); err != nil {
		return nil, err
	}
	records := make(map[string]string, len(rows))
	for _, row := range rows {
		records[row.Name] = row.Content
	}
	return records, nil
}

// SaveGlobalKnowledge stores the records of one kind in one transaction.
func (s *Store) SaveGlobalKnowledge(ctx context.Context, kind string, records map[string]string) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx).WithContext(ctx).Clauses(replaceContent)
		for name, content := range records {
			record := knowledgemodel.Record{Kind: kind, Name: name, Content: content}
			if err := record.Create(db); err != nil {
				return err
			}
		}
		return nil
	})
}

// DeleteGlobalKnowledge removes one record; removing a missing one succeeds.
func (s *Store) DeleteGlobalKnowledge(ctx context.Context, kind, name string) error {
	return knowledgemodel.NewRecordQuerySet(ctx, s.orm).KindEq(kind).NameEq(name).Delete()
}

// KnowledgeSource returns the selected knowledge source, or an empty map.
func (s *Store) KnowledgeSource(ctx context.Context) (map[string]string, error) {
	var record knowledgemodel.Record
	err := knowledgemodel.NewRecordQuerySet(ctx, s.orm).
		KindEq(knowledgemodel.SourceKind).
		NameEq(knowledgemodel.SourceName).
		One(&record)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	source := map[string]string{}
	if err := json.Unmarshal([]byte(record.Content), &source); err != nil {
		return nil, err
	}
	return source, nil
}

// SaveKnowledgeSource records the selected knowledge source.
func (s *Store) SaveKnowledgeSource(ctx context.Context, source map[string]string) error {
	return putKnowledgeSource(s.orm.WithContext(ctx), source)
}

func putKnowledgeSource(db *gorm.DB, source map[string]string) error {
	content, err := json.Marshal(map[string]string{
		"root": source["root"], "repository": source["repository"], "ref": source["ref"], "manifest": source["manifest"],
	})
	if err != nil {
		return err
	}
	record := knowledgemodel.Record{
		Kind:    knowledgemodel.SourceKind,
		Name:    knowledgemodel.SourceName,
		Content: string(content),
	}
	return record.Create(db.Clauses(replaceContent))
}
