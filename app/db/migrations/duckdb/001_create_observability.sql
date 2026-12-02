-- DuckDB observability v1. Example records and units below are synthetic.
-- This file is for an explicitly migrated, separate analytical database.
-- SQLite owns project, issue, execution, approval, and enforced budget state.
-- No foreign keys cross the SQLite/DuckDB boundary.

-- DuckDB uses explicit sequences for BIGINT internal primary keys; the public
-- uid is an independently generated UUID string (DB-15).
CREATE SEQUENCE traces_id_seq START 1;
CREATE SEQUENCE spans_id_seq START 1;
CREATE SEQUENCE span_events_id_seq START 1;
CREATE SEQUENCE usage_records_id_seq START 1;
CREATE SEQUENCE context_components_id_seq START 1;
CREATE SEQUENCE configuration_snapshots_id_seq START 1;
CREATE SEQUENCE budget_snapshots_id_seq START 1;

-- traces: one independently identifiable execution attempt.
-- Example: uid='trace-demo-1', execution_uid='exec-demo-1', attempt=1.
CREATE TABLE traces (
    id BIGINT PRIMARY KEY DEFAULT nextval('traces_id_seq'), -- Internal FK target, e.g. 1.
    uid VARCHAR NOT NULL UNIQUE, -- Public opaque UUID, e.g. '5d716e98-e0d3-434b-8544-e05ef000c21c'.
    payload_sha256 VARCHAR(64) NOT NULL, -- SHA-256 of canonical insert fields; rejects changed intent on retries.
    trace_id VARCHAR(32) NOT NULL UNIQUE, -- W3C 32-hex trace ID; e.g. '0123456789abcdef0123456789abcdef'.
    project_uid VARCHAR NOT NULL, -- SQLite project public ID, e.g. 'project-demo'; no cross-DB FK.
    issue_uid VARCHAR NOT NULL, -- SQLite issue public ID, e.g. 'issue-demo'.
    execution_uid VARCHAR NOT NULL, -- SQLite execution public ID, e.g. 'execution-demo'.
    attempt INTEGER NOT NULL CHECK (attempt > 0), -- Retry number; e.g. 1.
    name VARCHAR NOT NULL, -- Display name, e.g. 'Service health monitoring'.
    status VARCHAR NOT NULL CHECK (status IN ('RUNNING','SUCCEEDED','FAILED','STOPPED','INTERRUPTED')), -- Observed trace lifecycle; e.g. 'SUCCEEDED'.
    started_at TIMESTAMP NOT NULL, -- UTC timestamp, e.g. '2026-12-02 10:00:00'.
    ended_at TIMESTAMP, -- UTC completion timestamp; NULL while running.
    created_at TIMESTAMP NOT NULL DEFAULT current_timestamp, -- Database insertion time in UTC; e.g. '2026-12-02 10:00:00'.
    UNIQUE (execution_uid, attempt)
);
-- idx_traces_issue_uid_attempt: select attempt history for one SQLite issue.
-- Example predicate: WHERE issue_uid = 'issue-demo' ORDER BY attempt DESC.
CREATE INDEX idx_traces_issue_uid_attempt ON traces(issue_uid, attempt);

-- spans: operation tree for an execution; parent_id references internal spans.id.
-- Example: kind='CONTEXT', name='Load Engineering DNA', source='AE_RUNTIME'.
CREATE TABLE spans (
    id BIGINT PRIMARY KEY DEFAULT nextval('spans_id_seq'), -- Internal PK, e.g. 10.
    uid VARCHAR NOT NULL UNIQUE, -- Stable globally unique span UID; e.g. 'span-demo-10'.
    payload_sha256 VARCHAR(64) NOT NULL, -- SHA-256 of canonical insert fields; rejects changed intent on retries.
    trace_id BIGINT NOT NULL REFERENCES traces(id), -- Owner internal trace PK, e.g. 1.
    parent_id BIGINT REFERENCES spans(id), -- Parent internal PK; NULL for root span.
    name VARCHAR NOT NULL, -- Operation name, e.g. 'knowledge.select'.
    kind VARCHAR NOT NULL, -- Typed operation kind, e.g. 'KNOWLEDGE'.
    status VARCHAR NOT NULL CHECK (status IN ('RUNNING','SUCCEEDED','FAILED','STOPPED','UNAVAILABLE')), -- Observed lifecycle, e.g. 'SUCCEEDED'.
    source VARCHAR NOT NULL CHECK (source IN ('AE_RUNTIME','NATIVE_HARNESS','INFERRED')), -- Provenance, e.g. 'AE_RUNTIME'.
    started_at TIMESTAMP NOT NULL, -- UTC start; e.g. '2026-12-02 10:00:01'.
    ended_at TIMESTAMP, -- UTC completion; NULL if still running.
    duration_ms BIGINT CHECK (duration_ms >= 0), -- Observed duration in ms, e.g. 12; NULL if unknown.
    attributes JSON NOT NULL DEFAULT '{}', -- Redacted metadata ONLY, e.g. '{"knowledge_id":"ENGINEERING.md","load_policy":"BOOTSTRAP"}'; no prompts, paths, credentials or source code.
    created_at TIMESTAMP NOT NULL DEFAULT current_timestamp -- Persisted at UTC, e.g. '2026-12-02 10:00:01'.
);
-- idx_spans_trace_started_at: waterfall by trace in chronological order.
-- Example predicate: WHERE trace_id = 1 ORDER BY started_at, id.
CREATE INDEX idx_spans_trace_started_at ON spans(trace_id, started_at);
-- idx_spans_parent_id: expand children of a selected span.
-- Example predicate: WHERE parent_id = 10.
CREATE INDEX idx_spans_parent_id ON spans(parent_id);

-- span_events: immutable, bounded diagnostic events, not raw tool transcripts.
-- Example: name='knowledge.retrieved', attributes='{"document_id":"ENGINEERING.md"}'.
CREATE TABLE span_events (
    id BIGINT PRIMARY KEY DEFAULT nextval('span_events_id_seq'), -- Internal PK, e.g. 20.
    uid VARCHAR NOT NULL UNIQUE, -- Stable replay-safe event UUID, e.g. 'event-demo-20'.
    payload_sha256 VARCHAR(64) NOT NULL, -- SHA-256 of canonical insert fields; rejects changed intent on retries.
    trace_id BIGINT NOT NULL REFERENCES traces(id), -- Owner internal trace PK, e.g. 1.
    span_id BIGINT NOT NULL REFERENCES spans(id), -- Owner internal span PK, e.g. 10.
    name VARCHAR NOT NULL, -- Event name, e.g. 'operation.started'.
    occurred_at TIMESTAMP NOT NULL, -- UTC event time, e.g. '2026-12-02 10:00:01'.
    attributes JSON NOT NULL DEFAULT '{}', -- Sanitized event labels, e.g. '{"result":"PASSED"}'; never raw tool output.
    source VARCHAR NOT NULL CHECK (source IN ('AE_RUNTIME','NATIVE_HARNESS','INFERRED')) -- Provenance, e.g. 'AE_RUNTIME'.
);
-- idx_span_events_span_occurred_at: display ordered events in span inspector.
-- Example predicate: WHERE span_id = 10 ORDER BY occurred_at, id.
CREATE INDEX idx_span_events_span_occurred_at ON span_events(span_id, occurred_at);

-- usage_records: provider-observed model usage associated with one leaf span.
-- Example: provider='CLAUDE', model='sonnet', cache_read_tokens=9000,
-- cost_microusd=45000, cost_kind='ESTIMATED'. NULL means unavailable, never zero.
CREATE TABLE usage_records (
    id BIGINT PRIMARY KEY DEFAULT nextval('usage_records_id_seq'), -- Internal PK, e.g. 30.
    uid VARCHAR NOT NULL UNIQUE, -- Stable request/event UUID for deduplication, e.g. 'usage-demo-30'.
    payload_sha256 VARCHAR(64) NOT NULL, -- SHA-256 of canonical insert fields; rejects changed intent on retries.
    trace_id BIGINT NOT NULL REFERENCES traces(id), -- Owner internal trace PK, e.g. 1.
    span_id BIGINT NOT NULL REFERENCES spans(id), -- Observed model invocation PK; do not attach usage to inferred parent phases.
    provider VARCHAR NOT NULL, -- Provider identifier, e.g. 'CLAUDE'.
    model VARCHAR NOT NULL, -- Provider model key, e.g. 'claude-sonnet-4-6'.
    observed_at TIMESTAMP NOT NULL, -- UTC usage measurement timestamp, e.g. '2026-12-02 10:00:12'.
    uncached_input_tokens BIGINT CHECK (uncached_input_tokens >= 0), -- Uncached input count, e.g. 125; NULL if unavailable.
    cache_read_tokens BIGINT CHECK (cache_read_tokens >= 0), -- Cached input count, e.g. 9000; NULL if unavailable.
    cache_creation_tokens BIGINT CHECK (cache_creation_tokens >= 0), -- Cache write count, e.g. 200; NULL if unavailable.
    output_tokens BIGINT CHECK (output_tokens >= 0), -- Output count, e.g. 800; NULL if unavailable.
    reasoning_tokens BIGINT CHECK (reasoning_tokens >= 0), -- Reasoning count, e.g. 100; NULL if unavailable.
    cost_microusd BIGINT CHECK (cost_microusd >= 0), -- USD × 1,000,000, e.g. 45000 = $0.045; NULL if unknown.
    cost_kind VARCHAR NOT NULL CHECK (cost_kind IN ('REPORTED','ESTIMATED','UNAVAILABLE')), -- Cost provenance, e.g. 'ESTIMATED'.
    CHECK ((cost_kind = 'UNAVAILABLE' AND cost_microusd IS NULL) OR (cost_kind <> 'UNAVAILABLE' AND cost_microusd IS NOT NULL))
);
-- idx_usage_records_trace_observed_at: usage analytics by trace and time.
-- Example predicate: WHERE trace_id = 1 ORDER BY observed_at, id.
CREATE INDEX idx_usage_records_trace_observed_at ON usage_records(trace_id, observed_at);

-- context_components: selection vs injection vs actual observed retrieval.
-- Example: kind='SKILL', action='AVAILABLE', content_bytes=NULL.
CREATE TABLE context_components (
    id BIGINT PRIMARY KEY DEFAULT nextval('context_components_id_seq'), -- Internal PK, e.g. 40.
    uid VARCHAR NOT NULL UNIQUE, -- Stable event UUID, e.g. 'context-demo-40'.
    payload_sha256 VARCHAR(64) NOT NULL, -- SHA-256 of canonical insert fields; rejects changed intent on retries.
    trace_id BIGINT NOT NULL REFERENCES traces(id), -- Owner internal trace PK, e.g. 1.
    span_id BIGINT REFERENCES spans(id), -- Observed selection/retrieval span PK; NULL if not tied to a span.
    component_key VARCHAR NOT NULL, -- Stable knowledge/role/skill ID, e.g. 'ENGINEERING.md'.
    kind VARCHAR NOT NULL, -- DNA, ROLE, STANDARD, SKILL, KNOWLEDGE, PROJECT, ISSUE, etc.
    action VARCHAR NOT NULL CHECK (action IN ('AVAILABLE','SELECTED','INJECTED','RETRIEVED')), -- Evidence level, e.g. 'SELECTED'.
    load_policy VARCHAR, -- Bootstrap vs on-demand: 'BOOTSTRAP', 'ON_DEMAND'; NULL if unavailable.
    version VARCHAR, -- Source revision or pack version, e.g. '1.0.0'; NULL if unknown.
    content_sha256 VARCHAR, -- Content digest only, not body; NULL if unavailable.
    content_bytes BIGINT CHECK (content_bytes >= 0), -- Bytes actually measured, e.g. 2173; NULL if unavailable.
    estimated_tokens BIGINT CHECK (estimated_tokens >= 0), -- Heuristic estimate, e.g. 543; not model tokens.
    selection_reason VARCHAR, -- Safe, short reason, e.g. 'assigned developer role'; NULL if unknown.
    occurred_at TIMESTAMP NOT NULL, -- UTC time of evidence, e.g. '2026-12-02 10:00:01'.
    source VARCHAR NOT NULL CHECK (source IN ('AE_RUNTIME','NATIVE_HARNESS','INFERRED')) -- Provenance, e.g. 'AE_RUNTIME'.
);
-- idx_context_components_trace_occurred_at: timeline for context inspector.
-- Example predicate: WHERE trace_id = 1 ORDER BY occurred_at, id.
CREATE INDEX idx_context_components_trace_occurred_at ON context_components(trace_id, occurred_at);

-- configuration_snapshots: non-secret identifiers/version hashes for reproducible comparisons.
-- Example: metadata='{"knowledge_pack":"1.0.0","profile_revision":"3"}'.
CREATE TABLE configuration_snapshots (
    id BIGINT PRIMARY KEY DEFAULT nextval('configuration_snapshots_id_seq'), -- Internal PK, e.g. 50.
    uid VARCHAR NOT NULL UNIQUE, -- Public snapshot UUID, e.g. 'config-demo-50'.
    payload_sha256 VARCHAR(64) NOT NULL, -- SHA-256 of canonical insert fields; rejects changed intent on retries.
    trace_id BIGINT NOT NULL REFERENCES traces(id), -- Owner internal trace PK, e.g. 1.
    fingerprint VARCHAR NOT NULL, -- Hash of sanitized config, e.g. a 64-character SHA-256 hex.
    metadata JSON NOT NULL DEFAULT '{}', -- Safe version references only, e.g. '{"knowledge_pack":"1.0.0","role":"developer"}'; no raw config.
    captured_at TIMESTAMP NOT NULL -- UTC capture, e.g. '2026-12-02 10:00:00'.
);

-- budget_snapshots: historic reporting ONLY; SQLite remains budget authority.
-- Example: limit_microusd=5000000, known_spend_microusd=110000, currency='USD'.
CREATE TABLE budget_snapshots (
    id BIGINT PRIMARY KEY DEFAULT nextval('budget_snapshots_id_seq'), -- Internal PK, e.g. 60.
    uid VARCHAR NOT NULL UNIQUE, -- Snapshot UUID, e.g. 'budget-demo-60'.
    payload_sha256 VARCHAR(64) NOT NULL, -- SHA-256 of canonical insert fields; rejects changed intent on retries.
    trace_id BIGINT NOT NULL REFERENCES traces(id), -- Owner internal trace PK, e.g. 1.
    currency VARCHAR NOT NULL DEFAULT 'USD' CHECK (currency = 'USD'), -- Currency ISO code, e.g. 'USD'.
    limit_microusd BIGINT CHECK (limit_microusd >= 0), -- Configured cap in micro-USD; NULL if unset.
    known_spend_microusd BIGINT CHECK (known_spend_microusd >= 0), -- Known priced usage, micro-USD; NULL if none reported.
    coverage_status VARCHAR NOT NULL CHECK (coverage_status IN ('COMPLETE','PARTIAL','UNAVAILABLE')), -- Known price coverage, e.g. 'PARTIAL'.
    recorded_at TIMESTAMP NOT NULL -- UTC timestamp, e.g. '2026-12-02 10:04:00'.
);
-- idx_budget_snapshots_trace_recorded_at: current vs historical budget snapshot lookup.
-- Example predicate: WHERE trace_id = 1 ORDER BY recorded_at DESC, id DESC.
CREATE INDEX idx_budget_snapshots_trace_recorded_at ON budget_snapshots(trace_id, recorded_at);
