package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	api "github.com/anvh2/agentic-engineering/app/api/team"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

const runningPhases = `('PREPARING','RUNNING','STOPPING','ACCEPTING')`

func (s *Store) Agent(ctx context.Context, id int64) (models.Agent, error) {
	var agent models.Agent
	err := models.NewAgentQuerySet(ctx, s.orm).IDEq(id).One(&agent)
	return agent, missing(err)
}

func (s *Store) AgentWithRole(ctx context.Context, id int64) (api.Agent, error) {
	agent, err := s.Agent(ctx, id)
	if err != nil {
		return api.Agent{}, err
	}
	role, err := s.Role(ctx, agent.RoleID)
	if err != nil {
		return api.Agent{}, err
	}
	return api.Agent{Agent: agent, Role: role}, nil
}

func (s *Store) Agents(ctx context.Context, status models.AgentStatus) ([]api.Agent, error) {
	var (
		agents []models.Agent
		roles  []models.Role
	)
	if err := models.NewAgentQuerySet(ctx, s.orm).StatusEq(status).OrderAscByID().All(&agents); err != nil {
		return nil, err
	}
	if err := models.NewRoleQuerySet(ctx, s.orm).All(&roles); err != nil {
		return nil, err
	}
	byID := make(map[int64]models.Role, len(roles))
	for _, role := range roles {
		byID[role.ID] = role
	}
	out := make([]api.Agent, 0, len(agents))
	for _, agent := range agents {
		out = append(out, api.Agent{Agent: agent, Role: byID[agent.RoleID]})
	}
	return out, nil
}

func (s *Store) SaveAgent(ctx context.Context, agent models.Agent) (int64, error) {
	now := time.Now().UTC()
	agent.UpdatedAt = now
	if agent.ID == 0 {
		agent.CreatedAt = now
		return agent.ID, agentConflict(agent.Create(s.orm.WithContext(ctx)))
	}
	if _, err := s.Agent(ctx, agent.ID); err != nil {
		return 0, err
	}
	columns := []string{"username", "name", "role_id", "harness", "model", "effort", "metadata", "updated_at"}
	err := s.orm.WithContext(ctx).Model(&agent).Select(columns).Updates(&agent).Error
	return agent.ID, agentConflict(err)
}

func agentConflict(err error) error {
	var constraint *sqlite.Error
	if errors.As(err, &constraint) && constraint.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE {
		return store.ErrUsernameTaken
	}
	return err
}

func (s *Store) SetAgentStatus(ctx context.Context, id int64, status models.AgentStatus) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		if _, err := s.Agent(ctx, id); err != nil {
			return err
		}
		if status == models.AgentStatusInactive {
			if err := requireIdle(ctx, tx, id); err != nil {
				return err
			}
		}
		return models.NewAgentQuerySet(ctx, bind(tx)).IDEq(id).GetUpdater().SetStatus(status).SetUpdatedAt(time.Now().UTC()).Update()
	})
}

func (s *Store) DeleteAgent(ctx context.Context, id int64) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		if _, err := s.Agent(ctx, id); err != nil {
			return err
		}
		if err := requireIdle(ctx, tx, id); err != nil {
			return err
		}
		var referenced int
		err := tx.QueryRowContext(ctx, `SELECT
			(SELECT count(*) FROM issues WHERE assignee_id = ?1 OR reviewer_id = ?1) +
			(SELECT count(*) FROM execution_participants WHERE agent_id = ?1) +
			(SELECT count(*) FROM conversations WHERE type = 'AGENT' AND ref_id = ?2)`, id, strconv.FormatInt(id, 10)).Scan(&referenced)
		if err != nil {
			return fmt.Errorf("count agent references: %w", err)
		}
		if referenced > 0 {
			return store.ErrAgentReferenced
		}
		return models.NewAgentQuerySet(ctx, bind(tx)).IDEq(id).Delete()
	})
}

func requireIdle(ctx context.Context, tx *sql.Tx, id int64) error {
	var running int
	err := tx.QueryRowContext(ctx, `SELECT count(*) FROM executions e JOIN issues i ON i.id = e.issue_id
		WHERE e.phase IN `+runningPhases+` AND (i.assignee_id = ?1 OR i.reviewer_id = ?1)`, id).Scan(&running)
	if err != nil {
		return fmt.Errorf("check agent executions: %w", err)
	}
	if running > 0 {
		return store.ErrAgentBusy
	}
	return nil
}

var storedTimeLayouts = []string{"2006-01-02 15:04:05.999999999 -0700 MST", "2006-01-02 15:04:05.999999999-07:00", "2006-01-02 15:04:05.999999999", time.RFC3339Nano}

func parseStoredTime(value string) (time.Time, error) {
	var parseErr error
	for _, layout := range storedTimeLayouts {
		parsed, err := time.Parse(layout, value)
		if err == nil {
			return parsed.UTC(), nil
		}
		parseErr = err
	}
	return time.Time{}, parseErr
}

func (s *Store) AgentActivity(ctx context.Context) ([]api.Activity, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT p.agent_id, count(*), max(coalesce(t.ended_at, t.created_at))
		FROM execution_turns t JOIN execution_sessions se ON se.id = t.session_id
		JOIN execution_participants p ON p.id = se.participant_id
		GROUP BY p.agent_id ORDER BY p.agent_id`)
	if err != nil {
		return nil, err
	}
	activity := []api.Activity{}
	for rows.Next() {
		var (
			row  api.Activity
			last string
		)
		if err := rows.Scan(&row.AgentID, &row.Runs, &last); err != nil {
			return nil, finishRows(rows, "close Team activity rows", err)
		}
		if row.LastActive, err = parseStoredTime(last); err != nil {
			return nil, finishRows(rows, "read Team activity time", err)
		}
		activity = append(activity, row)
	}
	return activity, finishRows(rows, "close Team activity rows", rows.Err())
}
