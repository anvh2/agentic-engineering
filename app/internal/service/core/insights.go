package core

import "context"

// ListTurns is a trusted desktop query.
func (s *Service) ListTurns(ctx context.Context, objectiveID string, limit int) ([]TurnSummary, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	out, err := s.store.ListTurns(ctx, objectiveID, limit)
	return out, s.translate(ctx, "list turns", err)
}

// ObjectiveSpend is the whole recorded spend of an objective: a trusted desktop
// query with no page limit, so budget enforcement never sees a truncated history.
func (s *Service) ObjectiveSpend(ctx context.Context, objectiveID string) (SpendTotals, error) {
	out, err := s.store.ObjectiveSpend(ctx, objectiveID)
	return out, s.translate(ctx, "objective spend", err)
}
