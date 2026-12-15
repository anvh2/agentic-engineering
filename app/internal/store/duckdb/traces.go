package duckdb

import (
	"context"
	"database/sql"
	"fmt"

	observability "github.com/anvh2/agentic-engineering/app/api/observability"
)

func insertTrace(ctx context.Context, transaction *sql.Tx, trace observability.Trace) (int64, error) {
	const insertSQL = `INSERT INTO traces (
		uid, payload_sha256, trace_id, project_id, issue_id, attempt_id,
		attempt_number, name, status, started_at, ended_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(uid) DO NOTHING`
	const selectSQL = `SELECT id, payload_sha256 FROM traces WHERE uid = ?`
	return insertImmutable(ctx, transaction, trace.UID, insertSQL, selectSQL,
		trace.TraceID, trace.ProjectID, trace.IssueID, trace.AttemptID,
		trace.AttemptNumber, trace.Name, observability.TraceStatusRunning, utc(trace.StartedAt), nil)
}

func insertSpan(ctx context.Context, transaction *sql.Tx, traceID int64, span observability.Span) (int64, error) {
	var parentID any
	if span.ParentUID != "" {
		id, _, err := findSpan(ctx, transaction, traceID, span.ParentUID)
		if err != nil {
			return 0, fmt.Errorf("resolve parent: %w", err)
		}
		parentID = id
	}
	attributes, err := safeAttributes(span.Attributes)
	if err != nil {
		return 0, err
	}
	const insertSQL = `INSERT INTO spans (
		uid, payload_sha256, trace_id, parent_id, name, kind, status,
		source, started_at, ended_at, duration_ms, attributes
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(uid) DO NOTHING`
	const selectSQL = `SELECT id, payload_sha256 FROM spans WHERE uid = ?`
	return insertImmutable(ctx, transaction, span.UID, insertSQL, selectSQL,
		traceID, parentID, span.Name, span.Kind, observability.SpanStatusRunning, span.Source,
		utc(span.StartedAt), nil, nil, attributes)
}

func insertEvent(ctx context.Context, transaction *sql.Tx, traceID int64, event observability.Event) error {
	spanID, _, err := findSpan(ctx, transaction, traceID, event.SpanUID)
	if err != nil {
		return err
	}
	attributes, err := safeAttributes(event.Attributes)
	if err != nil {
		return err
	}
	const insertSQL = `INSERT INTO span_events (
		uid, payload_sha256, trace_id, span_id, name, occurred_at, attributes, source
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(uid) DO NOTHING`
	const selectSQL = `SELECT id, payload_sha256 FROM span_events WHERE uid = ?`
	_, err = insertImmutable(ctx, transaction, event.UID, insertSQL, selectSQL,
		traceID, spanID, event.Name, utc(event.OccurredAt), attributes, event.Source)
	return err
}

func insertUsage(ctx context.Context, transaction *sql.Tx, traceID int64, usage observability.SpanUsage) error {
	spanID, kind, err := findSpan(ctx, transaction, traceID, usage.SpanUID)
	if err != nil {
		return err
	}
	if kind != "MODEL" {
		return fmt.Errorf("usage %q requires MODEL span, got %q", usage.UID, kind)
	}
	var source string
	if err := transaction.QueryRowContext(ctx, "SELECT source FROM spans WHERE id = ?", spanID).Scan(&source); err != nil {
		return err
	}
	if source != "NATIVE_HARNESS" {
		return fmt.Errorf("usage %q requires native harness provenance", usage.UID)
	}
	var existing int
	if err := transaction.QueryRowContext(ctx,
		"SELECT count(*) FROM usage WHERE span_id = ? AND uid <> ?", spanID, usage.UID).Scan(&existing); err != nil {
		return err
	}
	if existing != 0 {
		return fmt.Errorf("usage %q overlaps existing model span usage", usage.UID)
	}
	if usage.ProviderRequestID != "" {
		if len(usage.ProviderRequestID) > 256 {
			return fmt.Errorf("provider request identity exceeds size limit")
		}
		if err := transaction.QueryRowContext(ctx,
			"SELECT count(*) FROM usage WHERE harness = ? AND provider_request_id = ? AND uid <> ?",
			usage.Harness, usage.ProviderRequestID, usage.UID).Scan(&existing); err != nil {
			return err
		}
		if existing != 0 {
			return fmt.Errorf("usage %q overlaps existing provider request", usage.UID)
		}
	}
	const insertSQL = `INSERT INTO usage (
		uid, payload_sha256, trace_id, span_id, harness, model, observed_at,
		uncached_input_tokens, cache_read_tokens, cache_creation_tokens,
		output_tokens, reasoning_tokens, cost_micro_usd, cost_kind, provider_request_id
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(uid) DO NOTHING`
	const selectSQL = `SELECT id, payload_sha256 FROM usage WHERE uid = ?`
	_, err = insertImmutable(ctx, transaction, usage.UID, insertSQL, selectSQL,
		traceID, spanID, usage.Harness, usage.Model, utc(usage.ObservedAt),
		usage.UncachedInputTokens, usage.CacheReadTokens, usage.CacheCreationTokens,
		usage.OutputTokens, usage.ReasoningTokens, usage.CostMicroUSD, usage.CostKind, optionalString(usage.ProviderRequestID))
	return err
}
