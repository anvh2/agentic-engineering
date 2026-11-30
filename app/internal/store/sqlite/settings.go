package sqlite

import (
	"context"
	"database/sql"
	"errors"

	"github.com/anvh2/agentic-engineering/app/internal/models/team"
)

func (s *Coordination) DesktopSettings(ctx context.Context) (team.DesktopSettings, error) {
	var (
		approval    int
		budgetCents int64
		budgetUSD   float64
		currency    string
	)
	err := s.db.QueryRowContext(ctx, "SELECT approval, budget_cents, budget, currency FROM desktop_settings WHERE id = 1").
		Scan(&approval, &budgetCents, &budgetUSD, &currency)
	if errors.Is(err, sql.ErrNoRows) {
		return team.DesktopSettings{Currency: "USD"}, nil
	}
	if err != nil {
		return team.DesktopSettings{}, err
	}
	return team.DesktopSettings{
		Approval:    approval == 1,
		BudgetCents: budgetCents,
		BudgetUSD:   float64(budgetCents) / 100.0,
		Currency:    currency,
	}, nil
}

func (s *Coordination) SaveDesktopSettings(ctx context.Context, settings team.DesktopSettings, importing bool) error {
	approval := 0
	if settings.Approval {
		approval = 1
	}
	currency := settings.Currency
	if currency == "" {
		currency = "USD"
	}
	budgetUSD := float64(settings.BudgetCents) / 100.0
	conflict := "ON CONFLICT(id) DO UPDATE SET approval = excluded.approval, budget = excluded.budget, budget_cents = excluded.budget_cents, currency = excluded.currency"
	if importing {
		conflict = "ON CONFLICT(id) DO NOTHING"
	}
	_, err := s.db.ExecContext(ctx, "INSERT INTO desktop_settings(id, approval, budget, budget_cents, currency) VALUES (1, ?, ?, ?, ?) "+conflict,
		approval, budgetUSD, settings.BudgetCents, currency)
	return err
}
