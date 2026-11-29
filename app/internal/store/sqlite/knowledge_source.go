package sqlite

import (
	"context"
	"database/sql"
	"errors"
)

func (s *Coordination) KnowledgeSource(ctx context.Context) (map[string]string, error) {
	var root, repository, ref, manifest string
	err := s.db.QueryRowContext(ctx, "SELECT root, repository, ref, manifest FROM knowledge_source WHERE id = 1").Scan(&root, &repository, &ref, &manifest)
	if errors.Is(err, sql.ErrNoRows) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	return map[string]string{"root": root, "repository": repository, "ref": ref, "manifest": manifest}, nil
}

func (s *Coordination) SaveKnowledgeSource(ctx context.Context, source map[string]string, importing bool) error {
	conflict := "ON CONFLICT(id) DO UPDATE SET root = excluded.root, repository = excluded.repository, ref = excluded.ref, manifest = excluded.manifest"
	if importing {
		conflict = "ON CONFLICT(id) DO NOTHING"
	}
	_, err := s.db.ExecContext(ctx, "INSERT INTO knowledge_source(id, root, repository, ref, manifest) VALUES (1, ?, ?, ?, ?) "+conflict,
		source["root"], source["repository"], source["ref"], source["manifest"])
	return err
}
