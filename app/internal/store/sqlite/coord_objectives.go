package sqlite

import (
	"context"
	"encoding/json"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/models/coordination"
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
	_, err := s.queries.ExecContext(ctx, `INSERT INTO objectives(id, project_id, title, description, acceptance_criteria, status, wake_budget, created_at, updated_at)
        VALUES (?, ?, ?, ?, ?, 'active', ?, ?, ?)`, record.ID, record.ProjectID, record.Title, record.Description,
		record.AcceptanceCriteria, record.WakeBudget, stamp, stamp)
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
	_, err = s.queries.ExecContext(ctx, `INSERT INTO participants
        (id, objective_id, handle, agent, role, workdir, created_at, agent_id, agent_name, model, knowledge_root, languages_json, assigned_json, duty)
        VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.ObjectiveID, p.Handle, p.Agent, p.Role, p.Workdir, createdAt.Format(time.RFC3339Nano),
		p.AgentID, p.Name, p.Model, p.KnowledgeRoot, string(languages), string(assigned), p.Duty)
	return err
}

func (s *Coordination) FindObjective(ctx context.Context, objectiveID string) (coordination.ObjectiveView, error) {
	var view coordination.ObjectiveView
	err := s.queries.QueryRowContext(ctx, `SELECT id, title, description, acceptance_criteria, status FROM objectives WHERE id = ?`, objectiveID).
		Scan(&view.ID, &view.Title, &view.Description, &view.AcceptanceCriteria, &view.Status)
	return view, missing(err)
}

func (s *Coordination) ListObjectiveParticipants(ctx context.Context, objectiveID string) (_ []coordination.Participant, err error) {
	rows, err := s.queries.QueryContext(ctx, `SELECT handle, agent, agent_id, agent_name, role, duty FROM participants WHERE objective_id = ? ORDER BY handle`, objectiveID)
	if err != nil {
		return nil, err
	}
	defer func() { err = finishRows(rows, "close objective participant rows", err) }()
	var participants []coordination.Participant
	for rows.Next() {
		var p coordination.Participant
		if err := rows.Scan(&p.Handle, &p.Agent, &p.AgentID, &p.Name, &p.Role, &p.Duty); err != nil {
			return nil, err
		}
		participants = append(participants, p)
	}
	return participants, rows.Err()
}
