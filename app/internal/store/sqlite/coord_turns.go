package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/store"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	coordination "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
)

// activeGeneration is true for a participant whose generation is its
// execution's current one and was not accepted: the generation turns may run in.
const activeGeneration = `EXISTS (SELECT 1 FROM executions e WHERE e.id = pa.execution_id AND e.generation = pa.generation AND e.accepted_at IS NULL)`

func (s *Coordination) FindTurnParticipant(ctx context.Context, participantID string) (coordination.TurnParticipant, error) {
	var p coordination.TurnParticipant
	err := s.queries.QueryRowContext(ctx, `SELECT pa.generation, pa.username, pa.agent, pa.workdir,
		CASE WHEN `+activeGeneration+` THEN 'ACTIVE' ELSE 'SETTLED' END
        FROM execution_participants pa WHERE pa.id = ?`, participantID).
		Scan(&p.ObjectiveID, &p.Username, &p.Provider, &p.Workdir, &p.Status)
	return p, missing(err)
}

func (s *Coordination) FindActiveSession(ctx context.Context, participantID string) (coordination.TurnSession, error) {
	var session coordination.TurnSession
	// The launch profile is read from the launch record of the session's latest
	// issue run, so no column stores it twice.
	err := s.queries.QueryRowContext(ctx, `SELECT s.id, s.native_session_id, s.binary_path, s.binary_version, s.workdir, s.context_text,
		COALESCE((SELECT json_extract(t.launch, '$.launchProfile') FROM execution_turns t
			WHERE t.session_id = s.id AND t.attempt_id IS NOT NULL ORDER BY t.seq DESC LIMIT 1), '')
		FROM execution_sessions s WHERE s.participant_id = ? AND s.state = 'ACTIVE'`, participantID).
		Scan(&session.ID, &session.NativeID, &session.BinaryPath, &session.BinaryVersion, &session.Workdir, &session.Instructions, &session.LaunchFingerprint)
	return session, missing(err)
}

func (s *Coordination) RetireIdleSession(ctx context.Context, id string, at time.Time) error {
	return singleWrite(s.queries.ExecContext(ctx, `UPDATE execution_sessions SET state = 'CLOSED', closed_at = ?
		WHERE id = ? AND state = 'ACTIVE' AND NOT EXISTS (SELECT 1 FROM execution_turns WHERE session_id = ? AND state = 'RUNNING')`,
		at.Format(time.RFC3339Nano), id, id))
}

func (s *Coordination) InsertSession(ctx context.Context, in coordination.TurnSession) error {
	_, err := s.queries.ExecContext(ctx, `INSERT INTO execution_sessions(id, participant_id, native_session_id, binary_path, binary_version, workdir, context_text, context_digest, state, created_at)
        VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'ACTIVE', ?)`, in.ID, in.ParticipantID, in.NativeID, in.BinaryPath, in.BinaryVersion, in.Workdir,
		in.Instructions, in.InstructionsDigest, in.CreatedAt.Format(time.RFC3339Nano))
	return err
}

func (s *Coordination) InsertTurn(ctx context.Context, in coordination.TurnStart) error {
	_, err := s.queries.ExecContext(ctx, `INSERT INTO execution_turns(id, session_id, seq, trigger, prompt, state, started_at)
        VALUES (?, ?, (SELECT COALESCE(MAX(seq), 0) + 1 FROM execution_turns WHERE session_id = ?), ?, ?, 'RUNNING', ?)`,
		in.ID, in.SessionID, in.SessionID, in.Trigger, in.Prompt, in.StartedAt.Format(time.RFC3339Nano))
	var constraint *sqlite.Error
	if errors.As(err, &constraint) && constraint.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE {
		return store.ErrTurnRunning
	}
	return err
}

func (s *Coordination) FindLiveTurn(ctx context.Context, p coordination.Principal) error {
	var one int
	err := s.queries.QueryRowContext(ctx, `SELECT 1 FROM execution_turns t
        JOIN execution_sessions se ON se.id = t.session_id JOIN execution_participants pa ON pa.id = se.participant_id
        WHERE t.id = ? AND se.id = ? AND pa.id = ? AND pa.username = ? AND pa.duty = ? AND pa.generation = ?
        AND t.state = 'RUNNING' AND se.state = 'ACTIVE' AND `+activeGeneration,
		p.TurnID, p.SessionID, p.ParticipantID, p.Username, p.Duty, p.ObjectiveID).Scan(&one)
	return missing(err)
}

func (s *Coordination) FindTurnPrincipal(ctx context.Context, turnID string) (coordination.Principal, error) {
	var p coordination.Principal
	err := s.queries.QueryRowContext(ctx, `SELECT t.id, se.id, pa.id, pa.username, pa.agent, pa.agent_id, pa.agent_name, pa.role, pa.duty, pa.generation
        FROM execution_turns t
        JOIN execution_sessions se ON se.id = t.session_id
        JOIN execution_participants pa ON pa.id = se.participant_id
        WHERE t.id = ? AND t.state = 'RUNNING' AND se.state = 'ACTIVE' AND `+activeGeneration, turnID).
		Scan(&p.TurnID, &p.SessionID, &p.ParticipantID, &p.Username, &p.Agent, &p.AgentID, &p.AgentName, &p.Role,
			&p.Duty, &p.ObjectiveID)
	return p, missing(err)
}

func (s *Coordination) UpdateNativeSession(ctx context.Context, turnID, nativeID string) error {
	return singleWrite(s.queries.ExecContext(ctx, `UPDATE execution_sessions SET native_session_id = ?
        WHERE id = (SELECT session_id FROM execution_turns WHERE id = ? AND state = 'RUNNING')
        AND (native_session_id = '' OR native_session_id = ?)`, nativeID, turnID, nativeID))
}

func (s *Coordination) FinishTurn(ctx context.Context, result coordination.TurnFinish) error {
	return singleWrite(s.queries.ExecContext(ctx, `UPDATE execution_turns SET state = ?, exit_code = ?, tool_failures = ?, native_error = ?, final_text = ?, log_path = ?, log_sha256 = ?, ended_at = ?
        WHERE id = ? AND state = 'RUNNING'`, result.State, result.ExitCode, result.ToolFailures, result.NativeError,
		result.FinalText, result.LogPath, result.LogSHA256, result.EndedAt.Format(time.RFC3339Nano), result.ID))
}

func (s *Coordination) FailTurnSession(ctx context.Context, turnID string, endedAt time.Time) error {
	return singleWrite(s.queries.ExecContext(ctx, `UPDATE execution_sessions SET state = 'FAILED', closed_at = ?
        WHERE id = (SELECT session_id FROM execution_turns WHERE id = ?) AND state = 'ACTIVE'`,
		endedAt.Format(time.RFC3339Nano), turnID))
}

// InterruptRunningTurns closes the turns a stopped application left running. A
// turn ends at the last activity the application recorded for it, or at its
// start when it recorded none: the moment of recovery (the argument) is when
// the loss was noticed, not when the turn stopped, so downtime would read as
// turn time.
func (s *Coordination) InterruptRunningTurns(ctx context.Context, _ time.Time) (int64, error) {
	res, err := s.queries.ExecContext(ctx, `UPDATE execution_turns SET state = 'INTERRUPTED', native_error = 'application stopped during the turn',
        ended_at = COALESCE((SELECT ev.occurred_at FROM execution_events ev
            WHERE ev.turn_id = execution_turns.id AND ev.occurred_at >= execution_turns.started_at ORDER BY ev.id DESC LIMIT 1), started_at)
        WHERE state = 'RUNNING'`)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *Coordination) FindPreviousUsage(ctx context.Context, turnID, provider, model string) (string, error) {
	var previous string
	err := s.queries.QueryRowContext(ctx, `SELECT r.cumulative FROM usage r JOIN execution_turns t ON t.id = r.turn_id
        WHERE t.session_id = (SELECT session_id FROM execution_turns WHERE id = ?) AND t.id <> ?
        AND r.provider = ? AND r.model = ? AND r.cumulative <> '' ORDER BY t.seq DESC LIMIT 1`,
		turnID, turnID, provider, model).Scan(&previous)
	return previous, missing(err)
}

func (s *Coordination) InsertUsage(ctx context.Context, usage observability.UsageRecord) error {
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

func (s *Coordination) ListSessionUsage(ctx context.Context, turnID, provider, model string) ([]observability.UsageRecord, error) {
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
