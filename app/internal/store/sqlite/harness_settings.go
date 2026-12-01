package sqlite

import (
	"context"
	"database/sql"
)

// HarnessPaths returns the configured native executables by harness name.
func (s *Coordination) HarnessPaths(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT harness, executable_path FROM harness_settings ORDER BY harness")
	if err != nil {
		return nil, err
	}
	paths := make(map[string]string)
	for rows.Next() {
		var harness, path string
		if err := rows.Scan(&harness, &path); err != nil {
			return nil, finishRows(rows, "read harness settings", err)
		}
		paths[harness] = path
	}
	return paths, finishRows(rows, "close harness settings", rows.Err())
}

// SaveHarnessPaths stores the given harnesses. An import never overwrites a
// choice already recorded here.
func (s *Coordination) SaveHarnessPaths(ctx context.Context, paths map[string]string, importing bool) error {
	conflict := "ON CONFLICT(harness) DO UPDATE SET executable_path = excluded.executable_path"
	if importing {
		conflict = "ON CONFLICT(harness) DO NOTHING"
	}
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		for harness, path := range paths {
			if _, err := tx.ExecContext(ctx, "INSERT INTO harness_settings(harness, executable_path) VALUES (?, ?) "+conflict, harness, path); err != nil {
				return err
			}
		}
		return nil
	})
}
