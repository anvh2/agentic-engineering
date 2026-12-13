package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	team "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func (s *Store) TeamAgents(ctx context.Context) ([]team.Profile, error) {
	return s.teamAgents(ctx, team.AgentActive)
}

// InactiveTeamAgents lists the deactivated agents, which keep their history.
func (s *Store) InactiveTeamAgents(ctx context.Context) ([]team.Profile, error) {
	return s.teamAgents(ctx, team.AgentInactive)
}

func (s *Store) teamAgents(ctx context.Context, status team.AgentStatus) ([]team.Profile, error) {
	var agents []team.Agent
	if err := team.NewAgentQuerySet(ctx, s.orm).StatusEq(status).OrderAscByID().All(&agents); err != nil {
		return nil, err
	}
	profiles := make([]team.Profile, 0, len(agents))
	for _, agent := range agents {
		profile, err := profileOf(agent)
		if err != nil {
			return nil, err
		}
		profiles = append(profiles, profile)
	}
	return profiles, nil
}

func profileOf(agent team.Agent) (team.Profile, error) {
	profile := team.Profile{
		ID:            agent.UID,
		Name:          agent.Name,
		Username:      agent.Username,
		Role:          agent.Role,
		Harness:       agent.Harness,
		Model:         agent.Model,
		KnowledgeRoot: agent.KnowledgeRoot,
	}
	if err := json.Unmarshal([]byte(agent.Languages), &profile.Languages); err != nil {
		return team.Profile{}, fmt.Errorf("decode Team languages: %w", err)
	}
	if err := json.Unmarshal([]byte(agent.Assigned), &profile.Assigned); err != nil {
		return team.Profile{}, fmt.Errorf("decode Team assignments: %w", err)
	}
	if err := json.Unmarshal([]byte(agent.AssignedGroups), &profile.AssignedGroups); err != nil {
		return team.Profile{}, fmt.Errorf("decode Team group assignments: %w", err)
	}
	// The reasoning effort lives in the canonical profile JSON. Only a text
	// value is read, so an older or hand-written configuration without it keeps
	// the native default instead of failing the whole Team.
	var configuration any
	if err := json.Unmarshal([]byte(agent.Configuration), &configuration); err != nil {
		return team.Profile{}, fmt.Errorf("decode Team configuration: %w", err)
	}
	fields, _ := configuration.(map[string]any)
	profile.Effort, _ = fields["effort"].(string)
	return profile, nil
}

func (s *Store) SaveTeamAgents(ctx context.Context, profiles []team.Profile) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		for _, profile := range profiles {
			if err := saveTeamAgent(ctx, tx, profile); err != nil {
				return err
			}
		}
		return nil
	})
}

// replaceAgent makes a create update the agent with the same UID, which keeps
// its status.
var replaceAgent = clause.OnConflict{
	Columns: []clause.Column{{Name: "uid"}},
	DoUpdates: clause.AssignmentColumns([]string{"username", "name", "role", "harness", "model", "knowledge_root",
		"languages", "assigned", "assigned_groups", "configuration", "updated_at"}),
}

func saveTeamAgent(ctx context.Context, tx *sql.Tx, profile team.Profile) error {
	profile.Languages = append([]string{}, profile.Languages...)
	profile.Assigned = append([]string{}, profile.Assigned...)
	profile.AssignedGroups = append([]string{}, profile.AssignedGroups...)
	if !validUID(profile.ID) {
		if _, err := agentKey(ctx, bind(tx), profile.ID); errors.Is(err, store.ErrMissing) {
			return store.ErrStale
		} else if err != nil {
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
	agent := team.Agent{
		UID:            profile.ID,
		Username:       profile.Username,
		Name:           profile.Name,
		Role:           profile.Role,
		Harness:        profile.Harness,
		Model:          profile.Model,
		KnowledgeRoot:  profile.KnowledgeRoot,
		Languages:      string(languages),
		Assigned:       string(assigned),
		AssignedGroups: string(assignedGroups),
		Configuration:  string(config),
		UpdatedAt:      utcNow(),
	}
	// A new agent takes the table's ID and status.
	err = agent.Create(bind(tx).WithContext(ctx).Clauses(replaceAgent).Omit("id", "status"))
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
func (s *Store) SetTeamAgentActive(ctx context.Context, uid string, active bool) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		id, err := agentKey(ctx, bind(tx), uid)
		if err != nil {
			return err
		}
		status := team.AgentActive
		if !active {
			status = team.AgentInactive
			if err := requireIdle(ctx, tx, id); err != nil {
				return err
			}
		}
		return team.NewAgentQuerySet(ctx, bind(tx)).IDEq(id).GetUpdater().SetStatus(status).SetUpdatedAt(utcNow()).Update()
	})
}

// DeleteTeamAgent removes an agent nothing refers to. Issues and chats keep a
// foreign key to the agent, and the participants of its objectives keep its
// UID, so an agent with history is refused and has to be deactivated instead.
// Participants are only inserted, never updated or deleted, and this check
// runs in the same write transaction as the delete.
func (s *Store) DeleteTeamAgent(ctx context.Context, uid string) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		id, err := agentKey(ctx, bind(tx), uid)
		if err != nil {
			return err
		}
		if err := requireIdle(ctx, tx, id); err != nil {
			return err
		}
		var referenced int
		if err := tx.QueryRowContext(ctx, `SELECT
			(SELECT count(*) FROM issues WHERE assignee_id = ?1 OR reviewer_id = ?1) +
			(SELECT count(*) FROM execution_participants WHERE agent_id = ?2) +
			(SELECT count(*) FROM chat_conversations WHERE agent_id = ?1)`, id, uid).Scan(&referenced); err != nil {
			return fmt.Errorf("count agent references: %w", err)
		}
		if referenced > 0 {
			return store.ErrAgentReferenced
		}
		err = team.NewAgentQuerySet(ctx, bind(tx)).IDEq(id).Delete()
		var constraint *sqlite.Error
		if errors.As(err, &constraint) && constraint.Code()&0xff == sqlite3.SQLITE_CONSTRAINT {
			return store.ErrAgentReferenced
		}
		return err
	})
}

func agentKey(ctx context.Context, db *gorm.DB, uid string) (int64, error) {
	var agent team.Agent
	err := team.NewAgentQuerySet(ctx, db).UIDEq(uid).One(&agent)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, store.ErrMissing
	}
	if err != nil {
		return 0, fmt.Errorf("find agent: %w", err)
	}
	return agent.ID, nil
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
func (s *Store) TeamAgentActivity(ctx context.Context) ([]team.AgentActivity, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT a.uid, count(*), max(coalesce(t.ended_at, t.started_at))
		FROM execution_turns t JOIN execution_sessions se ON se.id = t.session_id
		JOIN execution_participants p ON p.id = se.participant_id JOIN agents a ON a.uid = p.agent_id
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
