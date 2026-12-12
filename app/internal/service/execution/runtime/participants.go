package runtime

import (
	"context"

	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
)

// GetParticipantRecord is a trusted desktop read of one participant.
func (s *Service) GetParticipantRecord(ctx context.Context, participantID string) (runtimemodel.ParticipantRecord, error) {
	record, err := s.store.GetParticipantRecord(ctx, participantID)
	return record, s.translate(ctx, "get participant", err)
}

// ListParticipantRecords is a trusted desktop read of an objective's participants.
func (s *Service) ListParticipantRecords(ctx context.Context, objectiveID string) ([]runtimemodel.ParticipantRecord, error) {
	records, err := s.store.ListParticipantRecords(ctx, objectiveID)
	return records, s.translate(ctx, "list participants", err)
}
