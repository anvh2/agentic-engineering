package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/store"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/anvh2/agentic-engineering/app/internal/models/coordination"
)

func (s *Coordination) FindTurnParticipant(ctx context.Context, participantID string) (coordination.TurnParticipant, error) {
	var p coordination.TurnParticipant
	err := s.queries.QueryRowContext(ctx, `SELECT p.objective_id, p.username, p.agent, p.workdir, o.status, o.wake_budget, o.wakes_used
        FROM participants p JOIN objectives o ON o.id = p.objective_id WHERE p.id = ?`, participantID).
		Scan(&p.ObjectiveID, &p.Username, &p.Provider, &p.Workdir, &p.Status, &p.WakeBudget, &p.WakesUsed)
	return p, missing(err)
}

func (s *Coordination) CountWake(ctx context.Context, objectiveID string) error {
	return singleWrite(s.queries.ExecContext(ctx, `UPDATE objectives SET wakes_used = wakes_used + 1
        WHERE id = ? AND wakes_used < wake_budget`, objectiveID))
}

func (s *Coordination) FindActiveSession(ctx context.Context, participantID string) (coordination.TurnSession, error) {
	var session coordination.TurnSession
	// The launch profile is read from the launch record of the session's latest
	// issue run, so no column stores it twice.
	err := s.queries.QueryRowContext(ctx, `SELECT s.id, s.native_session_id, s.binary_path, s.binary_version, s.workdir, s.context_text,
		COALESCE((SELECT json_extract(er.launch, '$.launchProfile') FROM execution_runs er JOIN turns t ON t.id = er.turn_id
			WHERE t.session_id = s.id ORDER BY t.seq DESC LIMIT 1), '')
		FROM sessions s WHERE s.participant_id = ? AND s.state = 'ACTIVE'`, participantID).
		Scan(&session.ID, &session.NativeID, &session.BinaryPath, &session.BinaryVersion, &session.Workdir, &session.Instructions, &session.LaunchFingerprint)
	return session, missing(err)
}

func (s *Coordination) RetireIdleSession(ctx context.Context, id string, at time.Time) error {
	return singleWrite(s.queries.ExecContext(ctx, `UPDATE sessions SET state = 'CLOSED', closed_at = ?
		WHERE id = ? AND state = 'ACTIVE' AND NOT EXISTS (SELECT 1 FROM turns WHERE session_id = ? AND state = 'RUNNING')`,
		at.Format(time.RFC3339Nano), id, id))
}

func (s *Coordination) InsertSession(ctx context.Context, in coordination.TurnSession) error {
	_, err := s.queries.ExecContext(ctx, `INSERT INTO sessions(id, participant_id, native_session_id, binary_path, binary_version, workdir, context_text, context_digest, state, created_at)
        VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'ACTIVE', ?)`, in.ID, in.ParticipantID, in.NativeID, in.BinaryPath, in.BinaryVersion, in.Workdir,
		in.Instructions, in.InstructionsDigest, in.CreatedAt.Format(time.RFC3339Nano))
	return err
}

func (s *Coordination) InsertTurn(ctx context.Context, in coordination.TurnStart) error {
	_, err := s.queries.ExecContext(ctx, `INSERT INTO turns(id, session_id, seq, trigger, prompt, state, started_at)
        VALUES (?, ?, (SELECT COALESCE(MAX(seq), 0) + 1 FROM turns WHERE session_id = ?), ?, ?, 'RUNNING', ?)`,
		in.ID, in.SessionID, in.SessionID, in.Trigger, in.Prompt, in.StartedAt.Format(time.RFC3339Nano))
	var constraint *sqlite.Error
	if errors.As(err, &constraint) && constraint.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE {
		return store.ErrTurnRunning
	}
	return err
}

// CaptureTurnAgent records the assigned profile, not the registry's latest
// mutable configuration. Older standalone objectives may lack a Team agent.
func (s *Coordination) CaptureTurnAgent(ctx context.Context, turnID string) error {
	_, err := s.queries.ExecContext(ctx, `INSERT INTO agent_run_snapshots(run_id, agent_id, configuration, created_at)
		SELECT t.id, a.id, json_object('id', p.agent_id, 'username', p.username, 'name', p.agent_name,
			'role', p.role, 'harness', p.agent, 'model', coalesce(
				(SELECT json_extract(er.launch, '$.model') FROM execution_runs er WHERE er.turn_id = t.id), p.model),
			'knowledgeRoot', p.knowledge_root,
			'languages', json(p.languages), 'assigned', json(p.assigned),
			'assignedGroups', json(coalesce((SELECT json_extract(er.launch, '$.assignedGroups')
				FROM execution_runs er WHERE er.turn_id = t.id), '[]')),
			'binaryPath', se.binary_path, 'binaryVersion', se.binary_version,
			'workdir', se.workdir, 'instructionsDigest', se.context_digest), t.started_at
		FROM turns t JOIN sessions se ON se.id = t.session_id
		JOIN participants p ON p.id = se.participant_id JOIN agents a ON a.uid = p.agent_id
		WHERE t.id = ?`, turnID)
	return err
}

func (s *Coordination) InsertTurnToken(ctx context.Context, turnID, digest string, deadline time.Time) error {
	_, err := s.queries.ExecContext(ctx, `INSERT INTO turn_tokens(token_sha256, turn_id, expires_at) VALUES (?, ?, ?)`,
		digest, turnID, deadline.Format(time.RFC3339Nano))
	return err
}

func (s *Coordination) RecordWakeCursor(ctx context.Context, participantID string) error {
	_, err := s.queries.ExecContext(ctx, `UPDATE participants SET notified_seq = MAX(notified_seq, COALESCE((
        SELECT MAX(m.seq) FROM messages m WHERE m.objective_id = participants.objective_id
        AND m.from_username <> participants.username AND (m.to_username = '' OR m.to_username = participants.username)), 0))
        WHERE id = ?`, participantID)
	return err
}

func (s *Coordination) LiveTurnExpiration(ctx context.Context, p coordination.Principal) (time.Time, error) {
	var expires time.Time
	err := s.queries.QueryRowContext(ctx, `SELECT k.expires_at FROM turn_tokens k
        JOIN turns t ON t.id = k.turn_id JOIN sessions se ON se.id = t.session_id
        JOIN participants pa ON pa.id = se.participant_id JOIN objectives o ON o.id = pa.objective_id
        WHERE t.id = ? AND se.id = ? AND pa.id = ? AND pa.username = ? AND pa.duty = ? AND o.id = ?
        AND k.revoked_at IS NULL AND t.state = 'RUNNING' AND se.state = 'ACTIVE' AND o.status = 'ACTIVE'`,
		p.TurnID, p.SessionID, p.ParticipantID, p.Username, p.Duty, p.ObjectiveID).
		Scan(scanTime(&expires))
	return expires, missing(err)
}

func (s *Coordination) UpdateNativeSession(ctx context.Context, turnID, nativeID string) error {
	return singleWrite(s.queries.ExecContext(ctx, `UPDATE sessions SET native_session_id = ?
        WHERE id = (SELECT session_id FROM turns WHERE id = ? AND state = 'RUNNING')
        AND (native_session_id = '' OR native_session_id = ?)`, nativeID, turnID, nativeID))
}

func (s *Coordination) FinishTurn(ctx context.Context, result coordination.TurnFinish) error {
	return singleWrite(s.queries.ExecContext(ctx, `UPDATE turns SET state = ?, exit_code = ?, tool_failures = ?, native_error = ?, final_text = ?, log_path = ?, log_sha256 = ?, ended_at = ?
        WHERE id = ? AND state = 'RUNNING'`, result.State, result.ExitCode, result.ToolFailures, result.NativeError,
		result.FinalText, result.LogPath, result.LogSHA256, result.EndedAt.Format(time.RFC3339Nano), result.ID))
}

func (s *Coordination) RevokeTurnToken(ctx context.Context, turnID string, endedAt time.Time) error {
	_, err := s.queries.ExecContext(ctx, `UPDATE turn_tokens SET revoked_at = ? WHERE turn_id = ? AND revoked_at IS NULL`,
		endedAt.Format(time.RFC3339Nano), turnID)
	return err
}

func (s *Coordination) FailTurnSession(ctx context.Context, turnID string, endedAt time.Time) error {
	return singleWrite(s.queries.ExecContext(ctx, `UPDATE sessions SET state = 'FAILED', closed_at = ?
        WHERE id = (SELECT session_id FROM turns WHERE id = ?) AND state = 'ACTIVE'`,
		endedAt.Format(time.RFC3339Nano), turnID))
}

func (s *Coordination) RevokeInterruptedTokens(ctx context.Context, endedAt time.Time) error {
	_, err := s.queries.ExecContext(ctx, `UPDATE turn_tokens SET revoked_at = ? WHERE revoked_at IS NULL
        AND turn_id IN (SELECT id FROM turns WHERE state = 'RUNNING')`, endedAt.Format(time.RFC3339Nano))
	return err
}

// InterruptRunningTurns closes the turns a stopped application left running. A
// turn ends at the last activity the application recorded for it, or at its
// start when it recorded none: the moment of recovery (the argument) is when
// the loss was noticed, not when the turn stopped, so downtime would read as
// turn time.
func (s *Coordination) InterruptRunningTurns(ctx context.Context, _ time.Time) (int64, error) {
	res, err := s.queries.ExecContext(ctx, `UPDATE turns SET state = 'INTERRUPTED', native_error = 'application stopped during the turn',
        ended_at = COALESCE((SELECT ev.occurred_at FROM execution_events ev JOIN execution_runs r ON r.id = ev.execution_run_id
            WHERE r.turn_id = turns.id AND ev.occurred_at >= turns.started_at ORDER BY ev.id DESC LIMIT 1), started_at)
        WHERE state = 'RUNNING'`)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *Coordination) FindTurnToken(ctx context.Context, digest string) (coordination.Principal, time.Time, error) {
	var p coordination.Principal
	var expires time.Time
	err := s.queries.QueryRowContext(ctx, `SELECT t.id, se.id, pa.id, pa.username, pa.agent, pa.agent_id, pa.agent_name, pa.role, pa.duty, o.id, o.project_id, k.expires_at
        FROM turn_tokens k
        JOIN turns t ON t.id = k.turn_id
        JOIN sessions se ON se.id = t.session_id
        JOIN participants pa ON pa.id = se.participant_id
        JOIN objectives o ON o.id = pa.objective_id
        WHERE k.token_sha256 = ? AND k.revoked_at IS NULL AND t.state = 'RUNNING' AND se.state = 'ACTIVE' AND o.status = 'ACTIVE'`,
		digest).Scan(&p.TurnID, &p.SessionID, &p.ParticipantID, &p.Username, &p.Agent, &p.AgentID, &p.AgentName, &p.Role,
		&p.Duty, &p.ObjectiveID, &p.ProjectID, scanTime(&expires))
	return p, expires, missing(err)
}

// FindSessionTurn is FindTurnToken for a process that outlives its turn: the
// session's one running turn, with its live credential row, or nothing.
func (s *Coordination) FindSessionTurn(ctx context.Context, sessionID string) (coordination.Principal, time.Time, error) {
	var p coordination.Principal
	var expires time.Time
	err := s.queries.QueryRowContext(ctx, `SELECT t.id, se.id, pa.id, pa.username, pa.agent, pa.agent_id, pa.agent_name, pa.role, pa.duty, o.id, o.project_id, k.expires_at
        FROM turns t
        JOIN turn_tokens k ON k.turn_id = t.id
        JOIN sessions se ON se.id = t.session_id
        JOIN participants pa ON pa.id = se.participant_id
        JOIN objectives o ON o.id = pa.objective_id
        WHERE se.id = ? AND k.revoked_at IS NULL AND t.state = 'RUNNING' AND se.state = 'ACTIVE' AND o.status = 'ACTIVE'`,
		sessionID).Scan(&p.TurnID, &p.SessionID, &p.ParticipantID, &p.Username, &p.Agent, &p.AgentID, &p.AgentName, &p.Role,
		&p.Duty, &p.ObjectiveID, &p.ProjectID, scanTime(&expires))
	return p, expires, missing(err)
}

func (s *Coordination) FindPreviousUsage(ctx context.Context, turnID, provider, model string) (string, error) {
	var previous string
	err := s.queries.QueryRowContext(ctx, `SELECT r.cumulative FROM usage_records r JOIN turns t ON t.id = r.turn_id
        WHERE t.session_id = (SELECT session_id FROM turns WHERE id = ?) AND t.id <> ?
        AND r.provider = ? AND r.model = ? AND r.cumulative <> '' ORDER BY t.seq DESC LIMIT 1`,
		turnID, turnID, provider, model).Scan(&previous)
	return previous, missing(err)
}

func (s *Coordination) InsertUsage(ctx context.Context, usage coordination.UsageRecord) error {
	coverage := usage.Coverage
	if coverage == "" {
		coverage = coordination.UsageCoverageComplete
	}
	_, err := s.queries.ExecContext(ctx, `INSERT INTO usage_records(turn_id, provider, model, uncached_input, cache_read, cache_write, output, reasoning, cost_usd_estimate, cost_kind, normalization_version, raw, cumulative, created_at, peak_context, coverage)
        VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(turn_id, provider, model) DO NOTHING`,
		usage.TurnID, usage.Provider, usage.Model, usage.UncachedInput, usage.CacheRead, usage.CacheWrite, usage.Output,
		usage.Reasoning, usage.CostUSD, usage.CostKind, usage.NormalizationVersion, usage.Raw, usage.Cumulative,
		usage.CreatedAt.Format(time.RFC3339Nano), usage.PeakContext, coverage)
	return err
}

func (s *Coordination) ListSessionUsage(ctx context.Context, turnID, provider, model string) ([]coordination.UsageRecord, error) {
	rows, err := s.queries.QueryContext(ctx, `SELECT r.turn_id, r.uncached_input, r.cache_read, r.cache_write, r.output,
        r.reasoning, r.cost_usd_estimate, r.cumulative, r.coverage FROM usage_records r JOIN turns t ON t.id = r.turn_id
        WHERE t.session_id = (SELECT session_id FROM turns WHERE id = ?) AND t.id <> ?
        AND t.seq < (SELECT seq FROM turns WHERE id = ?) AND r.provider = ? AND r.model = ? ORDER BY t.seq`,
		turnID, turnID, turnID, provider, model)
	if err != nil {
		return nil, err
	}
	var out []coordination.UsageRecord
	for rows.Next() {
		var (
			r                                         coordination.UsageRecord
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
