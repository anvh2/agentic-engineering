package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	team "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func (s *Coordination) TeamAgents(ctx context.Context) ([]team.Profile, error) {
	return s.teamAgents(ctx, "ACTIVE")
}

// InactiveTeamAgents lists the deactivated agents, which keep their history.
func (s *Coordination) InactiveTeamAgents(ctx context.Context) ([]team.Profile, error) {
	return s.teamAgents(ctx, "INACTIVE")
}

func (s *Coordination) teamAgents(ctx context.Context, status string) ([]team.Profile, error) {
	// The reasoning effort lives in the canonical profile JSON. Only a text
	// value is read, so an older or hand-written configuration without it keeps
	// the native default instead of failing the whole Team.
	rows, err := s.db.QueryContext(ctx, `SELECT uid, name, username, role, harness, model, knowledge_root,
		languages, assigned, assigned_groups,
		CASE WHEN json_type(configuration, '$.effort') = 'text' THEN json_extract(configuration, '$.effort') ELSE '' END
		FROM agents WHERE status = ? ORDER BY id`, status)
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
			&profile.Model, &profile.KnowledgeRoot, &languages, &assigned, &assignedGroups, &profile.Effort); err != nil {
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
		// The identity conflict is handled by the statement, so only the username is left.
		return store.ErrUsernameTaken
	}
	return err
}

// runningPhases are the execution phases in which a native turn may be running
// or is about to be. An execution waiting for the Director or ended is idle.
const runningPhases = `('PREPARING','IMPLEMENTING','REVIEWING','REVISING','RESPONDING','STOPPING','ACCEPTING')`

// SetTeamAgentActive deactivates or reactivates an agent. A deactivated agent
// leaves the Team and the assignment lists but keeps its record, its username
// and every issue, run and chat that refers to it. An agent in a running
// execution cannot be deactivated.
func (s *Coordination) SetTeamAgentActive(ctx context.Context, uid string, active bool) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		id, err := agentKey(ctx, tx, uid)
		if err != nil {
			return err
		}
		status := "ACTIVE"
		if !active {
			status = "INACTIVE"
			if err := requireIdle(ctx, tx, id); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, "UPDATE agents SET status = ?, updated_at = ? WHERE id = ?", status, utcNow(), id)
		return err
	})
}

// DeleteTeamAgent removes an agent nothing refers to. Issues and chats keep a
// foreign key to the agent, and the participants of its objectives keep its
// UID, so an agent with history is refused and has to be deactivated instead.
// Participants are only inserted, never updated or deleted, and this check
// runs in the same write transaction as the delete.
func (s *Coordination) DeleteTeamAgent(ctx context.Context, uid string) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		id, err := agentKey(ctx, tx, uid)
		if err != nil {
			return err
		}
		if err := requireIdle(ctx, tx, id); err != nil {
			return err
		}
		var referenced int
		if err := tx.QueryRowContext(ctx, `SELECT
			(SELECT count(*) FROM issues WHERE assignee_id = ?1 OR reviewer_id = ?1) +
			(SELECT count(*) FROM participants WHERE agent_id = ?2) +
			(SELECT count(*) FROM chat_conversations WHERE agent_id = ?1)`, id, uid).Scan(&referenced); err != nil {
			return fmt.Errorf("count agent references: %w", err)
		}
		if referenced > 0 {
			return store.ErrAgentReferenced
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM agents WHERE id = ?", id)
		var constraint *sqlite.Error
		if errors.As(err, &constraint) && constraint.Code()&0xff == sqlite3.SQLITE_CONSTRAINT {
			return store.ErrAgentReferenced
		}
		return err
	})
}

func agentKey(ctx context.Context, tx *sql.Tx, uid string) (int64, error) {
	var id int64
	err := tx.QueryRowContext(ctx, "SELECT id FROM agents WHERE uid = ?", uid).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, store.ErrMissing
	}
	if err != nil {
		return 0, fmt.Errorf("find agent: %w", err)
	}
	return id, nil
}

func requireIdle(ctx context.Context, tx *sql.Tx, id int64) error {
	var running int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM executions e JOIN issues i ON i.id = e.issue_id
		WHERE e.phase IN `+runningPhases+` AND (i.assignee_id = ?1 OR i.reviewer_id = ?1)`, id).Scan(&running); err != nil {
		return fmt.Errorf("check agent executions: %w", err)
	}
	if running > 0 {
		return store.ErrAgentBusy
	}
	return nil
}

// TeamAgentActivity counts each agent's recorded native runs, attributed
// through the participant whose session ran them. An agent that never ran has
// no entry.
func (s *Coordination) TeamAgentActivity(ctx context.Context) ([]team.AgentActivity, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT a.uid, count(*), max(coalesce(t.ended_at, t.started_at))
		FROM turns t JOIN sessions se ON se.id = t.session_id
		JOIN participants p ON p.id = se.participant_id JOIN agents a ON a.uid = p.agent_id
		GROUP BY a.uid ORDER BY a.uid`)
	if err != nil {
		return nil, err
	}
	result := []team.AgentActivity{}
	for rows.Next() {
		var activity team.AgentActivity
		if err := rows.Scan(&activity.AgentID, &activity.Runs, &activity.LastActive); err != nil {
			return nil, finishRows(rows, "close Team activity rows", err)
		}
		result = append(result, activity)
	}
	return result, finishRows(rows, "close Team activity rows", rows.Err())
}
