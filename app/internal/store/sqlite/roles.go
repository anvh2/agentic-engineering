package sqlite

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	api "github.com/anvh2/agentic-engineering/app/api/team"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func (s *Store) Role(ctx context.Context, id int64) (models.Role, error) {
	var role models.Role
	err := models.NewRoleQuerySet(ctx, s.orm).IDEq(id).One(&role)
	return role, missing(err)
}

func (s *Store) Roles(ctx context.Context) ([]models.Role, error) {
	var roles []models.Role
	err := models.NewRoleQuerySet(ctx, s.orm).OrderAscByName().All(&roles)
	return roles, err
}

func (s *Store) SaveRole(ctx context.Context, role models.Role) (int64, error) {
	now := time.Now().UTC()
	role.UpdatedAt = now
	if role.ID == 0 {
		role.CreatedAt = now
		return role.ID, roleConflict(role.Create(s.orm.WithContext(ctx)))
	}
	if _, err := s.Role(ctx, role.ID); err != nil {
		return 0, err
	}
	err := s.orm.WithContext(ctx).Model(&role).Select([]string{"name", "instructions", "status", "updated_at"}).Updates(&role).Error
	return role.ID, roleConflict(err)
}

func roleConflict(err error) error {
	var constraint *sqlite.Error
	if errors.As(err, &constraint) && constraint.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE {
		return store.ErrRoleNameTaken
	}
	return err
}

func (s *Store) SaveRoleSkillExclusions(ctx context.Context, roleID int64, harness models.Harness, names []string) error {
	role, err := s.Role(ctx, roleID)
	if err != nil {
		return err
	}
	exclusions := make(map[models.Harness][]string, len(role.Metadata.SkillExclusions)+1)
	for kind, saved := range role.Metadata.SkillExclusions {
		exclusions[kind] = saved
	}
	set := make(map[string]bool, len(names))
	unique := make([]string, 0, len(names))
	for _, name := range names {
		if !set[name] {
			set[name] = true
			unique = append(unique, name)
		}
	}
	if len(unique) == 0 {
		delete(exclusions, harness)
	}
	if len(unique) > 0 {
		exclusions[harness] = unique
	}
	role.Metadata.SkillExclusions = exclusions
	role.UpdatedAt = time.Now().UTC()
	return s.orm.WithContext(ctx).Model(&role).Select([]string{"metadata", "updated_at"}).Updates(&role).Error
}

func syncRoles(ctx context.Context, db *gorm.DB, from api.RoleSource, definitions []api.RoleDefinition) (api.RoleSyncResult, error) {
	result := api.RoleSyncResult{Conflicts: []string{}}
	var all []models.Role
	if err := models.NewRoleQuerySet(ctx, db).All(&all); err != nil {
		return result, err
	}
	imported := map[string]models.Role{}
	for _, role := range all {
		if role.Metadata.Import != nil && role.Metadata.Import.SourceID == from.ID {
			imported[role.Metadata.Import.StableID] = role
		}
	}
	listed := make(map[string]bool, len(definitions))
	now := time.Now().UTC()
	for _, definition := range definitions {
		listed[definition.StableID] = true
		identity := &models.RoleImport{SourceID: from.ID, StableID: definition.StableID, Version: from.Version, Revision: from.Revision, Checksum: definition.Checksum}
		current, known := imported[definition.StableID]
		if known {
			unchanged := current.Metadata.Import.Checksum == definition.Checksum && current.Metadata.Import.Version == from.Version &&
				current.Metadata.Import.Revision == from.Revision && current.Status == models.RoleStatusActive
			if unchanged {
				result.Unchanged++
				continue
			}
			current.Instructions = definition.Instructions
			current.Status = models.RoleStatusActive
			current.Metadata.Import = identity
			current.UpdatedAt = now
			columns := []string{"instructions", "status", "metadata", "updated_at"}
			if err := db.WithContext(ctx).Model(&current).Select(columns).Updates(&current).Error; err != nil {
				return result, err
			}
			result.Updated++
			continue
		}
		taken, err := models.NewRoleQuerySet(ctx, db).NameEq(definition.Name).Count()
		if err != nil {
			return result, err
		}
		if taken > 0 || nameTakenIgnoringCase(all, definition.Name) {
			result.Conflicts = append(result.Conflicts, definition.Name)
			continue
		}
		role := models.Role{
			Name:         definition.Name,
			Instructions: definition.Instructions,
			Status:       models.RoleStatusActive,
			Metadata:     models.RoleMetadata{Import: identity},
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		if err := role.Create(db.WithContext(ctx)); err != nil {
			return result, err
		}
		result.Added++
	}
	for stableID, role := range imported {
		if listed[stableID] {
			continue
		}
		users, err := models.NewAgentQuerySet(ctx, db).RoleIDEq(role.ID).Count()
		if err != nil {
			return result, err
		}
		if users == 0 {
			if err := models.NewRoleQuerySet(ctx, db).IDEq(role.ID).Delete(); err != nil {
				return result, err
			}
			result.Removed++
			continue
		}
		if role.Status == models.RoleStatusActive {
			if err := models.NewRoleQuerySet(ctx, db).IDEq(role.ID).GetUpdater().SetStatus(models.RoleStatusInactive).SetUpdatedAt(now).Update(); err != nil {
				return result, err
			}
			result.Deactivated++
		}
	}
	return result, nil
}

func nameTakenIgnoringCase(roles []models.Role, name string) bool {
	for _, role := range roles {
		if strings.EqualFold(role.Name, name) {
			return true
		}
	}
	return false
}
