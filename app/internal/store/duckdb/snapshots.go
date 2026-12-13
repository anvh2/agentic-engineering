package duckdb

import (
	"context"
	"database/sql"
	"fmt"

	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
)

func insertContext(ctx context.Context, transaction *sql.Tx, traceID int64, item observability.ContextComponent) error {
	var spanID any
	if item.SpanUID != "" {
		id, _, err := findSpan(ctx, transaction, traceID, item.SpanUID)
		if err != nil {
			return fmt.Errorf("resolve context span: %w", err)
		}
		spanID = id
	}
	legacyAction := item.Action
	switch item.Action {
	case "REUSED", "SKIPPED":
		legacyAction = "SELECTED"
	case "READ":
		legacyAction = "RETRIEVED"
	}
	const insertSQL = `INSERT INTO context_components (
		uid, payload_sha256, trace_id, span_id, component_key, kind, action, action_v2,
		load_policy, version, content_sha256, content_bytes, estimated_tokens,
		selection_reason, occurred_at, source
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(uid) DO NOTHING`
	const selectSQL = `SELECT id, payload_sha256 FROM context_components WHERE uid = ?`
	_, err := insertImmutable(ctx, transaction, item.UID, item, insertSQL, selectSQL,
		traceID, spanID, item.ComponentKey, item.Kind, legacyAction, item.Action,
		optionalString(item.LoadPolicy), optionalString(item.Version),
		optionalString(item.ContentSHA256), item.ContentBytes, item.EstimatedTokens,
		optionalString(item.SelectionReason), utc(item.OccurredAt), item.Source)
	return err
}

func insertConfiguration(ctx context.Context, transaction *sql.Tx, traceID int64, item observability.ConfigurationSnapshot) error {
	metadata, err := safeAttributes(item.Metadata)
	if err != nil {
		return err
	}
	const insertSQL = `INSERT INTO configuration_snapshots (
		uid, payload_sha256, trace_id, fingerprint, metadata, captured_at
	) VALUES (?, ?, ?, ?, ?, ?)
	ON CONFLICT(uid) DO NOTHING`
	const selectSQL = `SELECT id, payload_sha256 FROM configuration_snapshots WHERE uid = ?`
	_, err = insertImmutable(ctx, transaction, item.UID, item, insertSQL, selectSQL,
		traceID, item.Fingerprint, metadata, utc(item.CapturedAt))
	return err
}

func insertBudget(ctx context.Context, transaction *sql.Tx, traceID int64, item observability.BudgetSnapshot) error {
	const insertSQL = `INSERT INTO budget_snapshots (
		uid, payload_sha256, trace_id, currency, limit_microusd,
		known_spend_microusd, coverage_status, recorded_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(uid) DO NOTHING`
	const selectSQL = `SELECT id, payload_sha256 FROM budget_snapshots WHERE uid = ?`
	_, err := insertImmutable(ctx, transaction, item.UID, item, insertSQL, selectSQL,
		traceID, item.Currency, item.LimitMicroUSD, item.KnownSpendMicroUSD,
		item.CoverageStatus, utc(item.RecordedAt))
	return err
}
