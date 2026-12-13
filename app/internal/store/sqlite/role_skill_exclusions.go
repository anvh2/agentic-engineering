package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"slices"

	team "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
)

var roleSkillName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)

// RoleSkillExclusions returns explicit preferences; omitted skills inherit.
func (s *Store) RoleSkillExclusions(ctx context.Context, role, harness string) ([]string, error) {
	var rows []team.RoleSkillPreference
	preferences := team.NewRoleSkillPreferenceQuerySet(ctx, s.orm).RoleNameEq(role).HarnessEq(harness)
	if err := preferences.OrderAscBySkillName().All(&rows); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(rows))
	for _, row := range rows {
		names = append(names, row.SkillName)
	}
	return names, nil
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
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		var record team.RoleRecord
		if err := team.NewRoleRecordQuerySet(ctx, db).NameEq(role).RetiredEq(false).One(&record); err != nil {
			return missing(err)
		}
		if err := team.NewRoleSkillPreferenceQuerySet(ctx, db).RoleNameEq(role).HarnessEq(harness).Delete(); err != nil {
			return err
		}
		for _, name := range set {
			preference := team.RoleSkillPreference{RoleName: role, Harness: harness, SkillName: name}
			if err := preference.Create(db.WithContext(ctx)); err != nil {
				return err
			}
		}
		return nil
	})
}
