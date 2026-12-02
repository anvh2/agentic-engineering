package duckdb

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

// TraceRecord is a persisted attempt anchor; SQLite is still the authority
// for live execution and issue status.
type TraceRecord struct {
	ID int64
	Trace Trace
}

type SpanRecord struct {
	ID int64
	Span Span
}

type UsageSummary struct {
	Records int64
	CostedRecords int64
	CacheReadTokens *int64
	KnownCostMicroUSD *int64
}

// GetTraceByExecution resolves the trace for one business execution attempt.
// No DuckDB business-entity foreign key is implied.
func (s *Store) GetTraceByExecution(ctx context.Context, executionUID string, attempt int) (TraceRecord, error) {
	var record TraceRecord
	var ended sql.NullTime
	err := s.database.QueryRowContext(ctx, `SELECT
		id, uid, trace_id, project_uid, issue_uid, execution_uid,
		attempt, name, status, started_at, ended_at
		FROM traces WHERE execution_uid = ? AND attempt = ?`,
		executionUID, attempt).Scan(
		&record.ID, &record.Trace.UID, &record.Trace.TraceID,
		&record.Trace.ProjectUID, &record.Trace.IssueUID, &record.Trace.ExecutionUID,
		&record.Trace.Attempt, &record.Trace.Name, &record.Trace.Status,
		&record.Trace.StartedAt, &ended)
	if err != nil {
		return TraceRecord{}, fmt.Errorf("find observability trace: %w", err)
	}
	if ended.Valid {
		value := ended.Time.UTC()
		record.Trace.EndedAt = &value
	}
	return record, nil
}

// ListSpans returns a chronological trace hierarchy with stable public UIDs.
// The UI builds parent/child relationships from Span.ParentUID.
func (s *Store) ListSpans(ctx context.Context, traceUID string, limit int) ([]SpanRecord, error) {
	if limit < 1 || limit > 10000 {
		return nil, fmt.Errorf("invalid span page limit %d", limit)
	}
	rows, err := s.database.QueryContext(ctx, `SELECT
		s.id, s.uid, COALESCE(p.uid, ''), s.name, s.kind, s.status,
		s.source, s.started_at, s.ended_at, s.duration_ms,
		CAST(s.attributes AS VARCHAR)
		FROM spans s
		JOIN traces t ON t.id = s.trace_id
		LEFT JOIN spans p ON p.id = s.parent_id
		WHERE t.uid = ?
		ORDER BY s.started_at, s.id
		LIMIT ?`, traceUID, limit)
	if err != nil {
		return nil, fmt.Errorf("list DuckDB spans: %w", err)
	}
	result := make([]SpanRecord, 0)
	for rows.Next() {
		var (
			record SpanRecord
			ended sql.NullTime
			duration sql.NullInt64
			attributes string
		)
		if err := rows.Scan(&record.ID, &record.Span.UID, &record.Span.ParentUID,
			&record.Span.Name, &record.Span.Kind, &record.Span.Status,
			&record.Span.Source, &record.Span.StartedAt, &ended, &duration,
			&attributes); err != nil {
			return nil, errorsJoinClose(err, rows)
		}
		if ended.Valid {
			value := ended.Time.UTC()
			record.Span.EndedAt = &value
		}
		if duration.Valid {
			value := duration.Int64
			record.Span.DurationMS = &value
		}
		if err := json.Unmarshal([]byte(attributes), &record.Span.Attributes); err != nil {
			return nil, errorsJoinClose(fmt.Errorf("decode span %s attributes: %w", record.Span.UID, err), rows)
		}
		result = append(result, record)
	}
	if err := errorsJoinClose(rows.Err(), rows); err != nil {
		return nil, err
	}
	return result, nil
}

// SummarizeUsage aggregates only leaf usage records, never parent spans, so
// cached tokens and priced usage are not counted twice in a waterfall.
func (s *Store) SummarizeUsage(ctx context.Context, traceUID string) (UsageSummary, error) {
	var summary UsageSummary
	var (
		cacheRead sql.NullInt64
		knownCost sql.NullInt64
	)
	err := s.database.QueryRowContext(ctx, `SELECT
		COUNT(u.id), COUNT(u.cost_microusd), SUM(u.cache_read_tokens),
		SUM(u.cost_microusd)
		FROM usage_records u
		JOIN traces t ON t.id = u.trace_id
		WHERE t.uid = ?`, traceUID).Scan(
		&summary.Records, &summary.CostedRecords, &cacheRead, &knownCost)
	if err != nil {
		return UsageSummary{}, fmt.Errorf("summarize observability usage: %w", err)
	}
	if cacheRead.Valid {
		value := cacheRead.Int64
		summary.CacheReadTokens = &value
	}
	if knownCost.Valid {
		value := knownCost.Int64
		summary.KnownCostMicroUSD = &value
	}
	return summary, nil
}

// Append-only records use UTC. Keep this file free of any business-state
// updates; cross-database consistency is handled by later ingestion design.
var _ = time.UTC
