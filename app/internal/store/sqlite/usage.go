package sqlite

import (
	"context"
	"database/sql"
	"strings"
	"time"

	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
)

func (s *Store) turnUsage(ctx context.Context, turns []runtimemodel.TurnSummary) (map[string][]observability.TurnUsageSummary, error) {
	usage := make(map[string][]observability.TurnUsageSummary, len(turns))
	if len(turns) == 0 {
		return usage, nil
	}
	args := make([]any, 0, len(turns))
	placeholders := make([]string, 0, len(turns))
	for _, turn := range turns {
		args = append(args, turn.TurnID)
		placeholders = append(placeholders, "?")
	}
	query := `SELECT turn_id, provider, model, uncached_input, cache_read,
		cache_write, output, reasoning, cost_usd_estimate, cost_kind, peak_context, coverage
		FROM usage WHERE turn_id IN (` + strings.Join(placeholders, ",") + `) ORDER BY turn_id, provider, model`
	rows, err := s.queries.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var (
			turnID                                    string
			u                                         observability.TurnUsageSummary
			input, cached, written, output, reasoning sql.NullInt64
			peak                                      sql.NullInt64
			cost                                      sql.NullFloat64
		)
		if err := rows.Scan(&turnID, &u.Provider, &u.Model, &input, &cached, &written,
			&output, &reasoning, &cost, &u.CostKind, &peak, &u.Coverage); err != nil {
			return nil, finishRows(rows, "close usage rows", err)
		}
		if input.Valid {
			n := input.Int64
			u.UncachedInput = &n
		}
		if cached.Valid {
			n := cached.Int64
			u.CacheRead = &n
		}
		if written.Valid {
			n := written.Int64
			u.CacheWrite = &n
		}
		if output.Valid {
			n := output.Int64
			u.Output = &n
		}
		if reasoning.Valid {
			n := reasoning.Int64
			u.Reasoning = &n
		}
		if cost.Valid {
			n := cost.Float64
			u.CostUSD = &n
		}
		if peak.Valid {
			n := peak.Int64
			u.PeakContext = &n
		}
		usage[turnID] = append(usage[turnID], u)
	}
	if err := rows.Err(); err != nil {
		return nil, finishRows(rows, "close usage rows", err)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	return usage, nil
}

// ObjectiveSpend aggregates the whole objective in the database. Costs are
// rounded per usage row to micro-dollars, exactly as the budget compares them.
func (s *Store) ObjectiveSpend(ctx context.Context, objectiveID string) (observability.SpendTotals, error) {
	var totals observability.SpendTotals
	err := s.queries.QueryRowContext(ctx, `SELECT
		COALESCE(SUM(CASE WHEN u.cost_usd_estimate IS NOT NULL THEN CAST(ROUND(u.cost_usd_estimate * 1000000) AS INTEGER) END), 0),
		COUNT(CASE WHEN u.cost_usd_estimate IS NOT NULL THEN 1 END),
		COUNT(CASE WHEN u.cost_usd_estimate IS NULL THEN 1 END)
		FROM usage u JOIN execution_turns t ON t.id = u.turn_id
		JOIN execution_sessions se ON se.id = t.session_id
		JOIN execution_participants p ON p.id = se.participant_id
		WHERE p.generation = ?`, objectiveID).Scan(&totals.CostMicroUSD, &totals.ReportedRecords, &totals.UnreportedRecords)
	if err != nil {
		return totals, err
	}
	err = s.queries.QueryRowContext(ctx, `SELECT COUNT(*),
		COUNT(CASE WHEN t.state <> 'RUNNING' AND (NOT EXISTS (SELECT 1 FROM usage r WHERE r.turn_id = t.id)
			OR EXISTS (SELECT 1 FROM usage r WHERE r.turn_id = t.id AND r.coverage = 'PARTIAL')) THEN 1 END)
		FROM execution_turns t JOIN execution_sessions se ON se.id = t.session_id
		JOIN execution_participants p ON p.id = se.participant_id
		WHERE p.generation = ?`, objectiveID).Scan(&totals.TurnsCounted, &totals.TurnsWithoutUsage)
	return totals, err
}

func (s *Store) FindPreviousUsage(ctx context.Context, turnID, provider, model string) (string, error) {
	var previous string
	err := s.queries.QueryRowContext(ctx, `SELECT r.cumulative FROM usage r JOIN execution_turns t ON t.id = r.turn_id
        WHERE t.session_id = (SELECT session_id FROM execution_turns WHERE id = ?) AND t.id <> ?
        AND r.provider = ? AND r.model = ? AND r.cumulative <> '' ORDER BY t.seq DESC LIMIT 1`,
		turnID, turnID, provider, model).Scan(&previous)
	return previous, missing(err)
}

func (s *Store) InsertUsage(ctx context.Context, usage observability.UsageRecord) error {
	coverage := usage.Coverage
	if coverage == "" {
		coverage = observability.UsageCoverageComplete
	}
	_, err := s.queries.ExecContext(ctx, `INSERT INTO usage(turn_id, provider, model, uncached_input, cache_read, cache_write, output, reasoning, cost_usd_estimate, cost_kind, normalization_version, raw, cumulative, created_at, peak_context, coverage)
        VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(turn_id, provider, model) WHERE turn_id IS NOT NULL DO NOTHING`,
		usage.TurnID, usage.Provider, usage.Model, usage.UncachedInput, usage.CacheRead, usage.CacheWrite, usage.Output,
		usage.Reasoning, usage.CostUSD, usage.CostKind, usage.NormalizationVersion, usage.Raw, usage.Cumulative,
		usage.CreatedAt.Format(time.RFC3339Nano), usage.PeakContext, coverage)
	return err
}

func (s *Store) ListSessionUsage(ctx context.Context, turnID, provider, model string) ([]observability.UsageRecord, error) {
	rows, err := s.queries.QueryContext(ctx, `SELECT r.turn_id, r.uncached_input, r.cache_read, r.cache_write, r.output,
        r.reasoning, r.cost_usd_estimate, r.cumulative, r.coverage FROM usage r JOIN execution_turns t ON t.id = r.turn_id
        WHERE t.session_id = (SELECT session_id FROM execution_turns WHERE id = ?) AND t.id <> ?
        AND t.seq < (SELECT seq FROM execution_turns WHERE id = ?) AND r.provider = ? AND r.model = ? ORDER BY t.seq`,
		turnID, turnID, turnID, provider, model)
	if err != nil {
		return nil, err
	}
	var out []observability.UsageRecord
	for rows.Next() {
		var (
			r                                         observability.UsageRecord
			input, cached, written, output, reasoning sql.NullInt64
			cost                                      sql.NullFloat64
		)
		if err := rows.Scan(&r.TurnID, &input, &cached, &written, &output, &reasoning, &cost, &r.Cumulative, &r.Coverage); err != nil {
			return nil, finishRows(rows, "close session usage rows", err)
		}
		r.Provider, r.Model = provider, model
		r.UncachedInput, r.CacheRead, r.CacheWrite = nullInt(input), nullInt(cached), nullInt(written)
		r.Output, r.Reasoning = nullInt(output), nullInt(reasoning)
		if cost.Valid {
			v := cost.Float64
			r.CostUSD = &v
		}
		out = append(out, r)
	}
	return out, finishRows(rows, "close session usage rows", rows.Err())
}

func nullInt(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	n := v.Int64
	return &n
}
