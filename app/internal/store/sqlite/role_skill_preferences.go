package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
)

var roleSkillName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)

// RoleSkillExclusions returns explicit preferences; omitted skills inherit.
func (s *Coordination) RoleSkillExclusions(ctx context.Context, role, harness string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT skill_name FROM role_skill_preferences WHERE role_name = ? AND harness = ? ORDER BY skill_name", role, harness)
	if err != nil {
		return nil, err
	}
	names := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, finishRows(rows, "read role skill preferences", err)
		}
		names = append(names, name)
	}
	return names, finishRows(rows, "close role skill preferences", rows.Err())
}

// SaveRoleSkillExclusions replaces one role/harness preference set atomically.
// Storage does not imply that a native harness can enforce these preferences.
func (s *Coordination) SaveRoleSkillExclusions(ctx context.Context, role, harness string, names []string) error {
	if harness != "CLAUDE" && harness != "CODEX" {
		return fmt.Errorf("unsupported harness")
	}
	if len(names) > 1024 {
		return fmt.Errorf("too many skill exclusions")
	}
	for _, name := range names {
		if !roleSkillName.MatchString(name) {
			return fmt.Errorf("invalid skill name")
		}
	}
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		var exists int
		if err := tx.QueryRowContext(ctx, "SELECT 1 FROM roles WHERE name = ? AND retired = 0", role).Scan(&exists); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM role_skill_preferences WHERE role_name = ? AND harness = ?", role, harness); err != nil {
			return err
		}
		for _, name := range names {
			if _, err := tx.ExecContext(ctx, "INSERT INTO role_skill_preferences(role_name, harness, skill_name) VALUES (?, ?, ?) ON CONFLICT DO NOTHING", role, harness, name); err != nil {
				return err
			}
		}
		return nil
	})
}
