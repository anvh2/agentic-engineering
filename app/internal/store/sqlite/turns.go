package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// activeGeneration is true for a participant whose generation is its
// execution's current one and was not accepted: the generation turns may run in.
const activeGeneration = `EXISTS (SELECT 1 FROM executions e WHERE e.id = pa.execution_id AND e.generation = pa.generation AND e.accepted_at IS NULL)`

func (s *Store) FindTurnParticipant(ctx context.Context, participantID string) (runtimemodel.TurnParticipant, error) {
	var p runtimemodel.TurnParticipant
	err := s.queries.QueryRowContext(ctx, `SELECT pa.generation, pa.username, pa.agent, pa.workdir,
		CASE WHEN `+activeGeneration+` THEN 'ACTIVE' ELSE 'SETTLED' END
        FROM execution_participants pa WHERE pa.id = ?`, participantID).
		Scan(&p.ObjectiveID, &p.Username, &p.Provider, &p.Workdir, &p.Status)
	return p, missing(err)
}

func (s *Store) FindActiveSession(ctx context.Context, participantID string) (runtimemodel.TurnSession, error) {
	var session runtimemodel.TurnSession
	// The launch profile is read from the launch record of the session's latest
	// issue run, so no column stores it twice.
	err := s.queries.QueryRowContext(ctx, `SELECT s.id, s.native_session_id, s.binary_path, s.binary_version, s.workdir, s.context_text,
		COALESCE((SELECT json_extract(t.launch, '$.launchProfile') FROM execution_turns t
			WHERE t.session_id = s.id AND t.attempt_id IS NOT NULL ORDER BY t.seq DESC LIMIT 1), '')
		FROM execution_sessions s WHERE s.participant_id = ? AND s.state = 'ACTIVE'`, participantID).
		Scan(&session.ID, &session.NativeID, &session.BinaryPath, &session.BinaryVersion, &session.Workdir, &session.Instructions, &session.LaunchFingerprint)
	return session, missing(err)
}

func (s *Store) RetireIdleSession(ctx context.Context, id string, at time.Time) error {
	return singleWrite(s.queries.ExecContext(ctx, `UPDATE execution_sessions SET state = 'CLOSED', closed_at = ?
		WHERE id = ? AND state = 'ACTIVE' AND NOT EXISTS (SELECT 1 FROM execution_turns WHERE session_id = ? AND state = 'RUNNING')`,
		at.Format(time.RFC3339Nano), id, id))
}

func (s *Store) InsertSession(ctx context.Context, in runtimemodel.TurnSession) error {
	row := runtimemodel.SessionRow{
		ID:              in.ID,
		ParticipantID:   in.ParticipantID,
		NativeSessionID: in.NativeID,
		BinaryPath:      in.BinaryPath,
		BinaryVersion:   in.BinaryVersion,
		Workdir:         in.Workdir,
		ContextText:     in.Instructions,
		ContextDigest:   in.InstructionsDigest,
		State:           "ACTIVE",
		CreatedAt:       in.CreatedAt.Format(time.RFC3339Nano),
	}
	return row.Create(s.orm.WithContext(ctx))
}

func (s *Store) InsertTurn(ctx context.Context, in runtimemodel.TurnStart) error {
	_, err := s.queries.ExecContext(ctx, `INSERT INTO execution_turns(id, session_id, seq, trigger, prompt, state, started_at)
        VALUES (?, ?, (SELECT COALESCE(MAX(seq), 0) + 1 FROM execution_turns WHERE session_id = ?), ?, ?, 'RUNNING', ?)`,
		in.ID, in.SessionID, in.SessionID, in.Trigger, in.Prompt, in.StartedAt.Format(time.RFC3339Nano))
	var constraint *sqlite.Error
	if errors.As(err, &constraint) && constraint.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE {
		return store.ErrTurnRunning
	}
	return err
}

func (s *Store) FindLiveTurn(ctx context.Context, p runtimemodel.Principal) error {
	var one int
	err := s.queries.QueryRowContext(ctx, `SELECT 1 FROM execution_turns t
        JOIN execution_sessions se ON se.id = t.session_id JOIN execution_participants pa ON pa.id = se.participant_id
        WHERE t.id = ? AND se.id = ? AND pa.id = ? AND pa.username = ? AND pa.duty = ? AND pa.generation = ?
        AND t.state = 'RUNNING' AND se.state = 'ACTIVE' AND `+activeGeneration,
		p.TurnID, p.SessionID, p.ParticipantID, p.Username, p.Duty, p.ObjectiveID).Scan(&one)
	return missing(err)
}

func (s *Store) FindTurnPrincipal(ctx context.Context, turnID string) (runtimemodel.Principal, error) {
	var p runtimemodel.Principal
	err := s.queries.QueryRowContext(ctx, `SELECT t.id, se.id, pa.id, pa.username, pa.agent, pa.agent_id, pa.agent_name, pa.role, pa.duty, pa.generation
        FROM execution_turns t
        JOIN execution_sessions se ON se.id = t.session_id
        JOIN execution_participants pa ON pa.id = se.participant_id
        WHERE t.id = ? AND t.state = 'RUNNING' AND se.state = 'ACTIVE' AND `+activeGeneration, turnID).
		Scan(&p.TurnID, &p.SessionID, &p.ParticipantID, &p.Username, &p.Agent, &p.AgentID, &p.AgentName, &p.Role,
			&p.Duty, &p.ObjectiveID)
	return p, missing(err)
}

func (s *Store) UpdateNativeSession(ctx context.Context, turnID, nativeID string) error {
	return singleWrite(s.queries.ExecContext(ctx, `UPDATE execution_sessions SET native_session_id = ?
        WHERE id = (SELECT session_id FROM execution_turns WHERE id = ? AND state = 'RUNNING')
        AND (native_session_id = '' OR native_session_id = ?)`, nativeID, turnID, nativeID))
}

func (s *Store) FinishTurn(ctx context.Context, result runtimemodel.TurnFinish) error {
	ended := result.EndedAt.Format(time.RFC3339Nano)
	updated, err := runtimemodel.NewTurnRowQuerySet(ctx, s.orm).IDEq(result.ID).StateEq("RUNNING").GetUpdater().
		SetState(result.State).SetExitCode(&result.ExitCode).SetToolFailures(result.ToolFailures).
		SetNativeError(result.NativeError).SetFinalText(result.FinalText).SetLogPath(result.LogPath).
		SetLogSHA256(result.LogSHA256).SetEndedAt(&ended).UpdateNum()
	if err != nil {
		return err
	}
	if updated != 1 {
		return store.ErrStale
	}
	return nil
}

func (s *Store) FailTurnSession(ctx context.Context, turnID string, endedAt time.Time) error {
	return singleWrite(s.queries.ExecContext(ctx, `UPDATE execution_sessions SET state = 'FAILED', closed_at = ?
        WHERE id = (SELECT session_id FROM execution_turns WHERE id = ?) AND state = 'ACTIVE'`,
		endedAt.Format(time.RFC3339Nano), turnID))
}

// InterruptRunningTurns closes the turns a stopped application left running. A
// turn ends at the last activity the application recorded for it, or at its
// start when it recorded none: the moment of recovery (the argument) is when
// the loss was noticed, not when the turn stopped, so downtime would read as
// turn time.
func (s *Store) InterruptRunningTurns(ctx context.Context, _ time.Time) (int64, error) {
	res, err := s.queries.ExecContext(ctx, `UPDATE execution_turns SET state = 'INTERRUPTED', native_error = 'application stopped during the turn',
        ended_at = COALESCE((SELECT ev.occurred_at FROM execution_events ev
            WHERE ev.turn_id = execution_turns.id AND ev.occurred_at >= execution_turns.started_at ORDER BY ev.id DESC LIMIT 1), started_at)
        WHERE state = 'RUNNING'`)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ListTurns is a trusted desktop query. The MCP agent interface intentionally
// offers no cross-session event or billing access.
func (s *Store) ListTurns(ctx context.Context, objectiveID string, limit int) ([]runtimemodel.TurnSummary, error) {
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
	out := []runtimemodel.TurnSummary{}
	for rows.Next() {
		var (
			turn    runtimemodel.TurnSummary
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
