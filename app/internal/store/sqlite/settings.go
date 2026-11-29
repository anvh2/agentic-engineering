package sqlite

import (
	"context"
	"database/sql"
	"errors"
)

func (s *Coordination) DesktopSettings(ctx context.Context) (map[string]float64, error) {
	var approval, budget float64
	err := s.db.QueryRowContext(ctx, "SELECT approval, budget FROM desktop_settings WHERE id = 1").Scan(&approval, &budget)
	if errors.Is(err, sql.ErrNoRows) {
		return map[string]float64{}, nil
	}
	if err != nil {
		return nil, err
	}
	return map[string]float64{"approval": approval, "budget": budget}, nil
}

func (s *Coordination) SaveDesktopSettings(ctx context.Context, settings map[string]float64, importing bool) error {
	conflict := "ON CONFLICT(id) DO UPDATE SET approval = excluded.approval, budget = excluded.budget"
	if importing {
		conflict = "ON CONFLICT(id) DO NOTHING"
	}
	_, err := s.db.ExecContext(ctx, "INSERT INTO desktop_settings(id, approval, budget) VALUES (1, ?, ?) "+conflict,
		settings["approval"], settings["budget"])
	return err
}
