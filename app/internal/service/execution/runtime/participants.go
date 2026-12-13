package runtime

import (
	"context"

	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"
)

// GetParticipantDetail is a trusted desktop read of one participant.
func (s *Service) GetParticipantDetail(ctx context.Context, participantID string) (runtimeapi.ParticipantDetail, error) {
	record, err := s.store.GetParticipantDetail(ctx, participantID)
	return record, s.translate(ctx, "get participant", err)
}

// ListParticipantDetails is a trusted desktop read of an objective's participants.
func (s *Service) ListParticipantDetails(ctx context.Context, objectiveID string) ([]runtimeapi.ParticipantDetail, error) {
	records, err := s.store.ListParticipantDetails(ctx, objectiveID)
	return records, s.translate(ctx, "list participants", err)
}
