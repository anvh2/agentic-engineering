package core

import "context"

func (s *Service) GetParticipantRecord(ctx context.Context, participantID string) (ParticipantRecord, error) {
	record, err := s.store.GetParticipantRecord(ctx, participantID)
	return record, s.translate(ctx, "get participant", err)
}

func (s *Service) ListParticipantRecords(ctx context.Context, objectiveID string) ([]ParticipantRecord, error) {
	records, err := s.store.ListParticipantRecords(ctx, objectiveID)
	return records, s.translate(ctx, "list participants", err)
}
