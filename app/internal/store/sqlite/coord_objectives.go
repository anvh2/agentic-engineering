package sqlite

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	coordination "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func (s *Coordination) InsertProject(ctx context.Context, project coordination.Project, createdAt time.Time) error {
	_, err := s.queries.ExecContext(ctx, `INSERT INTO projects(id, name, description, created_at) VALUES (?, ?, ?, ?)`,
		project.ID, project.Name, project.Description, createdAt.Format(time.RFC3339Nano))
	return err
}

func (s *Coordination) RequireProject(ctx context.Context, projectID string) error {
	var one int
	return missing(s.queries.QueryRowContext(ctx, `SELECT 1 FROM projects WHERE id = ?`, projectID).Scan(&one))
}

func (s *Coordination) InsertObjective(ctx context.Context, record coordination.Objective, createdAt time.Time) error {
	stamp := createdAt.Format(time.RFC3339Nano)
	_, err := s.queries.ExecContext(ctx, `INSERT INTO objectives(id, project_id, title, description, status, wake_budget, created_at, updated_at)
        VALUES (?, ?, ?, ?, 'ACTIVE', 0, ?, ?)`, record.ID, record.ProjectID, record.Title, record.Description,
		stamp, stamp)
	return err
}

func (s *Coordination) InsertParticipant(ctx context.Context, p coordination.ParticipantRecord, createdAt time.Time) error {
	languages, err := json.Marshal(p.Languages)
	if err != nil {
		return err
	}
	assigned, err := json.Marshal(p.Assigned)
	if err != nil {
		return err
	}
	// A participant names its Team agent by UID, and its runs are attributed
	// through it. The agent must exist when the participant is written: with the
	// delete guard, which counts participants in its own write transaction, no
	// participant can name a deleted agent. Objectives without Team agents use
	// an empty UID.
	result, err := s.queries.ExecContext(ctx, `INSERT INTO participants
        (id, objective_id, username, agent, role, workdir, created_at, agent_id, agent_name, model, knowledge_root, languages, assigned, duty)
        SELECT ?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?13, ?14
        WHERE ?8 = '' OR EXISTS (SELECT 1 FROM agents WHERE uid = ?8)`,
		p.ID, p.ObjectiveID, p.Username, p.Agent, p.Role, p.Workdir, createdAt.Format(time.RFC3339Nano),
		p.AgentID, p.Name, p.Model, p.KnowledgeRoot, string(languages), string(assigned), p.Duty)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n == 1 {
		return err
	}
	return fmt.Errorf("%w: the participant's Team agent %q does not exist", store.ErrMissing, p.AgentID)
}

func (s *Coordination) FindObjective(ctx context.Context, objectiveID string) (coordination.ObjectiveView, error) {
	var view coordination.ObjectiveView
	err := s.queries.QueryRowContext(ctx, `SELECT id, title, description, status FROM objectives WHERE id = ?`, objectiveID).
		Scan(&view.ID, &view.Title, &view.Description, &view.Status)
	return view, missing(err)
}

func (s *Coordination) ListObjectiveParticipants(ctx context.Context, objectiveID string) (_ []coordination.Participant, err error) {
	rows, err := s.queries.QueryContext(ctx, `SELECT username, agent, agent_id, agent_name, role, duty FROM participants WHERE objective_id = ? ORDER BY username`, objectiveID)
	if err != nil {
		return nil, err
	}
	defer func() { err = finishRows(rows, "close objective participant rows", err) }()
	var participants []coordination.Participant
	for rows.Next() {
		var p coordination.Participant
		if err := rows.Scan(&p.Username, &p.Agent, &p.AgentID, &p.Name, &p.Role, &p.Duty); err != nil {
			return nil, err
		}
		participants = append(participants, p)
	}
	return participants, rows.Err()
}

func (s *Coordination) SettleObjective(ctx context.Context, objectiveID, status string, at time.Time) error {
	var active, running int
	err := s.queries.QueryRowContext(ctx, `SELECT o.status = 'ACTIVE',
		(SELECT COUNT(*) FROM turns t JOIN sessions se ON se.id = t.session_id JOIN participants p ON p.id = se.participant_id
		 WHERE p.objective_id = o.id AND t.state = 'RUNNING') FROM objectives o WHERE o.id = ?`, objectiveID).Scan(&active, &running)
	if err != nil {
		return missing(err)
	}
	if active == 0 {
		return nil // already settled; its sessions were closed with it
	}
	if running > 0 {
		return store.ErrStale
	}
	stamp := at.Format(time.RFC3339Nano)
	if _, err := s.queries.ExecContext(ctx, `UPDATE sessions SET state = 'CLOSED', closed_at = ? WHERE state = 'ACTIVE'
		AND participant_id IN (SELECT id FROM participants WHERE objective_id = ?)`, stamp, objectiveID); err != nil {
		return err
	}
	return singleWrite(s.queries.ExecContext(ctx, `UPDATE objectives SET status = ?, updated_at = ? WHERE id = ? AND status = 'ACTIVE'`, status, stamp, objectiveID))
}
