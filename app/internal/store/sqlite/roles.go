package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	team "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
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

// RoleRecords returns every role with its source identity.
func (s *Coordination) RoleRecords(ctx context.Context) ([]team.RoleRecord, error) {
	rows, err := s.db.QueryContext(ctx, roleSelect+" ORDER BY name")
	if err != nil {
		return nil, err
	}
	return scanRoleRecords(rows)
}

const roleSelect = "SELECT name, instructions, origin, source_id, stable_id, version, revision, checksum, retired FROM roles"

func scanRoleRecords(rows *sql.Rows) ([]team.RoleRecord, error) {
	// Never nil: the Wails bridge would send null for an empty list.
	records := []team.RoleRecord{}
	for rows.Next() {
		var r team.RoleRecord
		var retired int
		if err := rows.Scan(&r.Name, &r.Instructions, &r.Origin, &r.SourceID, &r.StableID, &r.Version, &r.Revision, &r.Checksum, &retired); err != nil {
			return nil, finishRows(rows, "read role records", err)
		}
		r.Retired = retired == 1
		records = append(records, r)
	}
	return records, finishRows(rows, "close role records", rows.Err())
}

// SaveRoles stores Director-managed roles. A role owned by a knowledge source
// is read-only and makes the whole batch fail with team.ErrRoleReadOnly.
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
			var origin string
			err := tx.QueryRowContext(ctx, "SELECT origin FROM roles WHERE name = ?", name).Scan(&origin)
			if err == nil && origin == team.RoleImported {
				if importing {
					continue
				}
				return fmt.Errorf("%w: %s", team.ErrRoleReadOnly, name)
			}
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO roles(name, instructions) VALUES (?, ?) "+conflict, name, instructions); err != nil {
				return err
			}
		}
		return nil
	})
}

// SaveKnowledgeSourceAndRoles records the selected knowledge source and
// reconciles the roles of its pack in one transaction. A failure leaves both
// the previous source and the previous roles untouched.
//
// Roles match by manifest entry ID, so a renamed or reworded manifest entry
// updates the stored role in place and agents keep their reference. A custom
// role with the same name is never overwritten. A role the source no longer
// lists is removed unless an agent uses it; then it is kept and marked retired.
func (s *Coordination) SaveKnowledgeSourceAndRoles(ctx context.Context, source map[string]string, importing bool, from team.RoleSource, definitions []team.RoleDefinition) (team.RoleSyncResult, error) {
	result := team.RoleSyncResult{Conflicts: []string{}}
	err := withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		result = team.RoleSyncResult{Conflicts: []string{}}
		conflict := "ON CONFLICT(id) DO UPDATE SET root = excluded.root, repository = excluded.repository, ref = excluded.ref, manifest = excluded.manifest"
		if importing {
			conflict = "ON CONFLICT(id) DO NOTHING"
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO knowledge_source(id, root, repository, ref, manifest) VALUES (1, ?, ?, ?, ?) "+conflict,
			source["root"], source["repository"], source["ref"], source["manifest"]); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, roleSelect+" WHERE origin = ? AND source_id = ?", team.RoleImported, from.ID)
		if err != nil {
			return err
		}
		existing, err := scanRoleRecords(rows)
		if err != nil {
			return err
		}
		byStable := make(map[string]team.RoleRecord, len(existing))
		for _, r := range existing {
			byStable[r.StableID] = r
		}
		listed := make(map[string]bool, len(definitions))
		for _, d := range definitions {
			listed[d.StableID] = true
			if current, ok := byStable[d.StableID]; ok {
				if err := updateImportedRole(ctx, tx, current, d, from, &result); err != nil {
					return err
				}
				continue
			}
			var origin string
			err := tx.QueryRowContext(ctx, "SELECT origin FROM roles WHERE name = ?", d.Name).Scan(&origin)
			if err == nil {
				result.Conflicts = append(result.Conflicts, d.Name)
				continue
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO roles(name, instructions, origin, source_id, stable_id, version, revision, checksum)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, d.Name, d.Instructions, team.RoleImported, from.ID, d.StableID, from.Version, from.Revision, d.Checksum); err != nil {
				return err
			}
			result.Added++
		}
		for _, r := range existing {
			if listed[r.StableID] {
				continue
			}
			var users int
			if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM agents WHERE role = ?", r.Name).Scan(&users); err != nil {
				return err
			}
			switch {
			case users == 0:
				if _, err := tx.ExecContext(ctx, "DELETE FROM roles WHERE name = ?", r.Name); err != nil {
					return err
				}
				result.Removed++
			case !r.Retired:
				if _, err := tx.ExecContext(ctx, "UPDATE roles SET retired = 1 WHERE name = ?", r.Name); err != nil {
					return err
				}
				result.Retired++
			}
		}
		return nil
	})
	return result, err
}

func updateImportedRole(ctx context.Context, tx *sql.Tx, current team.RoleRecord, d team.RoleDefinition, from team.RoleSource, result *team.RoleSyncResult) error {
	if current.Checksum == d.Checksum && current.Version == from.Version && current.Revision == from.Revision && !current.Retired {
		result.Unchanged++
		return nil
	}
	// The name is the identity agents reference, so it never changes here.
	if _, err := tx.ExecContext(ctx, `UPDATE roles SET instructions = ?, version = ?, revision = ?, checksum = ?, retired = 0 WHERE name = ?`,
		d.Instructions, from.Version, from.Revision, d.Checksum, current.Name); err != nil {
		return err
	}
	if current.Checksum != d.Checksum {
		result.Updated++
	} else {
		result.Unchanged++
	}
	return nil
}
