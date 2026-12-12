package sqlite

import (
	"context"
	"database/sql"
	"errors"

	team "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
)

func (s *Coordination) DesktopSettings(ctx context.Context) (team.DesktopSettings, error) {
	var settings team.DesktopSettings
	err := s.db.QueryRowContext(ctx, "SELECT budget_cents, currency, budget_enforcement, native_profile, knowledge_loading FROM desktop_settings WHERE id = 1").
		Scan(&settings.BudgetCents, &settings.Currency, &settings.BudgetEnforcement, &settings.NativeProfile, &settings.KnowledgeLoading)
	if errors.Is(err, sql.ErrNoRows) {
		return team.DefaultDesktopSettings(), nil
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
	conflict := "ON CONFLICT(id) DO UPDATE SET budget_cents = excluded.budget_cents, currency = excluded.currency, budget_enforcement = excluded.budget_enforcement, native_profile = excluded.native_profile, knowledge_loading = excluded.knowledge_loading"
	if importing {
		conflict = "ON CONFLICT(id) DO NOTHING"
	}
	_, err := s.db.ExecContext(ctx, "INSERT INTO desktop_settings(id, budget_cents, currency, budget_enforcement, native_profile, knowledge_loading) VALUES (1, ?, ?, ?, ?, ?) "+conflict,
		settings.BudgetCents, currency, enforcement, settings.Profile(), settings.Loading())
	return err
}
