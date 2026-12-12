package sqlite

import (
	"context"
	"database/sql"

	wfmodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func (s *Coordination) WriteExecutionEvents(ctx context.Context, events []wfmodel.ExecutionEvent) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		for _, event := range events {
			if err := writeExecutionEvent(ctx, tx, event); err != nil {
				return err
			}
		}
		return nil
	})
}

func writeExecutionEvent(ctx context.Context, tx *sql.Tx, event wfmodel.ExecutionEvent) error {
	result, err := tx.ExecContext(ctx, `INSERT INTO execution_events(turn_id, sequence, kind, payload, occurred_at)
		SELECT id, ?, ?, ?, ? FROM execution_turns WHERE id = ? AND attempt_id IS NOT NULL
		ON CONFLICT(turn_id, sequence) DO NOTHING`, event.Sequence, event.Kind, event.Payload, event.At, event.TurnID)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil || affected == 1 {
		return err
	}
	var kind, payload string
	err = tx.QueryRowContext(ctx, `SELECT kind, payload FROM execution_events WHERE turn_id = ? AND sequence = ?`,
		event.TurnID, event.Sequence).Scan(&kind, &payload)
	if err != nil {
		return missing(err)
	}
	if event.Kind != kind || event.Payload != payload {
		return store.ErrStale
	}
	return nil
}

// RecentExecutionEvents restores the bounded tail displayed by Working.
func (s *Coordination) RecentExecutionEvents(ctx context.Context, uid string, limit int) ([]wfmodel.ExecutionEvent, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT turn_id, sequence, kind, payload, occurred_at FROM (
		SELECT t.id AS turn_id, ev.sequence, ev.kind, ev.payload, ev.occurred_at, ev.id FROM execution_events ev
		JOIN execution_turns t ON t.id = ev.turn_id JOIN execution_attempts a ON a.id = t.attempt_id
		JOIN executions e ON e.id = a.execution_id WHERE e.uid = ? ORDER BY ev.id DESC LIMIT ?
	) ORDER BY id`, uid, limit)
	if err != nil {
		return nil, err
	}
	var result []wfmodel.ExecutionEvent
	for rows.Next() {
		var event wfmodel.ExecutionEvent
		if err := rows.Scan(&event.TurnID, &event.Sequence, &event.Kind, &event.Payload, &event.At); err != nil {
			return nil, finishRows(rows, "close execution event rows", err)
		}
		result = append(result, event)
	}
	return result, finishRows(rows, "close execution event rows", rows.Err())
}
