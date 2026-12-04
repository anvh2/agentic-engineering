package sqlite

import (
	"context"
	"database/sql"
	"errors"

	"github.com/anvh2/agentic-engineering/app/internal/models/team"
)

func (s *Coordination) DesktopSettings(ctx context.Context) (team.DesktopSettings, error) {
	var settings team.DesktopSettings
	err := s.db.QueryRowContext(ctx, "SELECT budget_cents, currency, budget_enforcement FROM desktop_settings WHERE id = 1").
		Scan(&settings.BudgetCents, &settings.Currency, &settings.BudgetEnforcement)
	if errors.Is(err, sql.ErrNoRows) {
		return team.DesktopSettings{Currency: team.CurrencyUSD, BudgetEnforcement: team.BudgetEnforcementWarn}, nil
	}
	if err != nil {
		return team.DesktopSettings{}, err
	}
	return settings, nil
}

func (s *Coordination) SaveDesktopSettings(ctx context.Context, settings team.DesktopSettings, importing bool) error {
	currency := settings.Currency
	if currency == "" {
		currency = team.CurrencyUSD
	}
	enforcement := settings.Enforcement()
	conflict := "ON CONFLICT(id) DO UPDATE SET budget_cents = excluded.budget_cents, currency = excluded.currency, budget_enforcement = excluded.budget_enforcement"
	if importing {
		conflict = "ON CONFLICT(id) DO NOTHING"
	}
	_, err := s.db.ExecContext(ctx, "INSERT INTO desktop_settings(id, budget_cents, currency, budget_enforcement) VALUES (1, ?, ?, ?) "+conflict,
		settings.BudgetCents, currency, enforcement)
	return err
}
