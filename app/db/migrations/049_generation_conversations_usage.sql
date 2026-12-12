-- Execution generation, collaboration and observability.
--
-- An objective is the generation of an execution: a fresh start creates a new
-- one and the execution keeps the abandoned ones. The objectives table and its
-- lifecycle (status, wake budget, timestamps) go: the current generation is
-- executions.generation, and a generation is active while it is current and the
-- execution is not ACCEPTED. Participants name their execution and generation.
-- Generation keys are opaque strings; the existing objective ids are kept.
--
-- Conversations: one per issue (history spans every attempt and generation) and
-- one per Direct Chat scope. Messages: mail, handoffs, structured review
-- evidence and chat transcripts share one table with a kind. Usage: turn usage
-- and chat reply usage share one table.

-- 1. Which execution owns each generation.
CREATE TEMP TABLE generation_claim AS
  SELECT objective_id AS generation, id AS execution_id FROM executions WHERE objective_id IS NOT NULL
  UNION
  SELECT h.value, e.id FROM executions e, json_each(e.checkpoint, '$.history') h
  WHERE EXISTS (SELECT 1 FROM objectives o WHERE o.id = h.value)
  UNION
  SELECT p.objective_id, a.execution_id
  FROM execution_participants p
  JOIN execution_sessions s ON s.participant_id = p.id
  JOIN execution_turns t ON t.session_id = s.id
  JOIN execution_attempts a ON a.id = t.attempt_id;

CREATE TABLE migration_guard (
  generations_claimed_twice INTEGER NOT NULL CHECK (generations_claimed_twice = 0)
);
INSERT INTO migration_guard
  SELECT count(*) FROM (SELECT generation FROM generation_claim GROUP BY generation HAVING count(*) > 1);
DROP TABLE migration_guard;

CREATE TABLE generation_owner (
  generation   TEXT PRIMARY KEY,
  execution_id INTEGER NOT NULL
);
INSERT INTO generation_owner(generation, execution_id) SELECT generation, execution_id FROM generation_claim;
DROP TABLE generation_claim;

-- History from before the database had executions (migration 008): no
-- execution owns it and none of its messages belongs to an issue or an attempt.
-- The schema has no place for it, so it is removed; the backup taken before the
-- upgrade keeps it and the upgrade report counts it (ADR-018). Nothing else
-- that no execution owns may be removed: it stops the upgrade.
CREATE TEMP TABLE legacy_generation AS
  SELECT o.id AS generation FROM objectives o
  WHERE o.id NOT IN (SELECT generation FROM generation_owner)
    AND julianday(o.created_at) < julianday((SELECT applied_at FROM schema_migrations WHERE version = 8))
    AND NOT EXISTS (SELECT 1 FROM messages m WHERE m.objective_id = o.id
                    AND (m.issue_id IS NOT NULL OR m.execution_attempt_id IS NOT NULL));

CREATE TABLE migration_guard (
  generations_no_execution_owns INTEGER NOT NULL CHECK (generations_no_execution_owns = 0)
);
INSERT INTO migration_guard
  SELECT count(*) FROM objectives o
  WHERE o.id NOT IN (SELECT generation FROM generation_owner)
    AND o.id NOT IN (SELECT generation FROM legacy_generation);
DROP TABLE migration_guard;

CREATE TEMP TABLE legacy_participant AS
  SELECT id FROM execution_participants WHERE objective_id IN (SELECT generation FROM legacy_generation);
CREATE TEMP TABLE legacy_turn AS
  SELECT t.id FROM execution_turns t JOIN execution_sessions s ON s.id = t.session_id
  WHERE s.participant_id IN (SELECT id FROM legacy_participant);
CREATE TEMP TABLE legacy_message AS
  SELECT seq FROM messages WHERE objective_id IN (SELECT generation FROM legacy_generation);

-- A Director message that a fresh start replayed into a later objective is a
-- copy of one the same issue already holds (same request key and text). A
-- conversation keeps one message per Director request, so the copy goes.
CREATE TEMP TABLE replayed_message AS
  SELECT m.seq FROM messages m
  JOIN generation_owner g ON g.generation = m.objective_id
  JOIN executions e ON e.id = g.execution_id
  WHERE m.issue_id IS NULL AND m.from_username = 'human' AND EXISTS (
    SELECT 1 FROM messages o WHERE o.issue_id = e.issue_id AND o.from_username = 'human'
      AND o.idempotency_key = m.idempotency_key AND o.body = m.body);

-- What is removed, read by the application for the upgrade report.
CREATE TEMP TABLE upgrade_removed (item TEXT PRIMARY KEY, amount REAL NOT NULL);
INSERT INTO upgrade_removed
  SELECT 'preExecutionGenerations', count(*) FROM legacy_generation
  UNION ALL SELECT 'preExecutionParticipants', count(*) FROM legacy_participant
  UNION ALL SELECT 'preExecutionSessions', count(*) FROM execution_sessions WHERE participant_id IN (SELECT id FROM legacy_participant)
  UNION ALL SELECT 'preExecutionTurns', count(*) FROM legacy_turn
  UNION ALL SELECT 'preExecutionMessages', count(*) FROM legacy_message
  UNION ALL SELECT 'preExecutionReviews', count(*) FROM reviews WHERE objective_id IN (SELECT generation FROM legacy_generation)
  UNION ALL SELECT 'preExecutionMessageDeliveries', count(*) FROM message_deliveries WHERE message_seq IN (SELECT seq FROM legacy_message)
  UNION ALL SELECT 'preExecutionUsageRecords', count(*) FROM usage_records WHERE turn_id IN (SELECT id FROM legacy_turn)
  UNION ALL SELECT 'preExecutionUsageRecordsWithoutCost', count(*) FROM usage_records WHERE turn_id IN (SELECT id FROM legacy_turn) AND cost_usd_estimate IS NULL
  UNION ALL SELECT 'preExecutionCostUsdEstimate', coalesce(sum(cost_usd_estimate), 0) FROM usage_records WHERE turn_id IN (SELECT id FROM legacy_turn)
  UNION ALL SELECT 'preExecutionUncachedInputTokens', coalesce(sum(uncached_input), 0) FROM usage_records WHERE turn_id IN (SELECT id FROM legacy_turn)
  UNION ALL SELECT 'preExecutionCacheReadTokens', coalesce(sum(cache_read), 0) FROM usage_records WHERE turn_id IN (SELECT id FROM legacy_turn)
  UNION ALL SELECT 'preExecutionCacheWriteTokens', coalesce(sum(cache_write), 0) FROM usage_records WHERE turn_id IN (SELECT id FROM legacy_turn)
  UNION ALL SELECT 'preExecutionOutputTokens', coalesce(sum(output), 0) FROM usage_records WHERE turn_id IN (SELECT id FROM legacy_turn)
  UNION ALL SELECT 'replayedDirectorMessages', count(*) FROM replayed_message;

DELETE FROM usage_records WHERE turn_id IN (SELECT id FROM legacy_turn);
DELETE FROM message_deliveries WHERE message_seq IN (SELECT seq FROM legacy_message UNION SELECT seq FROM replayed_message);
DELETE FROM reviews WHERE objective_id IN (SELECT generation FROM legacy_generation);
DELETE FROM messages WHERE seq IN (SELECT seq FROM legacy_message UNION SELECT seq FROM replayed_message);
DELETE FROM execution_turns WHERE id IN (SELECT id FROM legacy_turn);
DELETE FROM execution_sessions WHERE participant_id IN (SELECT id FROM legacy_participant);
DELETE FROM execution_participants WHERE id IN (SELECT id FROM legacy_participant);
DROP TABLE legacy_generation;
DROP TABLE legacy_participant;
DROP TABLE legacy_turn;
DROP TABLE legacy_message;
DROP TABLE replayed_message;

-- 2. executions: objective_id becomes generation, without the objectives key.
CREATE TABLE executions_rebuilt (
  id               INTEGER PRIMARY KEY AUTOINCREMENT,
  uid              VARCHAR(64) NOT NULL,
  issue_id         INTEGER NOT NULL,
  generation       TEXT,
  phase            TEXT NOT NULL,
  version          INTEGER NOT NULL,
  checkpoint       TEXT NOT NULL,
  context_snapshots TEXT NOT NULL DEFAULT '',
  accepted_at      TEXT,
  created_at       TEXT NOT NULL,
  updated_at       TEXT NOT NULL,
  CONSTRAINT uq_executions_uid UNIQUE (uid),
  CONSTRAINT uq_executions_issue_id UNIQUE (issue_id),
  CONSTRAINT uq_executions_generation UNIQUE (generation),
  CONSTRAINT fk_executions_issue_id FOREIGN KEY (issue_id) REFERENCES issues(id) ON DELETE RESTRICT,
  CONSTRAINT chk_executions_version CHECK (version > 0),
  CONSTRAINT chk_executions_checkpoint CHECK (json_valid(checkpoint)),
  CONSTRAINT chk_executions_context_snapshots CHECK (context_snapshots = '' OR json_valid(context_snapshots)),
  CONSTRAINT chk_executions_phase CHECK (phase IN ('PREPARING','IMPLEMENTING','REVIEWING','REVISING','RESPONDING',
    'STOPPING','ACCEPTING','IN_REVIEW','ACCEPTED','STOPPED','INTERRUPTED','FAILED'))
);
-- accepted_at records the Director's acceptance of the current generation; the
-- objectives of accepted executions were settled DONE.
INSERT INTO executions_rebuilt(id, uid, issue_id, generation, phase, version, checkpoint, context_snapshots, accepted_at, created_at, updated_at)
  SELECT e.id, e.uid, e.issue_id, e.objective_id, e.phase, e.version, e.checkpoint, e.context_snapshots,
    CASE WHEN e.phase = 'ACCEPTED' OR o.status = 'DONE' THEN coalesce(o.updated_at, e.updated_at) END,
    e.created_at, e.updated_at
  FROM executions e LEFT JOIN objectives o ON o.id = e.objective_id;

-- A generation that is not the current one, or that was accepted, is settled:
-- no session of it may be resumed.
UPDATE execution_sessions SET state = 'CLOSED', closed_at = coalesce(closed_at, created_at)
  WHERE state = 'ACTIVE' AND participant_id IN (
    SELECT p.id FROM execution_participants p
    WHERE NOT EXISTS (SELECT 1 FROM executions_rebuilt e WHERE e.generation = p.objective_id AND e.accepted_at IS NULL));
DROP TABLE executions;
ALTER TABLE executions_rebuilt RENAME TO executions;

-- 3. execution_participants: execution and generation replace the objective;
-- notified_seq was never read.
CREATE TABLE participants_rebuilt (
  id             TEXT PRIMARY KEY,
  execution_id   INTEGER NOT NULL REFERENCES executions(id) ON DELETE RESTRICT,
  generation     TEXT NOT NULL,
  username       TEXT NOT NULL,
  agent          TEXT NOT NULL,
  role           TEXT NOT NULL,
  workdir        TEXT NOT NULL,
  read_seq       INTEGER NOT NULL DEFAULT 0,
  created_at     TEXT NOT NULL,
  agent_id       TEXT NOT NULL DEFAULT '',
  agent_name     TEXT NOT NULL DEFAULT '',
  model          TEXT NOT NULL DEFAULT '',
  knowledge_root TEXT NOT NULL DEFAULT '',
  languages      TEXT NOT NULL DEFAULT '[]',
  assigned       TEXT NOT NULL DEFAULT '[]',
  duty           TEXT NOT NULL DEFAULT '',
  CONSTRAINT uq_execution_participants_generation_username UNIQUE (generation, username),
  CONSTRAINT chk_execution_participants_agent CHECK (agent IN ('CLAUDE', 'CODEX')),
  CONSTRAINT chk_execution_participants_duty CHECK (duty IN ('', 'ASSIGNEE', 'REVIEWER'))
);
INSERT INTO participants_rebuilt(id, execution_id, generation, username, agent, role, workdir, read_seq, created_at,
    agent_id, agent_name, model, knowledge_root, languages, assigned, duty)
  SELECT p.id, g.execution_id, p.objective_id, p.username, p.agent, p.role, p.workdir, p.read_seq, p.created_at,
    p.agent_id, p.agent_name, p.model, p.knowledge_root, p.languages, p.assigned, p.duty
  FROM execution_participants p JOIN generation_owner g ON g.generation = p.objective_id;
DROP TABLE execution_participants;
ALTER TABLE participants_rebuilt RENAME TO execution_participants;
CREATE INDEX idx_execution_participants_execution_id ON execution_participants(execution_id);

-- 4. conversations
CREATE TABLE conversations (
  id             INTEGER PRIMARY KEY AUTOINCREMENT,
  kind           TEXT NOT NULL,
  issue_id       INTEGER REFERENCES issues(id) ON DELETE CASCADE,
  agent_id       INTEGER REFERENCES agents(id) ON DELETE RESTRICT,
  harness        TEXT,
  project_id     TEXT REFERENCES projects(id) ON DELETE RESTRICT,
  repository_dir TEXT NOT NULL DEFAULT '',
  last_session   TEXT NOT NULL DEFAULT '{}',
  created_at     TEXT NOT NULL,
  updated_at     TEXT NOT NULL,
  CONSTRAINT chk_conversations_kind CHECK (kind IN ('ISSUE', 'AGENT', 'HARNESS')),
  CONSTRAINT chk_conversations_scope CHECK (
    (kind = 'ISSUE' AND issue_id IS NOT NULL AND agent_id IS NULL AND harness IS NULL AND project_id IS NULL) OR
    (kind = 'AGENT' AND issue_id IS NULL AND agent_id IS NOT NULL AND harness IS NULL) OR
    (kind = 'HARNESS' AND issue_id IS NULL AND agent_id IS NULL AND harness IN ('Claude', 'Codex'))),
  CONSTRAINT chk_conversations_last_session CHECK (json_valid(last_session))
);
CREATE UNIQUE INDEX uq_conversations_issue_id ON conversations(issue_id) WHERE issue_id IS NOT NULL;
CREATE UNIQUE INDEX uq_conversations_chat_scope
  ON conversations(ifnull(agent_id, 0), ifnull(harness, ''), ifnull(project_id, '')) WHERE kind <> 'ISSUE';

INSERT INTO conversations(id, kind, agent_id, harness, project_id, repository_dir, last_session, created_at, updated_at)
  SELECT id, CASE WHEN agent_id IS NOT NULL THEN 'AGENT' ELSE 'HARNESS' END, agent_id, harness, project_id,
    repository_dir, last_session, created_at, updated_at FROM chat_conversations ORDER BY id;
INSERT INTO conversations(kind, issue_id, created_at, updated_at)
  SELECT 'ISSUE', issue_id, created_at, created_at FROM issue_conversations ORDER BY issue_id;
INSERT INTO conversations(kind, issue_id, created_at, updated_at)
  SELECT 'ISSUE', e.issue_id, e.created_at, e.created_at FROM executions e
  WHERE NOT EXISTS (SELECT 1 FROM conversations c WHERE c.issue_id = e.issue_id);

-- 5. messages
CREATE TABLE messages_rebuilt (
  seq                  INTEGER PRIMARY KEY AUTOINCREMENT,
  id                   TEXT NOT NULL,
  conversation_id      INTEGER NOT NULL REFERENCES conversations(id) ON DELETE RESTRICT,
  kind                 TEXT NOT NULL,
  generation           TEXT,
  execution_attempt_id INTEGER REFERENCES execution_attempts(id) ON DELETE RESTRICT,
  from_username        TEXT NOT NULL DEFAULT '',
  from_turn_id         TEXT REFERENCES execution_turns(id) ON DELETE RESTRICT,
  to_username          TEXT NOT NULL DEFAULT '',
  body                 TEXT NOT NULL,
  body_sha256          TEXT NOT NULL DEFAULT '',
  idempotency_key      TEXT NOT NULL DEFAULT '',
  verdict              TEXT,
  summary              TEXT NOT NULL DEFAULT '',
  verification         TEXT NOT NULL DEFAULT '',
  role                 TEXT,
  author               TEXT NOT NULL DEFAULT '',
  blocks               TEXT NOT NULL DEFAULT '[]',
  error                TEXT NOT NULL DEFAULT '',
  created_at           TEXT NOT NULL,
  CONSTRAINT uq_messages_id UNIQUE (id),
  CONSTRAINT chk_messages_kind CHECK (kind IN ('MAIL', 'HANDOFF', 'REVIEW', 'CHAT')),
  CONSTRAINT chk_messages_mail CHECK (kind = 'CHAT' OR
    (generation IS NOT NULL AND from_username <> '' AND idempotency_key <> '' AND role IS NULL)),
  CONSTRAINT chk_messages_chat CHECK (kind <> 'CHAT' OR
    (role IN ('DIRECTOR', 'AGENT', 'SYSTEM') AND generation IS NULL AND idempotency_key = '' AND verdict IS NULL)),
  CONSTRAINT chk_messages_review CHECK ((kind = 'REVIEW') = (verdict IS NOT NULL)),
  CONSTRAINT chk_messages_verdict CHECK (verdict IS NULL OR verdict IN ('APPROVED', 'CHANGES_REQUESTED')),
  CONSTRAINT chk_messages_blocks CHECK (json_valid(blocks))
);

-- Every review has its notice message, written in the same transaction; the
-- migration refuses otherwise instead of dropping structured evidence.
CREATE TABLE migration_guard (
  reviews_without_a_message INTEGER NOT NULL CHECK (reviews_without_a_message = 0)
);
INSERT INTO migration_guard
  SELECT count(*) FROM reviews r
  WHERE NOT EXISTS (SELECT 1 FROM messages m WHERE m.idempotency_key = 'review-' || r.id);
DROP TABLE migration_guard;

INSERT INTO messages_rebuilt(seq, id, conversation_id, kind, generation, execution_attempt_id, from_username, from_turn_id,
    to_username, body, body_sha256, idempotency_key, verdict, summary, verification, created_at)
  SELECT m.seq, m.id,
    (SELECT c.id FROM conversations c WHERE c.issue_id = coalesce(m.issue_id,
       (SELECT e.issue_id FROM generation_owner g JOIN executions e ON e.id = g.execution_id WHERE g.generation = m.objective_id))),
    CASE WHEN r.id IS NOT NULL THEN 'REVIEW'
         WHEN m.idempotency_key LIKE 'handoff-%' THEN 'HANDOFF' ELSE 'MAIL' END,
    m.objective_id, m.execution_attempt_id, m.from_username, m.from_turn_id, m.to_username, m.body, m.body_sha256,
    m.idempotency_key, r.verdict, coalesce(r.summary, ''), coalesce(r.verification, ''), m.created_at
  FROM messages m LEFT JOIN reviews r ON m.idempotency_key = 'review-' || r.id
  ORDER BY m.seq;

INSERT INTO messages_rebuilt(id, conversation_id, kind, role, author, body, blocks, error, created_at)
  SELECT 'chat_' || id, conversation_id, 'CHAT', role, author, body, blocks, error, created_at
  FROM chat_messages ORDER BY conversation_id, seq;

CREATE TABLE chat_message_map (
  old_id INTEGER PRIMARY KEY,
  seq    INTEGER NOT NULL
);
INSERT INTO chat_message_map(old_id, seq)
  SELECT cm.id, m.seq FROM chat_messages cm JOIN messages_rebuilt m ON m.id = 'chat_' || cm.id;

-- 6. usage
CREATE TABLE usage (
  id                    INTEGER PRIMARY KEY AUTOINCREMENT,
  turn_id               TEXT REFERENCES execution_turns(id) ON DELETE RESTRICT,
  message_id            INTEGER REFERENCES messages(seq) ON DELETE CASCADE,
  provider              TEXT NOT NULL,
  model                 TEXT NOT NULL DEFAULT '',
  uncached_input        INTEGER,
  cache_read            INTEGER,
  cache_write           INTEGER,
  output                INTEGER,
  reasoning             INTEGER,
  cost_usd_estimate     REAL,
  cost_kind             TEXT NOT NULL DEFAULT 'unknown',
  normalization_version INTEGER NOT NULL,
  raw                   TEXT NOT NULL,
  cumulative            TEXT NOT NULL DEFAULT '',
  session_cost          REAL,
  source                TEXT,
  peak_context          INTEGER,
  coverage              TEXT NOT NULL DEFAULT 'COMPLETE',
  created_at            TEXT NOT NULL,
  CONSTRAINT chk_usage_subject CHECK ((turn_id IS NULL) <> (message_id IS NULL)),
  CONSTRAINT chk_usage_peak_context CHECK (peak_context IS NULL OR peak_context >= 0),
  CONSTRAINT chk_usage_coverage CHECK (coverage IN ('COMPLETE', 'PARTIAL')),
  CONSTRAINT chk_usage_chat CHECK (message_id IS NULL OR
    (provider IN ('Claude', 'Codex') AND source IN ('ACP', 'NATIVE_CLI') AND (session_cost IS NULL OR session_cost >= 0))),
  CONSTRAINT chk_usage_counts CHECK (
    (uncached_input IS NULL OR uncached_input >= 0) AND (cache_read IS NULL OR cache_read >= 0) AND
    (cache_write IS NULL OR cache_write >= 0) AND (output IS NULL OR output >= 0) AND
    (cost_usd_estimate IS NULL OR cost_usd_estimate >= 0))
);
CREATE UNIQUE INDEX uq_usage_turn_provider_model ON usage(turn_id, provider, model) WHERE turn_id IS NOT NULL;
CREATE UNIQUE INDEX uq_usage_message_id ON usage(message_id) WHERE message_id IS NOT NULL;

INSERT INTO usage(turn_id, provider, model, uncached_input, cache_read, cache_write, output, reasoning, cost_usd_estimate,
    cost_kind, normalization_version, raw, cumulative, peak_context, coverage, created_at)
  SELECT turn_id, provider, model, uncached_input, cache_read, cache_write, output, reasoning, cost_usd_estimate,
    cost_kind, normalization_version, raw, cumulative, peak_context, coverage, created_at
  FROM usage_records ORDER BY id;
INSERT INTO usage(message_id, provider, model, uncached_input, cache_read, cache_write, output, cost_usd_estimate,
    cost_kind, normalization_version, raw, session_cost, source, created_at)
  SELECT map.seq, u.provider, '', u.input_tokens, u.cache_read, u.cache_write, u.output_tokens, u.cost_usd_estimate,
    CASE WHEN u.cost_usd_estimate IS NULL THEN 'unknown' ELSE 'provider_api_equivalent_estimate' END,
    1, '{}', u.cost_cumulative, u.source, u.created_at
  FROM chat_usage u JOIN chat_message_map map ON map.old_id = u.message_id ORDER BY u.message_id;

-- 7. Swap.
DROP TABLE chat_usage;
DROP TABLE usage_records;
DROP TABLE reviews;
DROP TABLE chat_messages;
DROP TABLE chat_conversations;
DROP TABLE issue_conversations;
DROP TABLE messages;
DROP TABLE objectives;
DROP TABLE chat_message_map;
DROP TABLE generation_owner;
ALTER TABLE messages_rebuilt RENAME TO messages;

CREATE UNIQUE INDEX uq_messages_generation_sender_key ON messages(generation, from_username, idempotency_key) WHERE kind <> 'CHAT';
CREATE UNIQUE INDEX uq_messages_conversation_human_key ON messages(conversation_id, idempotency_key)
  WHERE kind <> 'CHAT' AND from_username = 'human';
CREATE INDEX idx_messages_generation_seq ON messages(generation, seq) WHERE generation IS NOT NULL;
CREATE INDEX idx_messages_conversation_seq ON messages(conversation_id, seq);
CREATE INDEX idx_messages_execution_attempt_id ON messages(execution_attempt_id) WHERE execution_attempt_id IS NOT NULL;
