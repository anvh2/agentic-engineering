package sqlite

import (
	"context"
	"encoding/json"

	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
)

func (s *Store) GetParticipantRecord(ctx context.Context, participantID string) (runtimemodel.ParticipantRecord, error) {
	var row runtimemodel.ParticipantRow
	if err := runtimemodel.NewParticipantRowQuerySet(ctx, s.orm).IDEq(participantID).One(&row); err != nil {
		return runtimemodel.ParticipantRecord{}, missing(err)
	}
	return participantRecord(row)
}

// ListParticipantRecords is a trusted desktop read, not a discoverable MCP
// tool. Workdirs are never accepted from bearer-token-authenticated agents.
func (s *Store) ListParticipantRecords(ctx context.Context, objectiveID string) ([]runtimemodel.ParticipantRecord, error) {
	rows, err := s.participantRows(ctx, objectiveID)
	if err != nil {
		return nil, err
	}
	records := make([]runtimemodel.ParticipantRecord, 0, len(rows))
	for _, row := range rows {
		record, err := participantRecord(row)
		if err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	return records, nil
}

// participantRows returns a generation's participants by username.
func (s *Store) participantRows(ctx context.Context, objectiveID string) ([]runtimemodel.ParticipantRow, error) {
	var rows []runtimemodel.ParticipantRow
	err := runtimemodel.NewParticipantRowQuerySet(ctx, s.orm).GenerationEq(objectiveID).OrderAscByUsername().All(&rows)
	return rows, err
}

func participantRecord(row runtimemodel.ParticipantRow) (runtimemodel.ParticipantRecord, error) {
	record := runtimemodel.ParticipantRecord{
		ID:            row.ID,
		ObjectiveID:   row.Generation,
		Username:      row.Username,
		Agent:         row.Agent,
		Role:          row.Role,
		Workdir:       row.Workdir,
		AgentID:       row.AgentID,
		Name:          row.AgentName,
		Model:         row.Model,
		KnowledgeRoot: row.KnowledgeRoot,
		Duty:          row.Duty,
	}
	if err := json.Unmarshal([]byte(row.Languages), &record.Languages); err != nil {
		return runtimemodel.ParticipantRecord{}, err
	}
	if err := json.Unmarshal([]byte(row.Assigned), &record.Assigned); err != nil {
		return runtimemodel.ParticipantRecord{}, err
	}
	return record, nil
}
