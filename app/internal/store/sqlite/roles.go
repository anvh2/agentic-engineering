package sqlite

import (
	"context"
	"database/sql"
)

func (s *Coordination) Roles(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT name, instructions FROM roles ORDER BY name")
	if err != nil {
		return nil, err
	}
	roles := make(map[string]string)
	for rows.Next() {
		var name, instructions string
		if err := rows.Scan(&name, &instructions); err != nil {
			return nil, finishRows(rows, "read roles", err)
		}
		roles[name] = instructions
	}
	return roles, finishRows(rows, "close roles", rows.Err())
}

func (s *Coordination) SaveRoles(ctx context.Context, roles map[string]string, importing bool) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		conflict := "ON CONFLICT(name) DO UPDATE SET instructions = excluded.instructions"
		if importing {
			result, err := tx.ExecContext(ctx, "INSERT INTO desktop_imports(source, imported_at) VALUES ('WORKING_ROLES', ?) ON CONFLICT(source) DO NOTHING", utcNow())
			if err != nil {
				return err
			}
			n, err := result.RowsAffected()
			if err != nil || n == 0 {
				return err
			}
			conflict = "ON CONFLICT(name) DO NOTHING"
		}
		for name, instructions := range roles {
			if _, err := tx.ExecContext(ctx, "INSERT INTO roles(name, instructions) VALUES (?, ?) "+conflict, name, instructions); err != nil {
				return err
			}
		}
		return nil
	})
}
