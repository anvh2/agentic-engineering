package duckdb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"time"

	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
)

// Read bounds keep one query result finite. A list that reaches its bound is
// reported in TraceDetail.Truncated instead of being silently cut.
const (
	maxReadSpans    = 5000
	maxReadRows     = 10000
	maxReadAttempts = 100
)

var _ observability.Reader = (*Store)(nil)

const summarySelect = `SELECT t.uid, t.trace_id, t.project_uid, t.issue_uid, t.execution_uid,
	t.attempt, t.name, COALESCE(o.status, t.status), t.started_at, COALESCE(o.ended_at, t.ended_at),
	o.id IS NOT NULL,
	(SELECT count(*) FROM spans s WHERE s.trace_id = t.id),
	t.id
	FROM traces t LEFT JOIN trace_outcomes o ON o.trace_id = t.id`

func scanSummary(row interface{ Scan(...any) error }) (observability.TraceSummary, int64, error) {
	var (
		summary observability.TraceSummary
		ended   sql.NullTime
		id      int64
	)
	t := &summary.Trace
	if err := row.Scan(&t.UID, &t.TraceID, &t.ProjectUID, &t.IssueUID, &t.ExecutionUID,
		&t.Attempt, &t.Name, &t.Status, &t.StartedAt, &ended, &summary.Finalized, &summary.SpanCount, &id); err != nil {
		return summary, 0, err
	}
	t.StartedAt = t.StartedAt.UTC()
	if ended.Valid {
		value := ended.Time.UTC()
		t.EndedAt = &value
	}
	return summary, id, nil
}

func (s *Store) ListTraces(ctx context.Context, issueUID string, limit int) ([]observability.TraceSummary, error) {
	if limit < 1 || limit > maxReadAttempts {
		return nil, fmt.Errorf("invalid trace page limit %d", limit)
	}
	rows, err := s.database.QueryContext(ctx, summarySelect+` WHERE t.issue_uid = ? ORDER BY t.started_at, t.attempt LIMIT ?`, issueUID, limit)
	if err != nil {
		return nil, fmt.Errorf("list traces: %w", err)
	}
	type item struct {
		summary observability.TraceSummary
		id      int64
	}
	var items []item
	for rows.Next() {
		summary, id, err := scanSummary(rows)
		if err != nil {
			return nil, closeRowsWithError(err, rows)
		}
		items = append(items, item{summary, id})
	}
	if err := closeRowsWithError(rows.Err(), rows); err != nil {
		return nil, err
	}
	result := make([]observability.TraceSummary, 0, len(items))
	for _, it := range items {
		it.summary.Usage, err = s.usageTotals(ctx, it.id)
		if err != nil {
			return nil, err
		}
		result = append(result, it.summary)
	}
	return result, nil
}

func (s *Store) GetTrace(ctx context.Context, executionUID string, attempt int) (observability.TraceDetail, error) {
	var detail observability.TraceDetail
	summary, id, err := scanSummary(s.database.QueryRowContext(ctx, summarySelect+` WHERE t.execution_uid = ? AND t.attempt = ?`, executionUID, attempt))
	if errors.Is(err, sql.ErrNoRows) {
		return detail, observability.ErrTraceNotFound
	}
	if err != nil {
		return detail, fmt.Errorf("read trace: %w", err)
	}
	if summary.Usage, err = s.usageTotals(ctx, id); err != nil {
		return detail, err
	}
	detail.Summary = summary
	readers := []func(context.Context, int64, *observability.TraceDetail) (bool, error){
		s.readSpans, s.readEvents, s.readUsage, s.readContext, s.readAgents, s.readTurns,
		s.readKnowledge, s.readAcceptance, s.readDelivery, s.readConfigurations, s.readBudgets,
	}
	names := []string{"spans", "events", "usage", "context", "agents", "turns", "knowledge", "acceptance", "delivery", "configurations", "budgets"}
	for i, read := range readers {
		truncated, err := read(ctx, id, &detail)
		if err != nil {
			return observability.TraceDetail{}, fmt.Errorf("read trace %s: %w", names[i], err)
		}
		if truncated {
			detail.Truncated = append(detail.Truncated, names[i])
		}
	}
	return detail, nil
}

func (s *Store) usageTotals(ctx context.Context, traceID int64) (observability.UsageTotals, error) {
	var (
		totals                                   observability.UsageTotals
		uncached, read, creation, out, reasoning sql.NullInt64
		cost                                     sql.NullInt64
		simulated                                int64
	)
	err := s.database.QueryRowContext(ctx, `SELECT count(*), count(cost_microusd),
		CAST(SUM(uncached_input_tokens) AS BIGINT), CAST(SUM(cache_read_tokens) AS BIGINT),
		CAST(SUM(cache_creation_tokens) AS BIGINT), CAST(SUM(output_tokens) AS BIGINT),
		CAST(SUM(reasoning_tokens) AS BIGINT), CAST(SUM(cost_microusd) AS BIGINT),
		count(*) FILTER (WHERE provider = ?)
		FROM usage_records WHERE trace_id = ?`, observability.ProviderAgentMock, traceID).Scan(
		&totals.Records, &totals.CostedRecords, &uncached, &read, &creation, &out, &reasoning, &cost, &simulated)
	if err != nil {
		return totals, fmt.Errorf("sum usage: %w", err)
	}
	totals.UncachedInputTokens, totals.CacheReadTokens = nullable(uncached), nullable(read)
	totals.CacheCreationTokens, totals.OutputTokens = nullable(creation), nullable(out)
	totals.ReasoningTokens, totals.CostMicroUSD = nullable(reasoning), nullable(cost)
	totals.Simulated = simulated > 0
	return totals, nil
}

func nullable(value sql.NullInt64) *int64 {
	if !value.Valid {
		return nil
	}
	return &value.Int64
}

func decodeAttributes(raw string) (map[string]string, error) {
	var values map[string]string
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		return nil, err
	}
	return values, nil
}

func (s *Store) readSpans(ctx context.Context, id int64, d *observability.TraceDetail) (bool, error) {
	rows, err := s.database.QueryContext(ctx, `SELECT s.uid, COALESCE(p.uid, ''), s.name, s.kind,
		COALESCE(o.status, CASE WHEN t.finalized THEN 'UNAVAILABLE' ELSE s.status END), s.source, s.started_at, COALESCE(o.ended_at, s.ended_at),
		COALESCE(o.duration_ms, s.duration_ms), CAST(s.attributes AS VARCHAR), CAST(o.attributes AS VARCHAR)
		FROM spans s LEFT JOIN spans p ON p.id = s.parent_id LEFT JOIN span_outcomes o ON o.span_id = s.id
		CROSS JOIN (SELECT EXISTS(SELECT 1 FROM trace_outcomes WHERE trace_id = ?) AS finalized) t
		WHERE s.trace_id = ? ORDER BY s.started_at, s.id LIMIT ?`, id, id, maxReadSpans+1)
	if err != nil {
		return false, err
	}
	for rows.Next() {
		var (
			span             observability.Span
			ended            sql.NullTime
			duration         sql.NullInt64
			attributes       string
			outcomeAttribute sql.NullString
		)
		if err := rows.Scan(&span.UID, &span.ParentUID, &span.Name, &span.Kind, &span.Status, &span.Source,
			&span.StartedAt, &ended, &duration, &attributes, &outcomeAttribute); err != nil {
			return false, closeRowsWithError(err, rows)
		}
		span.StartedAt = span.StartedAt.UTC()
		if ended.Valid {
			value := ended.Time.UTC()
			span.EndedAt = &value
		}
		span.DurationMS = nullable(duration)
		if span.Attributes, err = decodeAttributes(attributes); err != nil {
			return false, closeRowsWithError(err, rows)
		}
		if outcomeAttribute.Valid {
			extra, err := decodeAttributes(outcomeAttribute.String)
			if err != nil {
				return false, closeRowsWithError(err, rows)
			}
			maps.Copy(span.Attributes, extra)
		}
		d.Spans = append(d.Spans, span)
	}
	return truncate(&d.Spans, maxReadSpans), closeRowsWithError(rows.Err(), rows)
}

func truncate[T any](list *[]T, limit int) bool {
	if len(*list) <= limit {
		return false
	}
	*list = (*list)[:limit]
	return true
}

func (s *Store) readEvents(ctx context.Context, id int64, d *observability.TraceDetail) (bool, error) {
	rows, err := s.database.QueryContext(ctx, `SELECT e.uid, s.uid, e.name, e.occurred_at, e.source, CAST(e.attributes AS VARCHAR)
		FROM span_events e JOIN spans s ON s.id = e.span_id WHERE e.trace_id = ? ORDER BY e.occurred_at, e.id LIMIT ?`, id, maxReadRows+1)
	if err != nil {
		return false, err
	}
	for rows.Next() {
		var (
			e          observability.Event
			attributes string
		)
		if err := rows.Scan(&e.UID, &e.SpanUID, &e.Name, &e.OccurredAt, &e.Source, &attributes); err != nil {
			return false, closeRowsWithError(err, rows)
		}
		e.OccurredAt = e.OccurredAt.UTC()
		if e.Attributes, err = decodeAttributes(attributes); err != nil {
			return false, closeRowsWithError(err, rows)
		}
		d.Events = append(d.Events, e)
	}
	return truncate(&d.Events, maxReadRows), closeRowsWithError(rows.Err(), rows)
}

func (s *Store) readUsage(ctx context.Context, id int64, d *observability.TraceDetail) (bool, error) {
	rows, err := s.database.QueryContext(ctx, `SELECT u.uid, s.uid, u.provider, COALESCE(u.provider_request_id, ''), u.model, u.observed_at,
		u.uncached_input_tokens, u.cache_read_tokens, u.cache_creation_tokens, u.output_tokens, u.reasoning_tokens,
		u.cost_microusd, u.cost_kind FROM usage_records u JOIN spans s ON s.id = u.span_id
		WHERE u.trace_id = ? ORDER BY u.observed_at, u.id LIMIT ?`, id, maxReadRows+1)
	if err != nil {
		return false, err
	}
	for rows.Next() {
		var (
			u                                        observability.Usage
			uncached, read, creation, out, reasoning sql.NullInt64
			cost                                     sql.NullInt64
		)
		if err := rows.Scan(&u.UID, &u.SpanUID, &u.Provider, &u.ProviderRequestID, &u.Model, &u.ObservedAt,
			&uncached, &read, &creation, &out, &reasoning, &cost, &u.CostKind); err != nil {
			return false, closeRowsWithError(err, rows)
		}
		u.ObservedAt = u.ObservedAt.UTC()
		u.UncachedInputTokens, u.CacheReadTokens, u.CacheCreationTokens = nullable(uncached), nullable(read), nullable(creation)
		u.OutputTokens, u.ReasoningTokens, u.CostMicroUSD = nullable(out), nullable(reasoning), nullable(cost)
		d.Usage = append(d.Usage, u)
	}
	return truncate(&d.Usage, maxReadRows), closeRowsWithError(rows.Err(), rows)
}

func (s *Store) readContext(ctx context.Context, id int64, d *observability.TraceDetail) (bool, error) {
	rows, err := s.database.QueryContext(ctx, `SELECT c.uid, COALESCE(s.uid, ''), c.component_key, c.kind, COALESCE(c.action_v2, c.action),
		COALESCE(c.load_policy, ''), COALESCE(c.version, ''), COALESCE(c.content_sha256, ''), c.content_bytes, c.estimated_tokens,
		COALESCE(c.selection_reason, ''), c.occurred_at, c.source
		FROM context_components c LEFT JOIN spans s ON s.id = c.span_id
		WHERE c.trace_id = ? ORDER BY c.occurred_at, c.id LIMIT ?`, id, maxReadRows+1)
	if err != nil {
		return false, err
	}
	for rows.Next() {
		var (
			c             observability.ContextComponent
			bytes, tokens sql.NullInt64
		)
		if err := rows.Scan(&c.UID, &c.SpanUID, &c.ComponentKey, &c.Kind, &c.Action, &c.LoadPolicy, &c.Version,
			&c.ContentSHA256, &bytes, &tokens, &c.SelectionReason, &c.OccurredAt, &c.Source); err != nil {
			return false, closeRowsWithError(err, rows)
		}
		c.OccurredAt = c.OccurredAt.UTC()
		c.ContentBytes, c.EstimatedTokens = nullable(bytes), nullable(tokens)
		d.Context = append(d.Context, c)
	}
	return truncate(&d.Context, maxReadRows), closeRowsWithError(rows.Err(), rows)
}

func (s *Store) readAgents(ctx context.Context, id int64, d *observability.TraceDetail) (bool, error) {
	rows, err := s.database.QueryContext(ctx, `SELECT uid, agent_uid, role, harness, captured_at FROM trace_agents WHERE trace_id = ? ORDER BY id LIMIT ?`, id, maxReadRows+1)
	if err != nil {
		return false, err
	}
	for rows.Next() {
		var a observability.TraceAgent
		if err := rows.Scan(&a.UID, &a.AgentUID, &a.Role, &a.Harness, &a.CapturedAt); err != nil {
			return false, closeRowsWithError(err, rows)
		}
		a.CapturedAt = a.CapturedAt.UTC()
		d.Agents = append(d.Agents, a)
	}
	return truncate(&d.Agents, maxReadRows), closeRowsWithError(rows.Err(), rows)
}

func (s *Store) readTurns(ctx context.Context, id int64, d *observability.TraceDetail) (bool, error) {
	rows, err := s.database.QueryContext(ctx, `SELECT t.uid, a.uid, s.uid, t.ordinal, t.phase, t.status, t.started_at, t.ended_at
		FROM agent_turns t JOIN trace_agents a ON a.id = t.trace_agent_id JOIN spans s ON s.id = t.span_id
		WHERE a.trace_id = ? ORDER BY t.started_at, t.id LIMIT ?`, id, maxReadRows+1)
	if err != nil {
		return false, err
	}
	for rows.Next() {
		var (
			t     observability.AgentTurn
			ended sql.NullTime
		)
		if err := rows.Scan(&t.UID, &t.TraceAgentUID, &t.SpanUID, &t.Ordinal, &t.Phase, &t.Status, &t.StartedAt, &ended); err != nil {
			return false, closeRowsWithError(err, rows)
		}
		t.StartedAt = t.StartedAt.UTC()
		if ended.Valid {
			value := ended.Time.UTC()
			t.EndedAt = &value
		}
		d.Turns = append(d.Turns, t)
	}
	return truncate(&d.Turns, maxReadRows), closeRowsWithError(rows.Err(), rows)
}

func (s *Store) readKnowledge(ctx context.Context, id int64, d *observability.TraceDetail) (bool, error) {
	rows, err := s.database.QueryContext(ctx, `SELECT k.uid, t.uid, c.uid, k.occurred_at FROM knowledge_accesses k
		JOIN agent_turns t ON t.id = k.agent_turn_id JOIN context_components c ON c.id = k.context_component_id
		WHERE c.trace_id = ? ORDER BY k.occurred_at, k.id LIMIT ?`, id, maxReadRows+1)
	if err != nil {
		return false, err
	}
	for rows.Next() {
		var k observability.KnowledgeAccess
		if err := rows.Scan(&k.UID, &k.AgentTurnUID, &k.ContextComponentUID, &k.OccurredAt); err != nil {
			return false, closeRowsWithError(err, rows)
		}
		k.OccurredAt = k.OccurredAt.UTC()
		d.Knowledge = append(d.Knowledge, k)
	}
	return truncate(&d.Knowledge, maxReadRows), closeRowsWithError(rows.Err(), rows)
}

func (s *Store) readAcceptance(ctx context.Context, id int64, d *observability.TraceDetail) (bool, error) {
	rows, err := s.database.QueryContext(ctx, `SELECT a.uid, COALESCE(s.uid, ''), a.criterion_key, a.verdict, COALESCE(a.evidence_ref, ''), a.observed_at
		FROM acceptance_evidence a LEFT JOIN spans s ON s.id = a.span_id WHERE a.trace_id = ? ORDER BY a.observed_at, a.id LIMIT ?`, id, maxReadRows+1)
	if err != nil {
		return false, err
	}
	for rows.Next() {
		var a observability.AcceptanceEvidence
		if err := rows.Scan(&a.UID, &a.SpanUID, &a.CriterionKey, &a.Verdict, &a.EvidenceRef, &a.ObservedAt); err != nil {
			return false, closeRowsWithError(err, rows)
		}
		a.ObservedAt = a.ObservedAt.UTC()
		d.Acceptance = append(d.Acceptance, a)
	}
	return truncate(&d.Acceptance, maxReadRows), closeRowsWithError(rows.Err(), rows)
}

func (s *Store) readDelivery(ctx context.Context, id int64, d *observability.TraceDetail) (bool, error) {
	rows, err := s.database.QueryContext(ctx, `SELECT a.uid, COALESCE(s.uid, ''), a.kind, a.artifact_ref, a.observed_at
		FROM delivery_artifacts a LEFT JOIN spans s ON s.id = a.span_id WHERE a.trace_id = ? ORDER BY a.observed_at, a.id LIMIT ?`, id, maxReadRows+1)
	if err != nil {
		return false, err
	}
	for rows.Next() {
		var a observability.DeliveryArtifact
		if err := rows.Scan(&a.UID, &a.SpanUID, &a.Kind, &a.ArtifactRef, &a.ObservedAt); err != nil {
			return false, closeRowsWithError(err, rows)
		}
		a.ObservedAt = a.ObservedAt.UTC()
		d.Delivery = append(d.Delivery, a)
	}
	return truncate(&d.Delivery, maxReadRows), closeRowsWithError(rows.Err(), rows)
}

func (s *Store) readConfigurations(ctx context.Context, id int64, d *observability.TraceDetail) (bool, error) {
	rows, err := s.database.QueryContext(ctx, `SELECT uid, fingerprint, CAST(metadata AS VARCHAR), captured_at FROM configuration_snapshots WHERE trace_id = ? ORDER BY captured_at, id LIMIT ?`, id, maxReadRows+1)
	if err != nil {
		return false, err
	}
	for rows.Next() {
		var (
			c        observability.ConfigurationSnapshot
			metadata string
		)
		if err := rows.Scan(&c.UID, &c.Fingerprint, &metadata, &c.CapturedAt); err != nil {
			return false, closeRowsWithError(err, rows)
		}
		c.CapturedAt = c.CapturedAt.UTC()
		if c.Metadata, err = decodeAttributes(metadata); err != nil {
			return false, closeRowsWithError(err, rows)
		}
		d.Configurations = append(d.Configurations, c)
	}
	return truncate(&d.Configurations, maxReadRows), closeRowsWithError(rows.Err(), rows)
}

func (s *Store) readBudgets(ctx context.Context, id int64, d *observability.TraceDetail) (bool, error) {
	rows, err := s.database.QueryContext(ctx, `SELECT uid, currency, limit_microusd, known_spend_microusd, coverage_status, recorded_at FROM budget_snapshots WHERE trace_id = ? ORDER BY recorded_at, id LIMIT ?`, id, maxReadRows+1)
	if err != nil {
		return false, err
	}
	for rows.Next() {
		var (
			b            observability.BudgetSnapshot
			limit, spend sql.NullInt64
		)
		if err := rows.Scan(&b.UID, &b.Currency, &limit, &spend, &b.CoverageStatus, &b.RecordedAt); err != nil {
			return false, closeRowsWithError(err, rows)
		}
		b.RecordedAt = b.RecordedAt.UTC()
		b.LimitMicroUSD, b.KnownSpendMicroUSD = nullable(limit), nullable(spend)
		d.Budgets = append(d.Budgets, b)
	}
	return truncate(&d.Budgets, maxReadRows), closeRowsWithError(rows.Err(), rows)
}

// ListUnfinalized returns trace anchors that never received an outcome, such
// as attempts cut short by a crash. It is bounded and oldest first.
func (s *Store) ListUnfinalized(ctx context.Context, limit int) ([]observability.Trace, error) {
	if limit < 1 || limit > maxReadRows {
		return nil, fmt.Errorf("invalid unfinalized page limit %d", limit)
	}
	rows, err := s.database.QueryContext(ctx, summarySelect+` WHERE o.id IS NULL ORDER BY t.started_at, t.id LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("list unfinalized traces: %w", err)
	}
	var result []observability.Trace
	var ids []int64
	for rows.Next() {
		summary, id, err := scanSummary(rows)
		if err != nil {
			return nil, closeRowsWithError(err, rows)
		}
		result = append(result, summary.Trace)
		ids = append(ids, id)
	}
	if err := closeRowsWithError(rows.Err(), rows); err != nil {
		return nil, err
	}
	for i, id := range ids {
		active, err := s.lastActivity(ctx, id)
		if err != nil {
			return nil, err
		}
		result[i].ActiveUntil = active
	}
	return result, nil
}

// lastActivity is the latest start or completion any span of the trace shows,
// or nil for a trace with no span.
func (s *Store) lastActivity(ctx context.Context, traceID int64) (*time.Time, error) {
	var at sql.NullTime
	err := s.database.QueryRowContext(ctx, `SELECT max(moment) FROM (
		SELECT s.started_at AS moment FROM spans s WHERE s.trace_id = ?
		UNION ALL SELECT s.ended_at FROM spans s WHERE s.trace_id = ?
		UNION ALL SELECT o.ended_at FROM span_outcomes o WHERE o.trace_id = ?)`, traceID, traceID, traceID).Scan(&at)
	if err != nil {
		return nil, fmt.Errorf("read trace activity: %w", err)
	}
	if !at.Valid {
		return nil, nil
	}
	value := at.Time.UTC()
	return &value, nil
}

// FindAttempt returns the stored anchor and numbering state of an attempt so a
// later process can continue it. The anchor is returned exactly as written.
func (s *Store) FindAttempt(ctx context.Context, executionUID string, attempt int) (observability.ResumePoint, bool, error) {
	var point observability.ResumePoint
	var (
		ended sql.NullTime
		id    int64
	)
	t := &point.Trace
	err := s.database.QueryRowContext(ctx, `SELECT id, uid, trace_id, project_uid, issue_uid, execution_uid, attempt, name, status, started_at, ended_at
		FROM traces WHERE execution_uid = ? AND attempt = ?`, executionUID, attempt).Scan(
		&id, &t.UID, &t.TraceID, &t.ProjectUID, &t.IssueUID, &t.ExecutionUID, &t.Attempt, &t.Name, &t.Status, &t.StartedAt, &ended)
	if errors.Is(err, sql.ErrNoRows) {
		return point, false, nil
	}
	if err != nil {
		return point, false, fmt.Errorf("find attempt: %w", err)
	}
	t.StartedAt = t.StartedAt.UTC()
	if ended.Valid {
		value := ended.Time.UTC()
		t.EndedAt = &value
	}
	point.Agents, point.Ordinals = map[string]string{}, map[string]int{}
	rows, err := s.database.QueryContext(ctx, `SELECT a.agent_uid, a.uid, COALESCE(MAX(t.ordinal), 0)
		FROM trace_agents a LEFT JOIN agent_turns t ON t.trace_agent_id = a.id WHERE a.trace_id = ? GROUP BY a.agent_uid, a.uid`, id)
	if err != nil {
		return point, false, fmt.Errorf("find attempt agents: %w", err)
	}
	for rows.Next() {
		var agentUID, snapshot string
		var ordinal int
		if err := rows.Scan(&agentUID, &snapshot, &ordinal); err != nil {
			return point, false, closeRowsWithError(err, rows)
		}
		point.Agents[agentUID], point.Ordinals[snapshot] = snapshot, ordinal
	}
	return point, true, closeRowsWithError(rows.Err(), rows)
}
