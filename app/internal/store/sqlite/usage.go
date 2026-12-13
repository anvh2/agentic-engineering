package sqlite

import (
	"context"
	"time"

	"gorm.io/gorm/clause"

	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
)

// turnUsage reads what the harness reported for the given turns, by turn.
func (s *Store) turnUsage(ctx context.Context, turns []runtimemodel.TurnSummary) (map[string][]observability.TurnUsageSummary, error) {
	usage := make(map[string][]observability.TurnUsageSummary, len(turns))
	if len(turns) == 0 {
		return usage, nil
	}
	ids := make([]string, len(turns))
	for i, turn := range turns {
		ids[i] = turn.TurnID
	}
	var rows []observability.UsageRow
	err := observability.NewUsageRowQuerySet(ctx, s.orm).TurnIDIn(ids...).
		OrderAscByTurnID().OrderAscByProvider().OrderAscByModel().All(&rows)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		usage[*row.TurnID] = append(usage[*row.TurnID], observability.TurnUsageSummary{
			Provider: row.Provider, Model: row.Model,
			UncachedInput: row.UncachedInput, CacheRead: row.CacheRead, CacheWrite: row.CacheWrite, Output: row.Output,
			Reasoning: row.Reasoning, CostUSD: row.CostUSDEstimate, CostKind: row.CostKind,
			PeakContext: row.PeakContext, Coverage: row.Coverage,
		})
	}
	return usage, nil
}

// ObjectiveSpend aggregates the whole objective in the database. Costs are
// rounded per usage row to micro-dollars, exactly as the budget compares them.
// Only execution turns have a generation; a chat reply is never part of it.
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

// InsertUsage keeps the first report of a turn for one model.
func (s *Store) InsertUsage(ctx context.Context, usage observability.UsageRecord) error {
	coverage := usage.Coverage
	if coverage == "" {
		coverage = observability.UsageCoverageComplete
	}
	row := observability.UsageRow{
		TurnID:               &usage.TurnID,
		Provider:             usage.Provider,
		Model:                usage.Model,
		UncachedInput:        usage.UncachedInput,
		CacheRead:            usage.CacheRead,
		CacheWrite:           usage.CacheWrite,
		Output:               usage.Output,
		Reasoning:            usage.Reasoning,
		CostUSDEstimate:      usage.CostUSD,
		CostKind:             usage.CostKind,
		NormalizationVersion: usage.NormalizationVersion,
		Raw:                  usage.Raw,
		Cumulative:           usage.Cumulative,
		PeakContext:          usage.PeakContext,
		Coverage:             coverage,
		CreatedAt:            usage.CreatedAt.Format(time.RFC3339Nano),
	}
	return row.Create(s.orm.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}))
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
		var r observability.UsageRecord
		if err := rows.Scan(&r.TurnID, &r.UncachedInput, &r.CacheRead, &r.CacheWrite, &r.Output, &r.Reasoning,
			&r.CostUSD, &r.Cumulative, &r.Coverage); err != nil {
			return nil, finishRows(rows, "close session usage rows", err)
		}
		r.Provider, r.Model = provider, model
		out = append(out, r)
	}
	return out, finishRows(rows, "close session usage rows", rows.Err())
}
