package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"

	"github.com/anvh2/agentic-engineering/app/internal/store"
)

var roleSkillName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)

// RoleSkillExclusions returns explicit preferences; omitted skills inherit.
func (s *Store) RoleSkillExclusions(ctx context.Context, role, harness string) ([]string, error) {
	var document sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT json_extract(skill_exclusions, '$.' || ?) FROM roles WHERE name = ?`, harness, role).Scan(&document)
	if errors.Is(err, sql.ErrNoRows) || !document.Valid {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	names := []string{}
	return names, json.Unmarshal([]byte(document.String), &names)
}

// SaveRoleSkillExclusions replaces one role/harness preference set atomically.
// Storage does not imply that a native harness can enforce these preferences.
func (s *Store) SaveRoleSkillExclusions(ctx context.Context, role, harness string, names []string) error {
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
	set := slices.Clone(names)
	slices.Sort(set)
	set = slices.Compact(set)
	document, err := json.Marshal(set)
	if err != nil {
		return err
	}
	result, err := s.db.ExecContext(ctx, `UPDATE roles SET skill_exclusions = json_set(skill_exclusions, '$.' || ?, json(?))
		WHERE name = ? AND NOT retired`, harness, string(document), role)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed == 0 {
		return store.ErrMissing
	}
	return nil
}
