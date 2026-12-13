package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	knowledgemodel "github.com/anvh2/agentic-engineering/app/internal/service/knowledge/model"
)

// The row of the knowledge table that is not a document.
const (
	sourceType = "SOURCE"
	sourceName = "selected"
)

// GlobalKnowledge returns the global documents of one kind by name.
func (s *Store) GlobalKnowledge(ctx context.Context, kind knowledgemodel.Kind) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name, content FROM knowledge WHERE type = ? ORDER BY name`, string(kind))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	documents := map[string]string{}
	for rows.Next() {
		var name, content string
		if err := rows.Scan(&name, &content); err != nil {
			return nil, err
		}
		documents[name] = content
	}
	return documents, rows.Err()
}

// SaveGlobalKnowledge stores the documents of one kind in one transaction.
func (s *Store) SaveGlobalKnowledge(ctx context.Context, kind knowledgemodel.Kind, documents map[string]string) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		for name, content := range documents {
			if _, err := tx.ExecContext(ctx, `INSERT INTO knowledge(type, name, content) VALUES (?, ?, ?)
				ON CONFLICT(type, name) DO UPDATE SET content = excluded.content`, string(kind), name, content); err != nil {
				return err
			}
		}
		return nil
	})
}

// DeleteGlobalKnowledge removes one document; removing a missing one succeeds.
func (s *Store) DeleteGlobalKnowledge(ctx context.Context, kind knowledgemodel.Kind, name string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM knowledge WHERE type = ? AND name = ?`, string(kind), name)
	return err
}

// KnowledgeSource returns the selected knowledge source, zero when none is.
func (s *Store) KnowledgeSource(ctx context.Context) (knowledgemodel.Source, error) {
	var content string
	err := s.db.QueryRowContext(ctx, `SELECT content FROM knowledge WHERE type = ? AND name = ?`, sourceType, sourceName).Scan(&content)
	if errors.Is(err, sql.ErrNoRows) {
		return knowledgemodel.Source{}, nil
	}
	if err != nil {
		return knowledgemodel.Source{}, err
	}
	var source knowledgemodel.Source
	return source, json.Unmarshal([]byte(content), &source)
}

// SaveKnowledgeSource records the selected knowledge source.
func (s *Store) SaveKnowledgeSource(ctx context.Context, source knowledgemodel.Source) error {
	return putKnowledgeSource(ctx, s.db, source)
}

func putKnowledgeSource(ctx context.Context, db execer, source knowledgemodel.Source) error {
	content, err := json.Marshal(source)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO knowledge(type, name, content) VALUES (?, ?, ?)
		ON CONFLICT(type, name) DO UPDATE SET content = excluded.content`, sourceType, sourceName, string(content))
	return err
}
