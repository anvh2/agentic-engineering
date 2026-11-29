package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/anvh2/agentic-engineering/app/internal/models/team"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func (s *Coordination) TeamAgents(ctx context.Context) ([]team.Profile, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT uid, name, username, role, harness, model, knowledge_root,
		languages, assigned, assigned_groups FROM agents WHERE status = 'ACTIVE' ORDER BY id`)
	if err != nil {
		return nil, err
	}
	profiles := []team.Profile{}
	for rows.Next() {
		var (
			profile                             team.Profile
			languages, assigned, assignedGroups string
		)
		if err := rows.Scan(&profile.ID, &profile.Name, &profile.Username, &profile.Role, &profile.Harness,
			&profile.Model, &profile.KnowledgeRoot, &languages, &assigned, &assignedGroups); err != nil {
			return nil, finishRows(rows, "close Team rows", err)
		}
		if err := json.Unmarshal([]byte(languages), &profile.Languages); err != nil {
			return nil, finishRows(rows, "decode Team languages", err)
		}
		if err := json.Unmarshal([]byte(assigned), &profile.Assigned); err != nil {
			return nil, finishRows(rows, "decode Team assignments", err)
		}
		if err := json.Unmarshal([]byte(assignedGroups), &profile.AssignedGroups); err != nil {
			return nil, finishRows(rows, "decode Team group assignments", err)
		}
		profiles = append(profiles, profile)
	}
	return profiles, finishRows(rows, "close Team rows", rows.Err())
}

func (s *Coordination) SaveTeamAgents(ctx context.Context, profiles []team.Profile, importing bool) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		if importing {
			result, err := tx.ExecContext(ctx, `INSERT INTO desktop_imports(source, imported_at)
				VALUES ('WORKING_TEAM', ?) ON CONFLICT(source) DO NOTHING`, utcNow())
			if err != nil {
				return err
			}
			n, err := result.RowsAffected()
			if err != nil || n == 0 {
				return err
			}
		}
		for _, profile := range profiles {
			if err := saveTeamAgent(ctx, tx, profile, importing); err != nil {
				return err
			}
		}
		return nil
	})
}

func saveTeamAgent(ctx context.Context, tx *sql.Tx, profile team.Profile, importing bool) error {
	profile.Languages = append([]string{}, profile.Languages...)
	profile.Assigned = append([]string{}, profile.Assigned...)
	profile.AssignedGroups = append([]string{}, profile.AssignedGroups...)
	if !importing && !validUID(profile.ID) {
		var existing int64
		if err := tx.QueryRowContext(ctx, "SELECT id FROM agents WHERE uid = ?", profile.ID).Scan(&existing); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return store.ErrStale
			}
			return fmt.Errorf("check existing legacy agent: %w", err)
		}
	}
	config, err := json.Marshal(profile)
	if err != nil {
		return err
	}
	languages, err := json.Marshal(profile.Languages)
	if err != nil {
		return err
	}
	assigned, err := json.Marshal(profile.Assigned)
	if err != nil {
		return err
	}
	assignedGroups, err := json.Marshal(profile.AssignedGroups)
	if err != nil {
		return err
	}
	// An imported profile never overwrites an agent already recorded in SQLite.
	conflict := `ON CONFLICT(uid) DO UPDATE SET username=excluded.username, name=excluded.name,
		role=excluded.role, harness=excluded.harness, model=excluded.model, knowledge_root=excluded.knowledge_root,
		languages=excluded.languages, assigned=excluded.assigned, assigned_groups=excluded.assigned_groups,
		configuration=excluded.configuration, updated_at=excluded.updated_at`
	if importing {
		conflict = "ON CONFLICT(uid) DO NOTHING"
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO agents(uid, username, name, role, harness,
		model, knowledge_root, languages, assigned, assigned_groups, configuration, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) `+conflict, profile.ID, profile.Username, profile.Name,
		profile.Role, profile.Harness, profile.Model, profile.KnowledgeRoot, string(languages), string(assigned),
		string(assignedGroups), string(config), utcNow())
	var constraint *sqlite.Error
	if errors.As(err, &constraint) && constraint.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE {
		return store.ErrStale
	}
	return err
}
