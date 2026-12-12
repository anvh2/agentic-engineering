package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
)

var roleSkillName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)

// RoleSkillExclusions returns explicit preferences; omitted skills inherit.
func (s *Coordination) RoleSkillExclusions(ctx context.Context, role, harness string) ([]string, error) {
	var stored string
	err := s.db.QueryRowContext(ctx, "SELECT skill_exclusions FROM roles WHERE name = ?", role).Scan(&stored)
	if err == sql.ErrNoRows {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	exclusions, err := decodeSkillExclusions(stored)
	if err != nil {
		return nil, err
	}
	if names := exclusions[harness]; names != nil {
		return names, nil
	}
	return []string{}, nil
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
		var stored string
		if err := tx.QueryRowContext(ctx, "SELECT skill_exclusions FROM roles WHERE name = ? AND retired = 0", role).Scan(&stored); err != nil {
			return err
		}
		exclusions, err := decodeSkillExclusions(stored)
		if err != nil {
			return err
		}
		set := slices.Clone(names)
		slices.Sort(set)
		set = slices.Compact(set)
		if len(set) == 0 {
			delete(exclusions, harness)
		} else {
			exclusions[harness] = set
		}
		encoded, err := json.Marshal(exclusions)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE roles SET skill_exclusions = ? WHERE name = ?", string(encoded), role)
		return err
	})
}

// decodeSkillExclusions reads a role's {"CLAUDE":[...],"CODEX":[...]} column.
func decodeSkillExclusions(stored string) (map[string][]string, error) {
	exclusions := map[string][]string{}
	if err := json.Unmarshal([]byte(stored), &exclusions); err != nil {
		return nil, fmt.Errorf("decode role skill exclusions: %w", err)
	}
	return exclusions, nil
}
