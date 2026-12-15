package duckdb

import (
	"context"
	"database/sql"
	"fmt"

	observability "github.com/anvh2/agentic-engineering/app/api/observability"
)

func applySpanOutcome(ctx context.Context, transaction *sql.Tx, traceID int64, outcome observability.SpanOutcome) error {
	spanID, _, err := findSpan(ctx, transaction, traceID, outcome.SpanUID)
	if err != nil {
		return err
	}
	attributes, err := safeAttributes(outcome.Attributes)
	if err != nil {
		return err
	}
	var (
		status string
		stored string
	)
	err = transaction.QueryRowContext(ctx, `SELECT status, CAST(attributes AS VARCHAR) FROM spans WHERE id = ?`, spanID).Scan(&status, &stored)
	if err != nil {
		return err
	}
	if status != string(observability.SpanStatusRunning) {
		if status != string(outcome.Status) {
			return fmt.Errorf("%w: span %q already ended as %s", observability.ErrConflictingReplay, outcome.SpanUID, status)
		}
		return nil
	}
	merged, err := mergeAttributes(stored, attributes)
	if err != nil {
		return err
	}
	_, err = transaction.ExecContext(ctx,
		`UPDATE spans SET status = ?, ended_at = ?, duration_ms = ?, attributes = ? WHERE id = ? AND status = 'RUNNING'`,
		outcome.Status, utc(outcome.EndedAt), outcome.DurationMS, merged, spanID)
	return err
}

func applyTraceOutcome(ctx context.Context, transaction *sql.Tx, traceID int64, outcome observability.TraceOutcome) error {
	var status string
	if err := transaction.QueryRowContext(ctx, `SELECT status FROM traces WHERE id = ?`, traceID).Scan(&status); err != nil {
		return err
	}
	if status != string(observability.TraceStatusRunning) {
		if status != string(outcome.Status) {
			return fmt.Errorf("%w: trace already ended as %s", observability.ErrConflictingReplay, status)
		}
		return nil
	}
	_, err := transaction.ExecContext(ctx,
		`UPDATE traces SET status = ?, ended_at = ? WHERE id = ? AND status = 'RUNNING'`,
		outcome.Status, utc(outcome.EndedAt), traceID)
	return err
}
