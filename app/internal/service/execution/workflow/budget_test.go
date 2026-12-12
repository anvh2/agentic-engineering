package workflow

import (
	"context"
	"errors"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	configuration "github.com/anvh2/agentic-engineering/app/internal/service/configuration/model"
	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
)

type unavailableSpendStore struct{ Runtime }

func (unavailableSpendStore) ObjectiveSpend(context.Context, string) (observability.SpendTotals, error) {
	return observability.SpendTotals{}, errors.New("sqlite unavailable")
}

func TestHardBudgetStopsWhenSpendPersistenceCannotBeRead(t *testing.T) {
	s := &Service{runtime: unavailableSpendStore{}, settings: func(context.Context) (configuration.DesktopSettings, error) {
		return configuration.DesktopSettings{BudgetCents: 100, BudgetEnforcement: configuration.BudgetEnforcementHard}, nil
	}}
	e := &execution{}
	e.view.ObjectiveID = "objective"
	if _, err := s.budgetGate(t.Context(), e, nil, nil, "claude"); !errors.Is(err, erp.IssueBudgetUnverifiable) {
		t.Fatalf("unreadable persisted spend must stop HARD before a turn: %v", err)
	}
	if len(e.view.Activity) != 1 || e.view.Activity[0].Kind != "budget" {
		t.Fatalf("the failure decision must remain visible: %+v", e.view.Activity)
	}
}
