package core

import "context"

// PendingWakeParticipants finds initialized participants due for a wake.
func (s *Service) PendingWakeParticipants(ctx context.Context, limit int) ([]ParticipantRecord, error) {
	if limit < 1 || limit > 32 {
		limit = 8
	}
	out, err := s.store.PendingWakeParticipants(ctx, limit)
	return out, s.translate(ctx, "list pending wakes", err)
}
