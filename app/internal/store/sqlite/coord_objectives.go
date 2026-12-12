package sqlite

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	coordination "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func (s *Coordination) InsertGeneration(ctx context.Context, executionUID, generation string) error {
	result, err := s.queries.ExecContext(ctx, `UPDATE executions SET generation = ?, accepted_at = NULL WHERE uid = ?`, generation, executionUID)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n == 1 {
		return err
	}
	return fmt.Errorf("%w: the execution %q does not exist", store.ErrMissing, executionUID)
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
	// participant can name a deleted agent. Participants without a Team agent use
	// an empty UID.
	result, err := s.queries.ExecContext(ctx, `INSERT INTO execution_participants
        (id, execution_id, generation, username, agent, role, workdir, created_at, agent_id, agent_name, model, knowledge_root, languages, assigned, duty)
        SELECT ?1, e.id, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?13, ?14
        FROM executions e WHERE e.uid = ?15 AND (?8 = '' OR EXISTS (SELECT 1 FROM agents WHERE uid = ?8))`,
		p.ID, p.ObjectiveID, p.Username, p.Agent, p.Role, p.Workdir, createdAt.Format(time.RFC3339Nano),
		p.AgentID, p.Name, p.Model, p.KnowledgeRoot, string(languages), string(assigned), p.Duty, p.ExecutionUID)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n == 1 {
		return err
	}
	return fmt.Errorf("%w: the execution %q or the participant's Team agent %q does not exist", store.ErrMissing, p.ExecutionUID, p.AgentID)
}

func (s *Coordination) FindObjective(ctx context.Context, objectiveID string) (coordination.ObjectiveView, error) {
	var view coordination.ObjectiveView
	err := s.queries.QueryRowContext(ctx, `SELECT p.generation, i.title, i.description,
		CASE WHEN e.generation <> p.generation OR e.generation IS NULL THEN 'CANCELLED'
		     WHEN e.accepted_at IS NOT NULL THEN 'DONE' ELSE 'ACTIVE' END
		FROM (SELECT generation, execution_id FROM execution_participants WHERE generation = ? LIMIT 1) p
		JOIN executions e ON e.id = p.execution_id JOIN issues i ON i.id = e.issue_id`, objectiveID).
		Scan(&view.ID, &view.Title, &view.Description, &view.Status)
	return view, missing(err)
}

func (s *Coordination) ListObjectiveParticipants(ctx context.Context, objectiveID string) (_ []coordination.Participant, err error) {
	rows, err := s.queries.QueryContext(ctx, `SELECT username, agent, agent_id, agent_name, role, duty FROM execution_participants WHERE generation = ? ORDER BY username`, objectiveID)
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

func (s *Coordination) SettleObjective(ctx context.Context, objectiveID string, at time.Time) error {
	var running int
	if err := s.queries.QueryRowContext(ctx, `SELECT COUNT(*) FROM execution_turns t
		JOIN execution_sessions se ON se.id = t.session_id JOIN execution_participants p ON p.id = se.participant_id
		WHERE p.generation = ? AND t.state = 'RUNNING'`, objectiveID).Scan(&running); err != nil {
		return err
	}
	if running > 0 {
		return store.ErrStale
	}
	_, err := s.queries.ExecContext(ctx, `UPDATE execution_sessions SET state = 'CLOSED', closed_at = ? WHERE state = 'ACTIVE'
		AND participant_id IN (SELECT id FROM execution_participants WHERE generation = ?)`, at.Format(time.RFC3339Nano), objectiveID)
	return err
}

func (s *Coordination) MarkObjectiveAccepted(ctx context.Context, objectiveID string, at time.Time) error {
	_, err := s.queries.ExecContext(ctx, `UPDATE executions SET accepted_at = ? WHERE generation = ? AND accepted_at IS NULL`,
		at.Format(time.RFC3339Nano), objectiveID)
	return err
}
