-- Analytical evidence only; SQLite remains authoritative.
CREATE SEQUENCE trace_agents_id_seq START 1;
CREATE SEQUENCE agent_turns_id_seq START 1;
CREATE SEQUENCE knowledge_accesses_id_seq START 1;
CREATE SEQUENCE acceptance_evidence_id_seq START 1;
CREATE SEQUENCE delivery_artifacts_id_seq START 1;

-- trace_agents: participant snapshot, e.g. developer using CLAUDE.
CREATE TABLE trace_agents (
    id BIGINT PRIMARY KEY DEFAULT nextval('trace_agents_id_seq'), -- Internal key, e.g. 1.
    uid VARCHAR NOT NULL UNIQUE, -- Public observation UUID, e.g. 'agent-snapshot-1'.
    payload_sha256 VARCHAR(64) NOT NULL, -- Replay digest, e.g. SHA-256 hex.
    trace_id BIGINT NOT NULL REFERENCES traces(id), -- Internal trace key, e.g. 1.
    agent_uid VARCHAR NOT NULL, -- SQLite agent UID, e.g. 'developer-1'.
    role VARCHAR NOT NULL, -- Role key, e.g. 'DEVELOPER'.
    harness VARCHAR NOT NULL, -- Harness key, e.g. 'CLAUDE'.
    captured_at TIMESTAMP NOT NULL, -- UTC capture, e.g. '2026-12-02 10:00:00'.
    UNIQUE(trace_id, agent_uid)
);
-- agent_turns: completed or observed turn, e.g. implementation turn 1.
CREATE TABLE agent_turns (
    id BIGINT PRIMARY KEY DEFAULT nextval('agent_turns_id_seq'), -- Internal key, e.g. 1.
    uid VARCHAR NOT NULL UNIQUE, -- Public observation UID, e.g. 'turn-1'.
    payload_sha256 VARCHAR(64) NOT NULL, -- Replay digest, e.g. SHA-256 hex.
    trace_agent_id BIGINT NOT NULL REFERENCES trace_agents(id), -- Participant key, e.g. 1.
    span_id BIGINT NOT NULL REFERENCES spans(id), -- Operation key, e.g. 10.
    ordinal INTEGER NOT NULL CHECK (ordinal > 0), -- Turn number, e.g. 1.
    phase VARCHAR NOT NULL, -- Runtime phase, e.g. 'IMPLEMENTING'.
    status VARCHAR NOT NULL CHECK (status IN ('RUNNING','SUCCEEDED','FAILED','STOPPED')), -- Observed state, e.g. 'SUCCEEDED'.
    started_at TIMESTAMP NOT NULL, -- UTC start, e.g. '2026-12-02 10:00:00'.
    ended_at TIMESTAMP, -- UTC end, NULL when unknown.
    UNIQUE(trace_agent_id, ordinal)
);
-- knowledge_accesses: observed access metadata, never document bodies.
CREATE TABLE knowledge_accesses (
    id BIGINT PRIMARY KEY DEFAULT nextval('knowledge_accesses_id_seq'), -- Internal key, e.g. 1.
    uid VARCHAR NOT NULL UNIQUE, -- Public observation UID, e.g. 'access-1'.
    payload_sha256 VARCHAR(64) NOT NULL, -- Replay digest, e.g. SHA-256 hex.
    agent_turn_id BIGINT NOT NULL REFERENCES agent_turns(id), -- Turn key, e.g. 1.
    context_component_id BIGINT NOT NULL REFERENCES context_components(id), -- Context evidence key, e.g. 40.
    occurred_at TIMESTAMP NOT NULL -- UTC access, e.g. '2026-12-02 10:00:02'.
);
-- acceptance_evidence: historical verification result, not approval authority.
CREATE TABLE acceptance_evidence (
    id BIGINT PRIMARY KEY DEFAULT nextval('acceptance_evidence_id_seq'), -- Internal key, e.g. 1.
    uid VARCHAR NOT NULL UNIQUE, -- Public observation UID, e.g. 'check-1'.
    payload_sha256 VARCHAR(64) NOT NULL, -- Replay digest, e.g. SHA-256 hex.
    trace_id BIGINT NOT NULL REFERENCES traces(id), -- Trace key, e.g. 1.
    span_id BIGINT REFERENCES spans(id), -- Verification operation, e.g. 10.
    criterion_key VARCHAR NOT NULL, -- Stable criterion identifier, e.g. 'AC-01'.
    verdict VARCHAR NOT NULL CHECK (verdict IN ('PASSED','FAILED','UNVERIFIED')), -- Observed verdict, e.g. 'PASSED'.
    evidence_ref VARCHAR, -- Sanitized evidence identifier, e.g. 'test-result-1'.
    observed_at TIMESTAMP NOT NULL -- UTC observation, e.g. '2026-12-02 10:04:00'.
);
-- delivery_artifacts: references to observed code delivery, never source content.
CREATE TABLE delivery_artifacts (
    id BIGINT PRIMARY KEY DEFAULT nextval('delivery_artifacts_id_seq'), -- Internal key, e.g. 1.
    uid VARCHAR NOT NULL UNIQUE, -- Public observation UID, e.g. 'delivery-1'.
    payload_sha256 VARCHAR(64) NOT NULL, -- Replay digest, e.g. SHA-256 hex.
    trace_id BIGINT NOT NULL REFERENCES traces(id), -- Trace key, e.g. 1.
    span_id BIGINT REFERENCES spans(id), -- Delivery operation, e.g. 10.
    kind VARCHAR NOT NULL CHECK (kind IN ('COMMIT','PULL_REQUEST','CHECK','PATCH')), -- Artifact kind, e.g. 'COMMIT'.
    artifact_ref VARCHAR NOT NULL, -- Sanitized reference, e.g. commit SHA.
    observed_at TIMESTAMP NOT NULL -- UTC observation, e.g. '2026-12-02 10:04:00'.
);
-- Index for turn lookup, e.g. WHERE trace_agent_id = 1.
CREATE INDEX idx_agent_turns_trace_agent_id ON agent_turns(trace_agent_id);
-- Index for access timeline, e.g. WHERE agent_turn_id = 1.
CREATE INDEX idx_knowledge_accesses_agent_turn_id ON knowledge_accesses(agent_turn_id);
-- Index for verification history, e.g. WHERE trace_id = 1.
CREATE INDEX idx_acceptance_evidence_trace_id ON acceptance_evidence(trace_id);
-- Index for delivery history, e.g. WHERE trace_id = 1.
CREATE INDEX idx_delivery_artifacts_trace_id ON delivery_artifacts(trace_id);
