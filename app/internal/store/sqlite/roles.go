package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	teamapi "github.com/anvh2/agentic-engineering/app/internal/service/team/api"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	knowledgemodel "github.com/anvh2/agentic-engineering/app/internal/service/knowledge/model"
	team "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
)

// replaceInstructions makes a create overwrite the instructions of an existing role.
var replaceInstructions = clause.OnConflict{
	Columns:   []clause.Column{{Name: "name"}},
	DoUpdates: clause.AssignmentColumns([]string{"instructions"}),
}

func (s *Store) Roles(ctx context.Context) (map[string]string, error) {
	records, err := s.RoleRecords(ctx)
	if err != nil {
		return nil, err
	}
	roles := make(map[string]string, len(records))
	for _, record := range records {
		roles[record.Name] = record.Instructions
	}
	return roles, nil
}

// RoleRecords returns every role with its source identity.
func (s *Store) RoleRecords(ctx context.Context) ([]team.Role, error) {
	// Never nil: the Wails bridge would send null for an empty list.
	records := []team.Role{}
	if err := team.NewRoleQuerySet(ctx, s.orm).OrderAscByName().All(&records); err != nil {
		return nil, err
	}
	return records, nil
}

// findRole returns the role of this name in any letter case, and whether there
// is one. The unique index over the name without case allows at most one.
func findRole(ctx context.Context, db *gorm.DB, name string) (team.Role, bool, error) {
	var record team.Role
	err := db.WithContext(ctx).Where("name = ? COLLATE NOCASE", name).Take(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return team.Role{}, false, nil
	}
	if err != nil {
		return team.Role{}, false, err
	}
	return record, true, nil
}

// SaveRoles stores Director-managed roles. A role owned by a knowledge source
// is read-only and makes the whole batch fail with teamapi.ErrRoleReadOnly. A name
// that differs from an existing role's, or from another name of the batch, only
// in letter case makes it fail with teamapi.ErrRoleNameTaken.
func (s *Store) SaveRoles(ctx context.Context, roles map[string]string) error {
	spelled := make(map[string]string, len(roles))
	for name := range roles {
		key := strings.ToLower(name)
		if other, dup := spelled[key]; dup {
			return fmt.Errorf("%w: %s and %s", teamapi.ErrRoleNameTaken, other, name)
		}
		spelled[key] = name
	}
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		for name, instructions := range roles {
			current, found, err := findRole(ctx, db, name)
			if err != nil {
				return err
			}
			if found && current.Origin == team.RoleImported {
				return fmt.Errorf("%w: %s", teamapi.ErrRoleReadOnly, name)
			}
			if found && current.Name != name {
				return fmt.Errorf("%w: %s is %s", teamapi.ErrRoleNameTaken, name, current.Name)
			}
			// The other columns take the table's defaults.
			record := team.Role{Name: name, Instructions: instructions}
			if err := record.Create(db.WithContext(ctx).Clauses(replaceInstructions).Select("name", "instructions")); err != nil {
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
func (s *Store) SaveKnowledgeSourceAndRoles(ctx context.Context, source knowledgemodel.Source, from teamapi.RoleSource, definitions []teamapi.RoleDefinition) (teamapi.RoleSyncResult, error) {
	result := teamapi.RoleSyncResult{Conflicts: []string{}}
	err := withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		result = teamapi.RoleSyncResult{Conflicts: []string{}}
		if err := putKnowledgeSource(ctx, bind(tx), source); err != nil {
			return err
		}
		db := bind(tx)
		var existing []team.Role
		err := team.NewRoleQuerySet(ctx, db).OriginEq(team.RoleImported).SourceIDEq(from.ID).All(&existing)
		if err != nil {
			return err
		}
		byStable := make(map[string]team.Role, len(existing))
		for _, r := range existing {
			byStable[r.StableID] = r
		}
		listed := make(map[string]bool, len(definitions))
		for _, d := range definitions {
			listed[d.StableID] = true
			if current, ok := byStable[d.StableID]; ok {
				if err := updateImportedRole(ctx, db, current, d, from, &result); err != nil {
					return err
				}
				continue
			}
			_, found, err := findRole(ctx, db, d.Name)
			if err != nil {
				return err
			}
			if found {
				result.Conflicts = append(result.Conflicts, d.Name)
				continue
			}
			record := team.Role{
				Name:         d.Name,
				Instructions: d.Instructions,
				Origin:       team.RoleImported,
				SourceID:     from.ID,
				StableID:     d.StableID,
				Version:      from.Version,
				Revision:     from.Revision,
				Checksum:     d.Checksum,
			}
			if err := record.Create(db.WithContext(ctx)); err != nil {
				return err
			}
			result.Added++
		}
		for _, r := range existing {
			if listed[r.StableID] {
				continue
			}
			users, err := team.NewAgentQuerySet(ctx, db).RoleEq(r.Name).Count()
			if err != nil {
				return err
			}
			switch {
			case users == 0:
				if err := team.NewRoleQuerySet(ctx, db).NameEq(r.Name).Delete(); err != nil {
					return err
				}
				result.Removed++
			case !r.Retired:
				if err := team.NewRoleQuerySet(ctx, db).NameEq(r.Name).GetUpdater().SetRetired(true).Update(); err != nil {
					return err
				}
				result.Retired++
			}
		}
		return nil
	})
	return result, err
}

func updateImportedRole(ctx context.Context, db *gorm.DB, current team.Role, d teamapi.RoleDefinition, from teamapi.RoleSource, result *teamapi.RoleSyncResult) error {
	if current.Checksum == d.Checksum && current.Version == from.Version && current.Revision == from.Revision && !current.Retired {
		result.Unchanged++
		return nil
	}
	// The name is the identity agents reference, so it never changes here.
	err := team.NewRoleQuerySet(ctx, db).NameEq(current.Name).GetUpdater().
		SetInstructions(d.Instructions).SetVersion(from.Version).SetRevision(from.Revision).
		SetChecksum(d.Checksum).SetRetired(false).Update()
	if err != nil {
		return err
	}
	if current.Checksum != d.Checksum {
		result.Updated++
	} else {
		result.Unchanged++
	}
	return nil
}
