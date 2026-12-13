package duckdb

import (
	"context"
	"database/sql"
	"fmt"

	observabilityapi "github.com/anvh2/agentic-engineering/app/internal/service/observability/api"

	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
)

const (
	SpanStatusRunning  = observability.SpanStatusRunning
	TraceStatusRunning = observability.TraceStatusRunning
)

func insertSpanOutcome(ctx context.Context, transaction *sql.Tx, traceID int64, outcome observabilityapi.SpanOutcome) error {
	spanID, _, err := findSpan(ctx, transaction, traceID, outcome.SpanUID)
	if err != nil {
		return err
	}
	attributes, err := safeAttributes(outcome.Attributes)
	if err != nil {
		return err
	}
	const insertSQL = `INSERT INTO span_outcomes (
		uid, payload_sha256, trace_id, span_id, status, ended_at, duration_ms, attributes
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(uid) DO NOTHING`
	const selectSQL = `SELECT id, payload_sha256 FROM span_outcomes WHERE uid = ?`
	if _, err = insertImmutable(ctx, transaction, outcome.UID, outcome, insertSQL, selectSQL,
		traceID, spanID, outcome.Status, utc(outcome.EndedAt), outcome.DurationMS, attributes); err != nil {
		return err
	}
	var count int
	if err := transaction.QueryRowContext(ctx,
		`SELECT count(*) FROM span_outcomes WHERE span_id = ?`, spanID).Scan(&count); err != nil {
		return err
	}
	if count != 1 {
		return fmt.Errorf("%w: span %q already has an outcome", observabilityapi.ErrConflictingReplay, outcome.SpanUID)
	}
	return nil
}

func insertTraceOutcome(ctx context.Context, transaction *sql.Tx, traceID int64, outcome observabilityapi.TraceOutcome) error {
	const insertSQL = `INSERT INTO trace_outcomes (
		uid, payload_sha256, trace_id, status, ended_at
	) VALUES (?, ?, ?, ?, ?) ON CONFLICT(uid) DO NOTHING`
	const selectSQL = `SELECT id, payload_sha256 FROM trace_outcomes WHERE uid = ?`
	if _, err := insertImmutable(ctx, transaction, outcome.UID, outcome, insertSQL, selectSQL,
		traceID, outcome.Status, utc(outcome.EndedAt)); err != nil {
		return err
	}
	var count int
	if err := transaction.QueryRowContext(ctx,
		`SELECT count(*) FROM trace_outcomes WHERE trace_id = ?`, traceID).Scan(&count); err != nil {
		return err
	}
	if count != 1 {
		return fmt.Errorf("%w: trace already has an outcome", observabilityapi.ErrConflictingReplay)
	}
	return nil
}
