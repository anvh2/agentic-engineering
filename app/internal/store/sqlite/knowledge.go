package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// Rows of the knowledge table: kind DOCUMENT and DRAFT hold global documents;
// the single SOURCE row holds the selected knowledge source as a JSON object.
const (
	knowledgeSourceKind = "SOURCE"
	knowledgeSourceName = "selected"
)

// GlobalKnowledge returns the global records of one kind by name.
func (s *Coordination) GlobalKnowledge(ctx context.Context, kind string) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT name, content FROM knowledge WHERE kind = ? ORDER BY name", kind)
	if err != nil {
		return nil, err
	}
	records := make(map[string]string)
	for rows.Next() {
		var name, content string
		if err := rows.Scan(&name, &content); err != nil {
			return nil, finishRows(rows, "read global knowledge", err)
		}
		records[name] = content
	}
	return records, finishRows(rows, "close global knowledge rows", rows.Err())
}

// SaveGlobalKnowledge stores the records of one kind in one transaction.
func (s *Coordination) SaveGlobalKnowledge(ctx context.Context, kind string, records map[string]string) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		for name, content := range records {
			if _, err := tx.ExecContext(ctx, `INSERT INTO knowledge(kind, name, content) VALUES (?, ?, ?)
				ON CONFLICT(kind, name) DO UPDATE SET content = excluded.content`, kind, name, content); err != nil {
				return err
			}
		}
		return nil
	})
}

// DeleteGlobalKnowledge removes one record; removing a missing one succeeds.
func (s *Coordination) DeleteGlobalKnowledge(ctx context.Context, kind, name string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM knowledge WHERE kind = ? AND name = ?", kind, name)
	return err
}

// KnowledgeSource returns the selected knowledge source, or an empty map.
func (s *Coordination) KnowledgeSource(ctx context.Context) (map[string]string, error) {
	var content string
	err := s.db.QueryRowContext(ctx, "SELECT content FROM knowledge WHERE kind = ? AND name = ?", knowledgeSourceKind, knowledgeSourceName).Scan(&content)
	if errors.Is(err, sql.ErrNoRows) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	source := map[string]string{}
	if err := json.Unmarshal([]byte(content), &source); err != nil {
		return nil, err
	}
	return source, nil
}

// SaveKnowledgeSource records the selected knowledge source.
func (s *Coordination) SaveKnowledgeSource(ctx context.Context, source map[string]string) error {
	return putKnowledgeSource(ctx, s.db, source)
}

func putKnowledgeSource(ctx context.Context, db execer, source map[string]string) error {
	content, err := json.Marshal(map[string]string{
		"root": source["root"], "repository": source["repository"], "ref": source["ref"], "manifest": source["manifest"],
	})
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO knowledge(kind, name, content) VALUES (?, ?, ?)
		ON CONFLICT(kind, name) DO UPDATE SET content = excluded.content`, knowledgeSourceKind, knowledgeSourceName, string(content))
	return err
}
