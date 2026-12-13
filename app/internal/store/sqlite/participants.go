package sqlite

import (
	"context"
	"encoding/json"

	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"

	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
)

func (s *Store) GetParticipantDetail(ctx context.Context, participantID string) (runtimeapi.ParticipantDetail, error) {
	var row runtimemodel.Participant
	if err := runtimemodel.NewParticipantQuerySet(ctx, s.orm).IDEq(participantID).One(&row); err != nil {
		return runtimeapi.ParticipantDetail{}, missing(err)
	}
	return participantDetail(row)
}

// ListParticipantDetails is a trusted desktop read, not a discoverable MCP
// tool. Workdirs are never accepted from bearer-token-authenticated agents.
func (s *Store) ListParticipantDetails(ctx context.Context, objectiveID string) ([]runtimeapi.ParticipantDetail, error) {
	rows, err := s.participantRows(ctx, objectiveID)
	if err != nil {
		return nil, err
	}
	records := make([]runtimeapi.ParticipantDetail, 0, len(rows))
	for _, row := range rows {
		record, err := participantDetail(row)
		if err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	return records, nil
}

// participantRows returns a generation's participants by username.
func (s *Store) participantRows(ctx context.Context, objectiveID string) ([]runtimemodel.Participant, error) {
	var rows []runtimemodel.Participant
	err := runtimemodel.NewParticipantQuerySet(ctx, s.orm).GenerationEq(objectiveID).OrderAscByUsername().All(&rows)
	return rows, err
}

func participantDetail(row runtimemodel.Participant) (runtimeapi.ParticipantDetail, error) {
	record := runtimeapi.ParticipantDetail{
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
		return runtimeapi.ParticipantDetail{}, err
	}
	if err := json.Unmarshal([]byte(row.Assigned), &record.Assigned); err != nil {
		return runtimeapi.ParticipantDetail{}, err
	}
	return record, nil
}
