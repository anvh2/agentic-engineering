package sqlite

import (
	"context"
	"database/sql"

	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func (s *Coordination) WriteExecutionEvents(ctx context.Context, events []store.ExecutionEvent) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		for _, event := range events {
			if err := writeExecutionEvent(ctx, tx, event); err != nil {
				return err
			}
		}
		return nil
	})
}

func writeExecutionEvent(ctx context.Context, tx *sql.Tx, event store.ExecutionEvent) error {
	result, err := tx.ExecContext(ctx, `INSERT INTO execution_events(execution_run_id, sequence, kind, payload, occurred_at)
		SELECT id, ?, ?, ?, ? FROM execution_runs WHERE turn_id = ?
		ON CONFLICT(execution_run_id, sequence) DO NOTHING`, event.Sequence, event.Kind, event.Payload, event.At, event.TurnID)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil || affected == 1 {
		return err
	}
	var kind, payload string
	err = tx.QueryRowContext(ctx, `SELECT e.kind, e.payload FROM execution_events e
		JOIN execution_runs r ON r.id = e.execution_run_id WHERE r.turn_id = ? AND e.sequence = ?`, event.TurnID, event.Sequence).
		Scan(&kind, &payload)
	if err != nil {
		return missing(err)
	}
	if event.Kind != kind || event.Payload != payload {
		return store.ErrStale
	}
	return nil
}
