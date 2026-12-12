package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"

	team "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
)

var roleSkillName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)

// RoleSkillExclusions returns explicit preferences; omitted skills inherit.
func (s *Store) RoleSkillExclusions(ctx context.Context, role, harness string) ([]string, error) {
	record, found, err := findRole(ctx, s.orm, role)
	if err != nil {
		return nil, err
	}
	if !found {
		return []string{}, nil
	}
	exclusions, err := decodeSkillExclusions(record.SkillExclusions)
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
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		var record team.RoleRecord
		roles := team.NewRoleRecordQuerySet(ctx, bind(tx)).NameEq(role).RetiredEq(false)
		if err := roles.One(&record); err != nil {
			return missing(err)
		}
		exclusions, err := decodeSkillExclusions(record.SkillExclusions)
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
		return team.NewRoleRecordQuerySet(ctx, bind(tx)).NameEq(role).GetUpdater().SetSkillExclusions(string(encoded)).Update()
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
