package sqlite

import (
	"context"
	"database/sql"
	"errors"

	"github.com/anvh2/agentic-engineering/app/internal/models/working"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func (s *Coordination) LoadExecutions(ctx context.Context) ([]store.ExecutionCheckpoint, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT e.uid, i.uid, coalesce(e.objective_id,''), e.phase,
		(SELECT max(number) FROM execution_attempts WHERE execution_id = e.id), e.version, e.checkpoint
		FROM executions e JOIN issues i ON i.id = e.issue_id ORDER BY e.id`)
	if err != nil {
		return nil, err
	}
	var result []store.ExecutionCheckpoint
	for rows.Next() {
		var checkpoint store.ExecutionCheckpoint
		if err := rows.Scan(&checkpoint.UID, &checkpoint.IssueUID, &checkpoint.ObjectiveID, &checkpoint.Phase,
			&checkpoint.Attempt, &checkpoint.Version, &checkpoint.Data); err != nil {
			return nil, finishRows(rows, "close execution checkpoints", err)
		}
		result = append(result, checkpoint)
	}
	return result, finishRows(rows, "close execution checkpoints", rows.Err())
}

func (s *Coordination) ExecutionRunAttempts(ctx context.Context, uid string) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT r.turn_id, a.number FROM execution_runs r
		JOIN execution_attempts a ON a.id = r.attempt_id
		JOIN executions e ON e.id = a.execution_id WHERE e.uid = ?`, uid)
	if err != nil {
		return nil, err
	}
	result := map[string]int{}
	for rows.Next() {
		var turnID string
		var attempt int
		if err := rows.Scan(&turnID, &attempt); err != nil {
			return nil, finishRows(rows, "close execution run attempts", err)
		}
		result[turnID] = attempt
	}
	return result, finishRows(rows, "close execution run attempts", rows.Err())
}

func (s *Coordination) SaveExecution(ctx context.Context, cp store.ExecutionCheckpoint) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		if cp.Version == 0 {
			err := singleWrite(tx.ExecContext(ctx, `INSERT INTO executions(uid, issue_id, objective_id, phase, version,
				checkpoint, created_at, updated_at)
				SELECT ?, id, nullif(?, ''), ?, 1, ?, ?, ? FROM issues WHERE uid = ?
				ON CONFLICT(issue_id) DO NOTHING`, cp.UID, cp.ObjectiveID, cp.Phase, string(cp.Data), utcNow(), utcNow(), cp.IssueUID))
			if err != nil {
				return err
			}
		} else {
			err := singleWrite(tx.ExecContext(ctx, `UPDATE executions SET objective_id = nullif(?, ''),
				phase = ?, version = version + 1, checkpoint = ?, updated_at = ? WHERE uid = ? AND version = ?`,
				cp.ObjectiveID, cp.Phase, string(cp.Data), utcNow(), cp.UID, cp.Version))
			if err != nil {
				return err
			}
		}
		var (
			executionID, issueID int64
			issueStatus          working.Status
		)
		if err := tx.QueryRowContext(ctx, `SELECT e.id, i.id, i.status FROM executions e
			JOIN issues i ON i.id = e.issue_id WHERE e.uid = ?`, cp.UID).Scan(&executionID, &issueID, &issueStatus); err != nil {
			return err
		}
		attemptStatus, issueNext := executionStatuses(cp.Phase, issueStatus)
		// The request identity is written once, with the attempt it began; the
		// unique index rejects its reuse for any other attempt.
		if _, err := tx.ExecContext(ctx, `INSERT INTO execution_attempts(execution_id, number, status, request_id, started_at, updated_at)
			VALUES (?, ?, ?, nullif(?, ''), ?, ?) ON CONFLICT(execution_id, number) DO UPDATE SET status = excluded.status,
			updated_at = excluded.updated_at`, executionID, cp.Attempt, attemptStatus, cp.RequestID, utcNow(), utcNow()); err != nil {
			return err
		}
		// A conversation belongs to the issue, not the replaceable objective.
		// Persist it in the same transaction as the first execution checkpoint.
		if _, err := tx.ExecContext(ctx, `INSERT INTO issue_conversations(issue_id, uid, created_at)
			VALUES (?, ?, ?) ON CONFLICT(issue_id) DO NOTHING`, issueID, cp.IssueUID, utcNow()); err != nil {
			return err
		}
		if cp.ObjectiveID != "" {
			if _, err := tx.ExecContext(ctx, `INSERT INTO issue_conversation_objectives(issue_id, objective_id)
				VALUES (?, ?) ON CONFLICT(issue_id, objective_id) DO NOTHING`, issueID, cp.ObjectiveID); err != nil {
				return err
			}
		}
		if issueNext == issueStatus {
			return nil
		}
		if !issueStatus.Allows(issueNext) {
			return store.ErrStale
		}
		if err := updateIssueLifecycle(ctx, tx, issueID, issueStatus, issueNext); err != nil {
			return err
		}
		return nil
	})
}

func executionStatuses(phase string, current working.Status) (string, working.Status) {
	switch phase {
	case "ACCEPTED":
		return phase, working.Done
	case "IN_REVIEW":
		return phase, working.InReview
	case "ACCEPTING":
		return "IN_REVIEW", current
	case "FAILED", "STOPPED", "INTERRUPTED":
		if current == working.InReview {
			return phase, working.InProgress
		}
		return phase, current
	default:
		return "IN_PROGRESS", working.InProgress
	}
}

func updateIssueLifecycle(ctx context.Context, tx *sql.Tx, id int64, before, after working.Status) error {
	err := singleWrite(tx.ExecContext(ctx, `UPDATE issues SET status = ?, revision = revision + 1,
		updated_at = ?, record = json_set(record, '$.status', ?) WHERE id = ? AND status = ?`,
		after, utcNow(), after, id, before))
	if err != nil {
		return err
	}
	return insertActivity(ctx, tx, id, "STATUS_CHANGED", string(before)+" -> "+string(after))
}

func (s *Coordination) LinkExecutionRun(ctx context.Context, uid string, attempt int, turnID string, launch []byte) error {
	err := singleWrite(s.queries.ExecContext(ctx, `INSERT INTO execution_runs(attempt_id, turn_id, launch)
		SELECT ea.id, ?, ? FROM execution_attempts ea JOIN executions e ON e.id = ea.execution_id
		WHERE e.uid = ? AND ea.number = ? AND ea.status = 'IN_PROGRESS'
		AND e.phase IN ('IMPLEMENTING','REVIEWING','REVISING','RESPONDING')`, turnID, string(launch), uid, attempt))
	if errors.Is(err, store.ErrStale) {
		return store.ErrTurnRunning
	}
	return err
}

// IssueMessageAttempts resolves agent messages using durable turn bindings.
func (s *Coordination) IssueMessageAttempts(ctx context.Context, issueUID string) (map[int64]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT m.seq, a.number FROM messages m
		JOIN execution_runs r ON r.turn_id = m.from_turn_id
		JOIN execution_attempts a ON a.id = r.attempt_id
		JOIN executions e ON e.id = a.execution_id
		JOIN issues i ON i.id = e.issue_id WHERE i.uid = ?`, issueUID)
	if err != nil {
		return nil, err
	}
	result := make(map[int64]int)
	for rows.Next() {
		var seq int64
		var attempt int
		if err := rows.Scan(&seq, &attempt); err != nil {
			return nil, finishRows(rows, "close message attempts", err)
		}
		result[seq] = attempt
	}
	return result, finishRows(rows, "close message attempts", rows.Err())
}
