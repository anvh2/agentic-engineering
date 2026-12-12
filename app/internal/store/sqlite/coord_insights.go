package sqlite

import (
	"context"
	"database/sql"
	"strings"

	coordination "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
)

// ListTurns is a trusted desktop query. The MCP agent interface intentionally
// offers no cross-session event or billing access.
func (s *Coordination) ListTurns(ctx context.Context, objectiveID string, limit int) ([]coordination.TurnSummary, error) {
	rows, err := s.queries.QueryContext(ctx, `SELECT t.id, t.session_id, p.id, p.username, p.agent, p.agent_id, p.agent_name, p.role,
		t.trigger, t.state, t.started_at, t.ended_at, t.tool_failures, t.log_path, t.log_sha256,
		t.native_error, t.final_text, se.native_session_id
		FROM execution_turns t JOIN execution_sessions se ON se.id = t.session_id
		JOIN execution_participants p ON p.id = se.participant_id
		WHERE p.generation = ?
		ORDER BY t.started_at DESC, t.id DESC LIMIT ?`, objectiveID, limit)
	if err != nil {
		return nil, err
	}
	out := []coordination.TurnSummary{}
	for rows.Next() {
		var (
			turn    coordination.TurnSummary
			started string
			ended   sql.NullString
		)
		if err := rows.Scan(&turn.TurnID, &turn.SessionID, &turn.ParticipantID,
			&turn.Username, &turn.Agent, &turn.AgentID, &turn.Name, &turn.Role, &turn.Trigger, &turn.State,
			&started, &ended, &turn.ToolFailures, &turn.LogPath, &turn.LogSHA256,
			&turn.NativeError, &turn.FinalText, &turn.NativeSessionID); err != nil {
			return nil, finishRows(rows, "close turn rows", err)
		}
		turn.StartedAt, err = parseTS(started)
		if err != nil {
			return nil, finishRows(rows, "close turn rows", err)
		}
		if ended.Valid {
			t, err := parseTS(ended.String)
			if err != nil {
				return nil, finishRows(rows, "close turn rows", err)
			}
			turn.EndedAt = &t
		}
		out = append(out, turn)
	}
	if err := rows.Err(); err != nil {
		return nil, finishRows(rows, "close turn rows", err)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	usage, err := s.turnUsage(ctx, out)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Usage = usage[out[i].TurnID]
	}
	return out, nil
}

func (s *Coordination) turnUsage(ctx context.Context, turns []coordination.TurnSummary) (map[string][]observability.TurnUsageSummary, error) {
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
func (s *Coordination) ObjectiveSpend(ctx context.Context, objectiveID string) (observability.SpendTotals, error) {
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
