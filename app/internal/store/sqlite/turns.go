package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	api "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func (s *Store) ActiveSession(ctx context.Context, participantID int64) (models.ExecutionSession, error) {
	var session models.ExecutionSession
	err := models.NewExecutionSessionQuerySet(ctx, s.orm).ParticipantIDEq(participantID).StatusEq(models.SessionStatusActive).One(&session)
	return session, missing(err)
}

// LatestSession is the session a participant used last, whatever its state.
func (s *Store) LatestSession(ctx context.Context, participantID int64) (models.ExecutionSession, error) {
	var session models.ExecutionSession
	err := models.NewExecutionSessionQuerySet(ctx, s.orm).ParticipantIDEq(participantID).OrderDescByID().One(&session)
	return session, missing(err)
}

func (s *Store) LatestTurn(ctx context.Context, sessionID int64) (models.ExecutionTurn, error) {
	var turn models.ExecutionTurn
	err := models.NewExecutionTurnQuerySet(ctx, s.orm).SessionIDEq(sessionID).OrderDescByID().One(&turn)
	return turn, missing(err)
}

func (s *Store) CreateSession(ctx context.Context, session models.ExecutionSession) (int64, error) {
	now := time.Now().UTC()
	session.ID, session.Status, session.CreatedAt, session.UpdatedAt, session.ClosedAt = 0, models.SessionStatusActive, now, now, nil
	return session.ID, session.Create(s.orm.WithContext(ctx))
}

func (s *Store) RetireIdleSession(ctx context.Context, id int64) error {
	now := time.Now().UTC()
	result := s.orm.WithContext(ctx).Exec(`UPDATE execution_sessions SET status = 'CLOSED', closed_at = ?1, updated_at = ?1
		WHERE id = ?2 AND status = 'ACTIVE' AND NOT EXISTS (SELECT 1 FROM execution_turns WHERE session_id = ?2 AND status = 'RUNNING')`, now, id)
	return singleUpdate(result.RowsAffected, result.Error)
}

func (s *Store) CloseSessions(ctx context.Context, executionID int64) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		var running int
		err := tx.QueryRowContext(ctx, `SELECT count(*) FROM execution_turns t JOIN execution_sessions se ON se.id = t.session_id
			JOIN execution_participants p ON p.id = se.participant_id WHERE p.execution_id = ? AND t.status = 'RUNNING'`, executionID).Scan(&running)
		if err != nil {
			return err
		}
		if running > 0 {
			return store.ErrStale
		}
		now := time.Now().UTC()
		_, err = tx.ExecContext(ctx, `UPDATE execution_sessions SET status = 'CLOSED', closed_at = ?1, updated_at = ?1 WHERE status = 'ACTIVE'
			AND participant_id IN (SELECT id FROM execution_participants WHERE execution_id = ?2)`, now, executionID)
		return err
	})
}

func (s *Store) StartTurn(ctx context.Context, turn models.ExecutionTurn) (int64, error) {
	var started int64
	err := withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		var matching int
		err := tx.QueryRowContext(ctx, `SELECT count(*) FROM execution_sessions se
			JOIN execution_participants p ON p.id = se.participant_id
			JOIN execution_attempts a ON a.execution_id = p.execution_id
			JOIN executions e ON e.id = a.execution_id
			WHERE se.id = ? AND a.id = ? AND se.status = 'ACTIVE' AND a.status = 'IN_PROGRESS' AND e.phase NOT IN `+terminalPhases,
			turn.SessionID, turn.AttemptID).Scan(&matching)
		if err != nil {
			return err
		}
		if matching == 0 {
			return store.ErrStale
		}
		now := time.Now().UTC()
		turn.ID, turn.Status, turn.CreatedAt, turn.UpdatedAt, turn.EndedAt = 0, models.TurnStatusRunning, now, now, nil
		err = turn.Create(bind(tx).WithContext(ctx))
		var constraint *sqlite.Error
		if errors.As(err, &constraint) && constraint.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE {
			return store.ErrTurnRunning
		}
		started = turn.ID
		return err
	})
	return started, err
}

func (s *Store) LiveTurn(ctx context.Context, turnID int64) (api.Principal, error) {
	var principal api.Principal
	var participantID int64
	err := s.db.QueryRowContext(ctx, `SELECT t.id, t.session_id, t.attempt_id, p.id, p.execution_id, p.agent_id, i.project_id
		FROM execution_turns t JOIN execution_sessions se ON se.id = t.session_id
		JOIN execution_participants p ON p.id = se.participant_id
		JOIN execution_attempts a ON a.id = t.attempt_id
		JOIN executions e ON e.id = p.execution_id AND e.id = a.execution_id
		JOIN issues i ON i.id = e.issue_id
		WHERE t.id = ? AND t.status = 'RUNNING' AND se.status = 'ACTIVE' AND e.phase NOT IN `+terminalPhases, turnID).
		Scan(&principal.TurnID, &principal.SessionID, &principal.AttemptID, &participantID, &principal.ExecutionID, &principal.AgentID, &principal.ProjectID)
	if err != nil {
		return api.Principal{}, missing(err)
	}
	participant, err := s.Participant(ctx, participantID)
	if err != nil {
		return api.Principal{}, err
	}
	principal.ParticipantID, principal.Username, principal.Duty, principal.Harness = participant.ID, participant.Username, participant.Duty, participant.Harness
	principal.AgentName, principal.Role = participant.Metadata.AgentName, participant.Metadata.Role
	return principal, nil
}

func (s *Store) SetNativeSession(ctx context.Context, turnID int64, nativeID string) error {
	result := s.orm.WithContext(ctx).Exec(`UPDATE execution_sessions SET native_session_id = ?1, updated_at = ?2
		WHERE id = (SELECT session_id FROM execution_turns WHERE id = ?3 AND status = 'RUNNING')
		AND (native_session_id = '' OR native_session_id = ?1)`, nativeID, time.Now().UTC(), turnID)
	return singleUpdate(result.RowsAffected, result.Error)
}

func (s *Store) FinishTurn(ctx context.Context, turn models.ExecutionTurn) error {
	now := time.Now().UTC()
	if turn.EndedAt == nil {
		turn.EndedAt = &now
	}
	outcome, err := json.Marshal(turn.Metadata)
	if err != nil {
		return err
	}
	result := s.orm.WithContext(ctx).Exec(`UPDATE execution_turns SET status = ?1, final_text = ?2, metadata = json_patch(metadata, ?3),
		updated_at = ?4, ended_at = ?5 WHERE id = ?6 AND status = 'RUNNING'`,
		turn.Status, turn.FinalText, string(outcome), now, turn.EndedAt, turn.ID)
	return singleUpdate(result.RowsAffected, result.Error)
}

func (s *Store) FailSession(ctx context.Context, turnID int64) error {
	now := time.Now().UTC()
	result := s.orm.WithContext(ctx).Exec(`UPDATE execution_sessions SET status = 'FAILED', closed_at = ?1, updated_at = ?1
		WHERE id = (SELECT session_id FROM execution_turns WHERE id = ?2) AND status = 'ACTIVE'`, now, turnID)
	return singleUpdate(result.RowsAffected, result.Error)
}

func (s *Store) InterruptRunningTurns(ctx context.Context) (int64, error) {
	now := time.Now().UTC()
	result, err := s.db.ExecContext(ctx, `UPDATE execution_turns SET status = 'INTERRUPTED', updated_at = ?1,
		metadata = json_set(metadata, '$.native_error', 'application stopped during the turn'),
		ended_at = COALESCE((SELECT ev.occurred_at FROM execution_events ev
			WHERE ev.turn_id = execution_turns.id AND ev.occurred_at >= execution_turns.created_at ORDER BY ev.id DESC LIMIT 1), created_at)
		WHERE status = 'RUNNING'`, now)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func (s *Store) Turns(ctx context.Context, executionID int64, limit int) ([]api.Turn, error) {
	var turns []models.ExecutionTurn
	err := s.orm.WithContext(ctx).Raw(`SELECT t.* FROM execution_turns t JOIN execution_attempts a ON a.id = t.attempt_id
		WHERE a.execution_id = ? ORDER BY t.created_at DESC, t.id DESC LIMIT ?`, executionID, limit).Scan(&turns).Error
	if err != nil || len(turns) == 0 {
		return []api.Turn{}, err
	}
	var (
		sessions   []models.ExecutionSession
		attempts   []models.ExecutionAttempt
		usage      []models.Usage
		sessionIDs = make([]int64, len(turns))
		attemptIDs = make([]int64, len(turns))
		turnIDs    = make([]int64, len(turns))
	)
	for i, turn := range turns {
		sessionIDs[i], attemptIDs[i], turnIDs[i] = turn.SessionID, turn.AttemptID, turn.ID
	}
	if err := models.NewExecutionSessionQuerySet(ctx, s.orm).IDIn(sessionIDs...).All(&sessions); err != nil {
		return nil, err
	}
	if err := models.NewExecutionAttemptQuerySet(ctx, s.orm).IDIn(attemptIDs...).All(&attempts); err != nil {
		return nil, err
	}
	if err := models.NewUsageQuerySet(ctx, s.orm).TurnIDIn(turnIDs...).OrderAscByHarness().OrderAscByModel().All(&usage); err != nil {
		return nil, err
	}
	participants, err := s.Participants(ctx, executionID)
	if err != nil {
		return nil, err
	}
	sessionByID := make(map[int64]models.ExecutionSession, len(sessions))
	for _, session := range sessions {
		sessionByID[session.ID] = session
	}
	attemptByID := make(map[int64]models.ExecutionAttempt, len(attempts))
	for _, attempt := range attempts {
		attemptByID[attempt.ID] = attempt
	}
	participantByID := make(map[int64]models.ExecutionParticipant, len(participants))
	for _, participant := range participants {
		participantByID[participant.ID] = participant
	}
	result := make([]api.Turn, len(turns))
	for i, turn := range turns {
		session := sessionByID[turn.SessionID]
		result[i] = api.Turn{
			ExecutionTurn:   turn,
			Participant:     participantByID[session.ParticipantID],
			NativeSessionID: session.NativeSessionID,
			AttemptNumber:   attemptByID[turn.AttemptID].Number,
			Usage:           []models.Usage{},
		}
	}
	index := make(map[int64]int, len(turns))
	for i, turn := range turns {
		index[turn.ID] = i
	}
	for _, row := range usage {
		result[index[*row.TurnID]].Usage = append(result[index[*row.TurnID]].Usage, row)
	}
	return result, nil
}
