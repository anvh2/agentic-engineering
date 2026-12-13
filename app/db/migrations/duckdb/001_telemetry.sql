-- DuckDB telemetry projection. SQLite owns business state; this file only holds observations.
-- Cross-database references are integers (project_id, issue_id, attempt_id), never foreign keys.
-- Outcome columns (spans.status/ended_at/duration_ms/attributes, traces.status/ended_at) are updated in
-- place once. Never index them: DuckDB rejects an UPDATE of an indexed column on a referenced row.

CREATE SEQUENCE traces_id_seq START 1;
CREATE SEQUENCE spans_id_seq START 1;
CREATE SEQUENCE span_events_id_seq START 1;
CREATE SEQUENCE usage_id_seq START 1;
CREATE SEQUENCE context_components_id_seq START 1;
CREATE SEQUENCE configuration_snapshots_id_seq START 1;
CREATE SEQUENCE budget_snapshots_id_seq START 1;

CREATE TABLE traces (
    id BIGINT PRIMARY KEY DEFAULT nextval('traces_id_seq'),
    uid VARCHAR NOT NULL UNIQUE,
    payload_sha256 VARCHAR(64) NOT NULL,
    trace_id VARCHAR(32) NOT NULL UNIQUE,
    project_id BIGINT NOT NULL CHECK (project_id > 0),
    issue_id BIGINT NOT NULL CHECK (issue_id > 0),
    attempt_id BIGINT NOT NULL UNIQUE CHECK (attempt_id > 0),
    attempt_number INTEGER NOT NULL CHECK (attempt_number > 0),
    name VARCHAR NOT NULL,
    status VARCHAR NOT NULL CHECK (status IN ('RUNNING','SUCCEEDED','FAILED','STOPPED','INTERRUPTED')),
    started_at TIMESTAMP NOT NULL,
    ended_at TIMESTAMP,
    created_at TIMESTAMP NOT NULL DEFAULT current_timestamp
);
CREATE INDEX idx_traces_issue ON traces(issue_id, started_at);

CREATE TABLE spans (
    id BIGINT PRIMARY KEY DEFAULT nextval('spans_id_seq'),
    uid VARCHAR NOT NULL UNIQUE,
    payload_sha256 VARCHAR(64) NOT NULL,
    trace_id BIGINT NOT NULL REFERENCES traces(id),
    parent_id BIGINT REFERENCES spans(id),
    name VARCHAR NOT NULL,
    kind VARCHAR NOT NULL,
    status VARCHAR NOT NULL CHECK (status IN ('RUNNING','SUCCEEDED','FAILED','STOPPED','UNAVAILABLE')),
    source VARCHAR NOT NULL CHECK (source IN ('AE_RUNTIME','NATIVE_HARNESS','INFERRED')),
    started_at TIMESTAMP NOT NULL,
    ended_at TIMESTAMP,
    duration_ms BIGINT CHECK (duration_ms >= 0),
    attributes JSON NOT NULL DEFAULT '{}',
    created_at TIMESTAMP NOT NULL DEFAULT current_timestamp
);
CREATE INDEX idx_spans_trace_started_at ON spans(trace_id, started_at);
CREATE INDEX idx_spans_parent_id ON spans(parent_id);

CREATE TABLE span_events (
    id BIGINT PRIMARY KEY DEFAULT nextval('span_events_id_seq'),
    uid VARCHAR NOT NULL UNIQUE,
    payload_sha256 VARCHAR(64) NOT NULL,
    trace_id BIGINT NOT NULL REFERENCES traces(id),
    span_id BIGINT NOT NULL REFERENCES spans(id),
    name VARCHAR NOT NULL,
    occurred_at TIMESTAMP NOT NULL,
    attributes JSON NOT NULL DEFAULT '{}',
    source VARCHAR NOT NULL CHECK (source IN ('AE_RUNTIME','NATIVE_HARNESS','INFERRED'))
);
CREATE INDEX idx_span_events_span_occurred_at ON span_events(span_id, occurred_at);

CREATE TABLE usage (
    id BIGINT PRIMARY KEY DEFAULT nextval('usage_id_seq'),
    uid VARCHAR NOT NULL UNIQUE,
    payload_sha256 VARCHAR(64) NOT NULL,
    trace_id BIGINT NOT NULL REFERENCES traces(id),
    span_id BIGINT NOT NULL UNIQUE REFERENCES spans(id),
    harness VARCHAR NOT NULL,
    provider_request_id VARCHAR,
    model VARCHAR NOT NULL,
    observed_at TIMESTAMP NOT NULL,
    uncached_input_tokens BIGINT CHECK (uncached_input_tokens >= 0),
    cache_read_tokens BIGINT CHECK (cache_read_tokens >= 0),
    cache_creation_tokens BIGINT CHECK (cache_creation_tokens >= 0),
    output_tokens BIGINT CHECK (output_tokens >= 0),
    reasoning_tokens BIGINT CHECK (reasoning_tokens >= 0),
    cost_micro_usd BIGINT CHECK (cost_micro_usd >= 0),
    cost_kind VARCHAR NOT NULL CHECK (cost_kind IN ('ESTIMATED','REPORTED','UNKNOWN')),
    CHECK ((cost_kind = 'UNKNOWN') = (cost_micro_usd IS NULL))
);
CREATE INDEX idx_usage_trace_observed_at ON usage(trace_id, observed_at);
CREATE UNIQUE INDEX idx_usage_provider_request ON usage(harness, provider_request_id);

CREATE TABLE context_components (
    id BIGINT PRIMARY KEY DEFAULT nextval('context_components_id_seq'),
    uid VARCHAR NOT NULL UNIQUE,
    payload_sha256 VARCHAR(64) NOT NULL,
    trace_id BIGINT NOT NULL REFERENCES traces(id),
    span_id BIGINT REFERENCES spans(id),
    component_key VARCHAR NOT NULL,
    kind VARCHAR NOT NULL,
    action VARCHAR NOT NULL CHECK (action IN ('AVAILABLE','SELECTED','INJECTED','REUSED','READ','SKIPPED','RETRIEVED')),
    load_policy VARCHAR,
    version VARCHAR,
    content_sha256 VARCHAR,
    content_bytes BIGINT CHECK (content_bytes >= 0),
    estimated_tokens BIGINT CHECK (estimated_tokens >= 0),
    selection_reason VARCHAR,
    occurred_at TIMESTAMP NOT NULL,
    source VARCHAR NOT NULL CHECK (source IN ('AE_RUNTIME','NATIVE_HARNESS','INFERRED'))
);
CREATE INDEX idx_context_components_trace_occurred_at ON context_components(trace_id, occurred_at);

CREATE TABLE configuration_snapshots (
    id BIGINT PRIMARY KEY DEFAULT nextval('configuration_snapshots_id_seq'),
    uid VARCHAR NOT NULL UNIQUE,
    payload_sha256 VARCHAR(64) NOT NULL,
    trace_id BIGINT NOT NULL REFERENCES traces(id),
    fingerprint VARCHAR NOT NULL,
    metadata JSON NOT NULL DEFAULT '{}',
    captured_at TIMESTAMP NOT NULL
);

CREATE TABLE budget_snapshots (
    id BIGINT PRIMARY KEY DEFAULT nextval('budget_snapshots_id_seq'),
    uid VARCHAR NOT NULL UNIQUE,
    payload_sha256 VARCHAR(64) NOT NULL,
    trace_id BIGINT NOT NULL REFERENCES traces(id),
    currency VARCHAR NOT NULL DEFAULT 'USD' CHECK (currency = 'USD'),
    limit_micro_usd BIGINT CHECK (limit_micro_usd >= 0),
    known_spend_micro_usd BIGINT CHECK (known_spend_micro_usd >= 0),
    coverage_status VARCHAR NOT NULL CHECK (coverage_status IN ('COMPLETE','PARTIAL','UNAVAILABLE')),
    recorded_at TIMESTAMP NOT NULL
);
CREATE INDEX idx_budget_snapshots_trace_recorded_at ON budget_snapshots(trace_id, recorded_at);
