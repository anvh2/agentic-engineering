package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	coordination "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func (s *Coordination) GetParticipantRecord(ctx context.Context, participantID string) (coordination.ParticipantRecord, error) {
	var p coordination.ParticipantRecord
	var languages, assigned string
	err := s.queries.QueryRowContext(ctx, `SELECT id, generation, username, agent, role, workdir, agent_id, agent_name, model, knowledge_root, languages, assigned, duty
		FROM execution_participants WHERE id = ?`, participantID).
		Scan(&p.ID, &p.ObjectiveID, &p.Username, &p.Agent, &p.Role, &p.Workdir, &p.AgentID, &p.Name, &p.Model, &p.KnowledgeRoot, &languages, &assigned, &p.Duty)
	if errors.Is(err, sql.ErrNoRows) {
		return coordination.ParticipantRecord{}, store.ErrMissing
	}
	if err != nil {
		return coordination.ParticipantRecord{}, err
	}
	if err := decodeParticipantConfig(&p, languages, assigned); err != nil {
		return coordination.ParticipantRecord{}, err
	}
	return p, nil
}

func decodeParticipantConfig(p *coordination.ParticipantRecord, languages, assigned string) error {
	if err := json.Unmarshal([]byte(languages), &p.Languages); err != nil {
		return err
	}
	return json.Unmarshal([]byte(assigned), &p.Assigned)
}

// ListParticipantRecords is a trusted desktop read, not a discoverable MCP
// tool. Workdirs are never accepted from bearer-token-authenticated agents.
func (s *Coordination) ListParticipantRecords(ctx context.Context, objectiveID string) ([]coordination.ParticipantRecord, error) {
	rows, err := s.queries.QueryContext(ctx, `SELECT id, generation, username, agent, role, workdir, agent_id, agent_name, model, knowledge_root, languages, assigned, duty
		FROM execution_participants WHERE generation = ? ORDER BY username`, objectiveID)
	if err != nil {
		return nil, err
	}
	out := []coordination.ParticipantRecord{}
	for rows.Next() {
		var p coordination.ParticipantRecord
		var languages, assigned string
		if err := rows.Scan(&p.ID, &p.ObjectiveID, &p.Username, &p.Agent, &p.Role, &p.Workdir, &p.AgentID, &p.Name, &p.Model, &p.KnowledgeRoot, &languages, &assigned, &p.Duty); err != nil {
			return nil, finishRows(rows, "close participant rows", err)
		}
		if err := decodeParticipantConfig(&p, languages, assigned); err != nil {
			return nil, finishRows(rows, "close participant rows", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, finishRows(rows, "close participant rows", err)
	}
	if err := finishRows(rows, "close participant rows", nil); err != nil {
		return nil, err
	}
	return out, nil
}
