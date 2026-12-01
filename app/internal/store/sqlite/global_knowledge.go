package sqlite

import (
	"context"
	"database/sql"
)

func (s *Coordination) GlobalKnowledge(ctx context.Context, kind string) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT name, content FROM global_knowledge WHERE kind = ? ORDER BY name", kind)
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

func (s *Coordination) SaveGlobalKnowledge(ctx context.Context, kind string, records map[string]string, importing bool) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		conflict := "ON CONFLICT(kind, name) DO UPDATE SET content = excluded.content"
		if importing {
			result, err := tx.ExecContext(ctx, "INSERT INTO desktop_imports(source, imported_at) VALUES (?, ?) ON CONFLICT(source) DO NOTHING", "GLOBAL_KNOWLEDGE_"+kind, utcNow())
			if err != nil {
				return err
			}
			n, err := result.RowsAffected()
			if err != nil || n == 0 {
				return err
			}
			conflict = "ON CONFLICT(kind, name) DO NOTHING"
		}
		for name, content := range records {
			if _, err := tx.ExecContext(ctx, "INSERT INTO global_knowledge(kind, name, content) VALUES (?, ?, ?) "+conflict, kind, name, content); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Coordination) DeleteGlobalKnowledge(ctx context.Context, kind, name string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM global_knowledge WHERE kind = ? AND name = ?", kind, name)
	return err
}
