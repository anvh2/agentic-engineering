-- Execution generation and issue messages.
--
-- An objective is the generation of an execution: a fresh start creates a new
-- one and the execution keeps the abandoned ones. The objectives table and its
-- lifecycle (status, wake budget, timestamps) go: the current generation is
-- executions.generation, and a generation is active while it is current and the
-- execution is not ACCEPTED. Participants name their execution and generation.
-- Generation keys are opaque strings; the existing objective ids are kept.
--
-- An issue's messages belong to the issue conversation, which is kept. Reviews
-- keep their own table and point at the notice message the assignee reads. Chat
-- conversations, chat messages and both kinds of usage are different business
-- entities and stay as they are.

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
-- The durable run of one issue (renamed to executions below).
-- Example {"uid":"00000000-0000-4000-8000-000000000001","issue_id":1,"phase":"IMPLEMENTING","version":5}.
CREATE TABLE executions_rebuilt (
  id               INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key; example 1.
  uid              VARCHAR(64) NOT NULL, -- Public UUID; example '00000000-0000-4000-8000-000000000001'.
  issue_id         INTEGER NOT NULL, -- Issue that owns the execution; one execution per issue; example 1.
  generation       TEXT, -- Key of the current generation; NULL before preparation and after a fresh start until prepared; example 'obj_1'.
  phase            TEXT NOT NULL, -- Runtime phase; example 'IMPLEMENTING'.
  version          INTEGER NOT NULL, -- Compare-and-swap checkpoint version; example 5.
  checkpoint       TEXT NOT NULL, -- Typed recovery data: the frozen request, preparation flag and earlier generations; example {"request":{"issueId":"issue-1"},"prepared":false,"history":["obj_1"]}.
  context_snapshots TEXT NOT NULL DEFAULT '', -- Context each duty was given, keyed ASSIGNEE and REVIEWER, or empty; example {"ASSIGNEE":{"agentId":"agent-1","harness":"Claude","role":"Developer"}}.
  accepted_at      TEXT, -- UTC time the Director accepted the current generation; NULL until then; example '2026-12-12T10:00:00Z'.
  created_at       TEXT NOT NULL, -- UTC RFC3339 creation time; example '2026-12-12T09:00:00Z'.
  updated_at       TEXT NOT NULL, -- UTC time of the last durable transition; example '2026-12-12T09:05:00Z'.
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
-- One agent's place in one execution generation (renamed to execution_participants below).
-- Example {"id":"ptc_1","execution_id":1,"generation":"obj_1","username":"dev","duty":"ASSIGNEE"}.
CREATE TABLE participants_rebuilt (
  id             TEXT PRIMARY KEY, -- Opaque public key agents see; example 'ptc_1'.
  execution_id   INTEGER NOT NULL REFERENCES executions(id) ON DELETE RESTRICT, -- Owning execution; example 1.
  generation     TEXT NOT NULL, -- Generation the participant belongs to; example 'obj_1'.
  username       TEXT NOT NULL, -- Name other participants mention, unique in the generation; example 'dev'.
  agent          TEXT NOT NULL, -- Native harness, CLAUDE or CODEX; example 'CLAUDE'.
  role           TEXT NOT NULL, -- Role label given at start; example 'Developer'.
  workdir        TEXT NOT NULL, -- Directory its sessions run in; example '/work/api'.
  read_seq       INTEGER NOT NULL DEFAULT 0, -- Highest message seq read_messages returned to it; 0 when none; example 12.
  created_at     TEXT NOT NULL, -- UTC RFC3339 creation time; example '2026-12-12T09:00:00Z'.
  agent_id       TEXT NOT NULL DEFAULT '', -- Public id of the configured agent; empty for participants recorded before agents existed; example 'agent-1'.
  agent_name     TEXT NOT NULL DEFAULT '', -- Agent display name at start; example 'Ada'.
  model          TEXT NOT NULL DEFAULT '', -- Model override, empty for the harness default; example ''.
  knowledge_root TEXT NOT NULL DEFAULT '', -- Directory of its materialized knowledge; empty when none; example '/data/knowledge/obj_1/dev'.
  languages      TEXT NOT NULL DEFAULT '[]', -- Languages used to select knowledge, a string array; example ["go"].
  assigned       TEXT NOT NULL DEFAULT '[]', -- Knowledge document IDs assigned at start, a string array; example ["go.testing"].
  duty           TEXT NOT NULL DEFAULT '', -- ASSIGNEE, REVIEWER or empty; example 'REVIEWER'.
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
-- Participants of one execution; serves WHERE execution_id = ?.
CREATE INDEX idx_execution_participants_execution_id ON execution_participants(execution_id);

-- 4. Every issue with an execution has its conversation.
INSERT INTO issue_conversations(issue_id, uid, created_at)
  SELECT e.issue_id, i.uid, e.created_at FROM executions e JOIN issues i ON i.id = e.issue_id
  WHERE NOT EXISTS (SELECT 1 FROM issue_conversations c WHERE c.issue_id = e.issue_id);

-- 5. messages
-- Mail between participants of one issue, handoffs and review notices (renamed to messages below).
-- Example {"seq":1,"id":"msg_1","kind":"MAIL","from_username":"dev","to_username":"reviewer","body":"Ready."}.
CREATE TABLE messages_rebuilt (
  seq                  INTEGER PRIMARY KEY AUTOINCREMENT, -- Global order and internal key; example 42.
  id                   TEXT NOT NULL, -- Opaque public key; example 'msg_1'.
  issue_id             INTEGER NOT NULL REFERENCES issue_conversations(issue_id) ON DELETE RESTRICT, -- Issue conversation it belongs to, across attempts and generations; example 1.
  kind                 TEXT NOT NULL, -- MAIL, HANDOFF (the assignee's request for review) or REVIEW (the notice of a review); example 'MAIL'.
  generation           TEXT NOT NULL, -- Generation that sent it; example 'obj_1'.
  execution_attempt_id INTEGER REFERENCES execution_attempts(id) ON DELETE RESTRICT, -- Attempt it was sent in; NULL for mail outside an attempt; example 3.
  from_username        TEXT NOT NULL, -- Sender; 'human' is the Director; example 'dev'.
  from_turn_id         TEXT REFERENCES execution_turns(id) ON DELETE RESTRICT, -- Turn that sent it; NULL for Director messages; example 'trn_1'.
  to_username          TEXT NOT NULL DEFAULT '', -- Recipient, empty when addressed to nobody in particular; example 'reviewer'.
  body                 TEXT NOT NULL, -- Message text; example 'Ready for review.'.
  body_sha256          TEXT NOT NULL, -- SHA-256 of the body, compared when a key is repeated.
  idempotency_key      TEXT NOT NULL, -- Sender's request key; a repeat returns the stored message; example 'handoff-trn_1'.
  created_at           TEXT NOT NULL, -- UTC RFC3339 time; example '2026-12-12T09:00:00Z'.
  CONSTRAINT uq_messages_id UNIQUE (id),
  CONSTRAINT chk_messages_kind CHECK (kind IN ('MAIL', 'HANDOFF', 'REVIEW'))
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

INSERT INTO messages_rebuilt(seq, id, issue_id, kind, generation, execution_attempt_id, from_username, from_turn_id,
    to_username, body, body_sha256, idempotency_key, created_at)
  SELECT m.seq, m.id,
    coalesce(m.issue_id, (SELECT e.issue_id FROM generation_owner g JOIN executions e ON e.id = g.execution_id WHERE g.generation = m.objective_id)),
    CASE WHEN r.id IS NOT NULL THEN 'REVIEW'
         WHEN m.idempotency_key LIKE 'handoff-%' THEN 'HANDOFF' ELSE 'MAIL' END,
    m.objective_id, m.execution_attempt_id, m.from_username, m.from_turn_id, m.to_username, m.body, m.body_sha256,
    m.idempotency_key, m.created_at
  FROM messages m LEFT JOIN reviews r ON m.idempotency_key = 'review-' || r.id
  ORDER BY m.seq;

-- 6. reviews
-- The structured evidence of one review; its notice is the REVIEW message (renamed to reviews below).
-- Example {"id":"rev_1","generation":"obj_1","participant_id":"ptc_2","verdict":"APPROVED"}.
CREATE TABLE reviews_rebuilt (
  id             TEXT PRIMARY KEY, -- Public review key; example 'rev_1'.
  generation     TEXT NOT NULL, -- Generation reviewed; example 'obj_1'.
  participant_id TEXT NOT NULL REFERENCES execution_participants(id) ON DELETE RESTRICT, -- Reviewer participant; example 'ptc_2'.
  turn_id        TEXT NOT NULL REFERENCES execution_turns(id) ON DELETE RESTRICT, -- Turn that recorded the verdict; example 'trn_2'.
  message_seq    INTEGER NOT NULL REFERENCES messages(seq) ON DELETE RESTRICT, -- Notice message the assignee reads; example 42.
  verdict        TEXT NOT NULL, -- APPROVED or CHANGES_REQUESTED.
  summary        TEXT NOT NULL, -- Reviewer's findings; example 'Behavior is covered.'.
  verification   TEXT NOT NULL, -- What the reviewer ran, a JSON array of criterion results; example [{"id":"AC-01","status":"PASSED","evidence":"ran go test"}].
  created_at     TEXT NOT NULL, -- UTC RFC3339 time; example '2026-12-12T09:00:00Z'.
  CONSTRAINT uq_reviews_message_seq UNIQUE (message_seq),
  CONSTRAINT chk_reviews_verdict CHECK (verdict IN ('APPROVED', 'CHANGES_REQUESTED'))
);
INSERT INTO reviews_rebuilt(id, generation, participant_id, turn_id, message_seq, verdict, summary, verification, created_at)
  SELECT r.id, r.objective_id, r.participant_id, r.turn_id, m.seq, r.verdict, r.summary, r.verification, r.created_at
  FROM reviews r JOIN messages_rebuilt m ON m.idempotency_key = 'review-' || r.id ORDER BY m.seq;

-- 7. Swap.
DROP TABLE reviews;
DROP TABLE messages;
DROP TABLE objectives;
DROP TABLE generation_owner;
ALTER TABLE messages_rebuilt RENAME TO messages;
ALTER TABLE reviews_rebuilt RENAME TO reviews;

-- A sender's request key is used once per generation; serves WHERE generation = ? AND from_username = ? AND idempotency_key = ?.
CREATE UNIQUE INDEX uq_messages_generation_sender_key ON messages(generation, from_username, idempotency_key);
-- A Director request is stored once per issue, across generations; serves WHERE issue_id = ? AND idempotency_key = ?.
CREATE UNIQUE INDEX uq_messages_issue_human_key ON messages(issue_id, idempotency_key) WHERE from_username = 'human';
-- A generation's mail in order; serves WHERE generation = ? AND seq > ? ORDER BY seq.
CREATE INDEX idx_messages_generation_seq ON messages(generation, seq);
-- An issue conversation in order; serves WHERE issue_id = ? ORDER BY seq DESC LIMIT ?.
CREATE INDEX idx_messages_issue_id_seq ON messages(issue_id, seq);
-- Messages of one attempt; serves WHERE execution_attempt_id = ?.
CREATE INDEX idx_messages_execution_attempt_id ON messages(execution_attempt_id) WHERE execution_attempt_id IS NOT NULL;
-- A generation's reviews; serves WHERE generation = ?.
CREATE INDEX idx_reviews_generation ON reviews(generation);
