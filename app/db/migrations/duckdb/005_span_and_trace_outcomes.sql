-- Span and trace rows are immutable once written, so lifecycle completion is a
-- separate append-only outcome. A span or trace without an outcome is still
-- running or was interrupted before it could be finalized.
CREATE SEQUENCE span_outcomes_id_seq START 1;
CREATE SEQUENCE trace_outcomes_id_seq START 1;

CREATE TABLE span_outcomes (
    id BIGINT PRIMARY KEY DEFAULT nextval('span_outcomes_id_seq'), -- Internal PK.
    uid VARCHAR NOT NULL UNIQUE, -- Deterministic public UID derived from the span UID.
    payload_sha256 VARCHAR(64) NOT NULL, -- Replay fingerprint; a changed outcome is rejected.
    trace_id BIGINT NOT NULL REFERENCES traces(id), -- Owner trace.
    span_id BIGINT NOT NULL UNIQUE REFERENCES spans(id), -- At most one outcome per span.
    status VARCHAR NOT NULL CHECK (status IN ('SUCCEEDED','FAILED','STOPPED','UNAVAILABLE')), -- Final observed status.
    ended_at TIMESTAMP NOT NULL, -- UTC completion.
    duration_ms BIGINT CHECK (duration_ms >= 0), -- Observed duration; NULL if unknown.
    attributes JSON NOT NULL DEFAULT '{}' -- Sanitized completion metadata merged over start attributes on read.
);

CREATE TABLE trace_outcomes (
    id BIGINT PRIMARY KEY DEFAULT nextval('trace_outcomes_id_seq'), -- Internal PK.
    uid VARCHAR NOT NULL UNIQUE, -- Deterministic public UID derived from the trace UID.
    payload_sha256 VARCHAR(64) NOT NULL, -- Replay fingerprint.
    trace_id BIGINT NOT NULL UNIQUE REFERENCES traces(id), -- At most one outcome per trace.
    status VARCHAR NOT NULL CHECK (status IN ('SUCCEEDED','FAILED','STOPPED','INTERRUPTED')), -- Final observed status.
    ended_at TIMESTAMP NOT NULL -- UTC completion.
);
