package runtime

import (
	"context"

	observabilityapi "github.com/anvh2/agentic-engineering/app/internal/service/observability/api"

	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"
)

func (s *Service) ListTurns(ctx context.Context, objectiveID string, limit int) ([]runtimeapi.TurnSummary, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	out, err := s.store.ListTurns(ctx, objectiveID, limit)
	return out, s.translate(ctx, "list turns", err)
}

func (s *Service) ObjectiveSpend(ctx context.Context, objectiveID string) (observabilityapi.SpendTotals, error) {
	out, err := s.store.ObjectiveSpend(ctx, objectiveID)
	return out, s.translate(ctx, "objective spend", err)
}
