-- Collaboration and usage: one conversations table, one messages table and one
-- usage table.
--
-- A conversation is what messages belong to, whatever the scope: an issue
-- (ref_source ISSUE, ref_id the issue's uid), a team agent or a harness console
-- (AGENT with the agent's uid, HARNESS with CLAUDE or CODEX), the last two within
-- a project or outside any. A message carries its type: MAIL, HANDOFF and REVIEW
-- in an issue conversation; DIRECTOR, AGENT and SYSTEM in a chat. A review is
-- the REVIEW message with its verdict, summary and verification, not a row of
-- its own, and the state of a message's delivery to each recipient is a small
-- JSON list on the message, written and read with it.
--
-- The usage the harness reported is one table too: for an execution turn per
-- provider and model, or for one chat reply. Nothing is summed or dropped.

CREATE TABLE conversations (
  id         INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal relational key; example 1.
  ref_source TEXT NOT NULL, -- What the conversation is about: ISSUE, AGENT or HARNESS; example 'ISSUE'.
  ref_id     TEXT NOT NULL, -- Public key of the referenced entity: the issue's or agent's uid, or CLAUDE or CODEX for a harness; example '00000000-0000-4000-8000-000000000001'.
  project_id INTEGER REFERENCES projects(id) ON DELETE RESTRICT, -- Project a chat is scoped to; NULL outside any project and for an issue; example 1.
  state      TEXT NOT NULL DEFAULT '{}', -- Chat state; example {"repositoryDir":"/src/app","lastSession":{"sessionId":"s-1","commands":[]}}; lastSession is what the harness last reported.
  created_at TEXT NOT NULL, -- UTC RFC3339 creation time; example '2026-12-01T08:00:00Z'.
  updated_at TEXT NOT NULL, -- UTC RFC3339 last change; example '2026-12-01T08:05:00Z'.
  CONSTRAINT chk_conversations_ref_source CHECK (ref_source IN ('ISSUE', 'AGENT', 'HARNESS')),
  CONSTRAINT chk_conversations_harness CHECK (ref_source <> 'HARNESS' OR ref_id IN ('CLAUDE', 'CODEX')),
  CONSTRAINT chk_conversations_issue_scope CHECK (ref_source <> 'ISSUE' OR project_id IS NULL),
  CONSTRAINT chk_conversations_state CHECK (json_valid(state))
);

-- One conversation per issue, and one per agent or console in a project or outside any.
CREATE UNIQUE INDEX uq_conversations_scope ON conversations(ref_source, ref_id, ifnull(project_id, 0));

-- A reference names an entity that exists, and the entity stays while it is referenced.
CREATE TRIGGER trg_conversations_reference_exists BEFORE INSERT ON conversations
WHEN (NEW.ref_source = 'ISSUE' AND NOT EXISTS (SELECT 1 FROM issues WHERE uid = NEW.ref_id))
  OR (NEW.ref_source = 'AGENT' AND NOT EXISTS (SELECT 1 FROM agents WHERE uid = NEW.ref_id))
BEGIN
  SELECT RAISE(ABORT, 'conversation references an entity that does not exist');
END;

CREATE TRIGGER trg_issues_keep_conversation BEFORE DELETE ON issues
WHEN EXISTS (SELECT 1 FROM conversations WHERE ref_source = 'ISSUE' AND ref_id = OLD.uid)
BEGIN
  SELECT RAISE(ABORT, 'issue still has a conversation');
END;

CREATE TRIGGER trg_agents_keep_conversation BEFORE DELETE ON agents
WHEN EXISTS (SELECT 1 FROM conversations WHERE ref_source = 'AGENT' AND ref_id = OLD.uid)
BEGIN
  SELECT RAISE(ABORT, 'agent still has a conversation');
END;

INSERT INTO conversations(ref_source, ref_id, project_id, state, created_at, updated_at)
  SELECT 'ISSUE', i.uid, NULL, '{}', c.created_at, c.created_at
  FROM issue_conversations c JOIN issues i ON i.id = c.issue_id ORDER BY c.issue_id;

INSERT INTO conversations(ref_source, ref_id, project_id, state, created_at, updated_at)
  SELECT CASE WHEN c.agent_id IS NOT NULL THEN 'AGENT' ELSE 'HARNESS' END,
         CASE WHEN c.agent_id IS NOT NULL THEN a.uid ELSE c.harness END,
         c.project_id,
         json_object('repositoryDir', c.repository_dir, 'lastSession', json(c.last_session)),
         c.created_at, c.updated_at
  FROM chat_conversations c LEFT JOIN agents a ON a.id = c.agent_id ORDER BY c.id;

CREATE TABLE messages_rebuilt (
  seq                  INTEGER PRIMARY KEY AUTOINCREMENT, -- Global order and internal key; example 42.
  id                   TEXT, -- Opaque public key of a MAIL, HANDOFF or REVIEW message; NULL for a chat message; example 'msg_1'.
  conversation_id      INTEGER NOT NULL REFERENCES conversations(id) ON DELETE CASCADE, -- Conversation it belongs to, across attempts and generations; example 1.
  type                 TEXT NOT NULL, -- MAIL, HANDOFF (the assignee's request for review) or REVIEW (the notice of a review) in an issue; DIRECTOR, AGENT or SYSTEM in a chat; example 'MAIL'.
  generation           TEXT, -- Generation that sent a MAIL, HANDOFF or REVIEW message; NULL for a chat message; example 'obj_1'.
  execution_attempt_id INTEGER REFERENCES execution_attempts(id) ON DELETE RESTRICT, -- Attempt it was sent in; NULL for mail outside an attempt and for chat; example 3.
  from_username        TEXT NOT NULL, -- Sender; 'human' is the Director in an issue; the display name of the writer in a chat; example 'dev'.
  from_turn_id         TEXT REFERENCES execution_turns(id) ON DELETE RESTRICT, -- Turn that sent it; NULL for Director messages and chat; example 'trn_1'.
  to_username          TEXT NOT NULL DEFAULT '', -- Recipient, empty when addressed to nobody in particular; example 'reviewer'.
  body                 TEXT NOT NULL, -- Message text; empty when a chat run produced none; example 'Ready for review.'.
  body_sha256          TEXT, -- SHA-256 of the body of an issue message, compared when its key is repeated.
  idempotency_key      TEXT, -- Sender's request key of an issue message; a repeat returns the stored message; example 'handoff-trn_1'.
  verdict              TEXT, -- APPROVED or CHANGES_REQUESTED of a REVIEW message; NULL otherwise; example 'APPROVED'.
  summary              TEXT, -- What a review found; NULL unless REVIEW; example 'Two defects'.
  verification         TEXT, -- How the reviewer checked it; NULL unless REVIEW; example 'go test ./...'.
  blocks               TEXT NOT NULL DEFAULT '[]', -- Reply parts of a chat message; example [{"kind":"tool","id":"t1","label":"git diff","status":"completed","output":""}]; kind is text or tool.
  error                TEXT NOT NULL DEFAULT '', -- Why a chat reply did not finish; empty when it did; example 'prompt cancelled or timed out'.
  deliveries           TEXT NOT NULL DEFAULT '[]', -- Delivery of a Director message to each recipient; example [{"recipient":"dev","status":"DELIVERED","turnId":"trn_1","error":""}]; status is QUEUED, DELIVERED or FAILED.
  created_at           TEXT NOT NULL, -- UTC RFC3339 time; example '2026-12-12T09:00:00Z'.
  CONSTRAINT uq_messages_id UNIQUE (id),
  CONSTRAINT chk_messages_type CHECK (type IN ('MAIL', 'HANDOFF', 'REVIEW', 'DIRECTOR', 'AGENT', 'SYSTEM')),
  CONSTRAINT chk_messages_issue_fields CHECK (type NOT IN ('MAIL', 'HANDOFF', 'REVIEW')
    OR (id IS NOT NULL AND generation IS NOT NULL AND body_sha256 IS NOT NULL AND idempotency_key IS NOT NULL)),
  CONSTRAINT chk_messages_chat_fields CHECK (type IN ('MAIL', 'HANDOFF', 'REVIEW')
    OR (id IS NULL AND generation IS NULL AND execution_attempt_id IS NULL AND from_turn_id IS NULL AND idempotency_key IS NULL AND deliveries = '[]')),
  CONSTRAINT chk_messages_review CHECK ((type = 'REVIEW') = (verdict IS NOT NULL)
    AND (type = 'REVIEW') = (summary IS NOT NULL) AND (type = 'REVIEW') = (verification IS NOT NULL)
    AND (verdict IS NULL OR verdict IN ('APPROVED', 'CHANGES_REQUESTED'))),
  CONSTRAINT chk_messages_json CHECK (json_valid(blocks) AND json_valid(deliveries))
);

INSERT INTO messages_rebuilt(seq, id, conversation_id, type, generation, execution_attempt_id, from_username, from_turn_id,
    to_username, body, body_sha256, idempotency_key, verdict, summary, verification, deliveries, created_at)
  SELECT m.seq, m.id, c.id, m.kind, m.generation, m.execution_attempt_id, m.from_username, m.from_turn_id,
    m.to_username, m.body, m.body_sha256, m.idempotency_key, r.verdict, r.summary, r.verification,
    (SELECT json_group_array(json(delivery)) FROM (
       SELECT json_object('recipient', d.recipient_username, 'status', d.status, 'turnId', d.turn_id, 'error', d.error) AS delivery
       FROM message_deliveries d WHERE d.message_seq = m.seq ORDER BY d.id)),
    m.created_at
  FROM messages m
  JOIN issues i ON i.id = m.issue_id
  JOIN conversations c ON c.ref_source = 'ISSUE' AND c.ref_id = i.uid
  LEFT JOIN reviews r ON r.message_seq = m.seq
  ORDER BY m.seq;

-- Chat messages follow the issue messages in the order they were written.
INSERT INTO messages_rebuilt(seq, conversation_id, type, from_username, body, blocks, error, created_at)
  SELECT (SELECT coalesce(max(seq), 0) FROM messages) + (SELECT count(*) FROM chat_messages x WHERE x.id <= cm.id),
    c.id, cm.role, cm.author, cm.body, cm.blocks, cm.error, cm.created_at
  FROM chat_messages cm
  JOIN chat_conversations cc ON cc.id = cm.conversation_id
  LEFT JOIN agents a ON a.id = cc.agent_id
  JOIN conversations c ON c.ref_source = CASE WHEN cc.agent_id IS NOT NULL THEN 'AGENT' ELSE 'HARNESS' END
    AND c.ref_id = CASE WHEN cc.agent_id IS NOT NULL THEN a.uid ELSE cc.harness END
    AND ifnull(c.project_id, 0) = ifnull(cc.project_id, 0)
  ORDER BY cm.id;

CREATE TABLE migration_guard (
  lost_conversations INTEGER NOT NULL CHECK (lost_conversations = 0),
  lost_messages      INTEGER NOT NULL CHECK (lost_messages = 0),
  lost_reviews       INTEGER NOT NULL CHECK (lost_reviews = 0),
  lost_deliveries    INTEGER NOT NULL CHECK (lost_deliveries = 0)
);
INSERT INTO migration_guard SELECT
  (SELECT count(*) FROM issue_conversations) + (SELECT count(*) FROM chat_conversations) - (SELECT count(*) FROM conversations),
  (SELECT count(*) FROM messages) + (SELECT count(*) FROM chat_messages) - (SELECT count(*) FROM messages_rebuilt),
  (SELECT count(*) FROM reviews) - (SELECT count(*) FROM messages_rebuilt WHERE type = 'REVIEW'),
  (SELECT count(*) FROM message_deliveries) - (SELECT coalesce(sum(json_array_length(deliveries)), 0) FROM messages_rebuilt);
DROP TABLE migration_guard;

DROP TABLE reviews;
DROP TABLE message_deliveries;
DROP TABLE messages;
DROP TABLE issue_conversations;
ALTER TABLE messages_rebuilt RENAME TO messages;

-- Both issue mail, by generation, and a conversation, by its own order, are read by sequence.
CREATE UNIQUE INDEX uq_messages_generation_sender_key ON messages(generation, from_username, idempotency_key) WHERE generation IS NOT NULL;
CREATE UNIQUE INDEX uq_messages_conversation_human_key ON messages(conversation_id, idempotency_key) WHERE from_username = 'human';
CREATE INDEX idx_messages_generation_seq ON messages(generation, seq) WHERE generation IS NOT NULL;
CREATE INDEX idx_messages_conversation_id_seq ON messages(conversation_id, seq);
CREATE INDEX idx_messages_execution_attempt_id ON messages(execution_attempt_id) WHERE execution_attempt_id IS NOT NULL;
-- A review is found by the key of its notice.
CREATE INDEX idx_messages_review_key ON messages(idempotency_key) WHERE type = 'REVIEW';

-- A message is of the kind its conversation is.
CREATE TRIGGER trg_messages_match_conversation BEFORE INSERT ON messages
WHEN ((SELECT ref_source FROM conversations WHERE id = NEW.conversation_id) = 'ISSUE') <> (NEW.type IN ('MAIL', 'HANDOFF', 'REVIEW'))
BEGIN
  SELECT RAISE(ABORT, 'message type does not match the conversation');
END;

CREATE TABLE usage (
  id                    INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal relational key; example 1.
  turn_id               TEXT REFERENCES execution_turns(id) ON DELETE RESTRICT, -- Execution turn the usage was reported for; NULL for a chat reply; example 'trn_1'.
  message_seq           INTEGER REFERENCES messages(seq) ON DELETE CASCADE, -- Chat reply the usage was reported for; NULL for an execution turn; example 7.
  provider              TEXT NOT NULL, -- Harness that answered, CLAUDE or CODEX; example 'CLAUDE'.
  model                 TEXT NOT NULL DEFAULT '', -- Model the figures are for; empty for a chat reply; example 'sonnet'.
  uncached_input        INTEGER, -- Input tokens that were not served from the cache; NULL when not reported, never zero; example 1200.
  cache_read            INTEGER, -- Cache read tokens; NULL when not reported; example 900.
  cache_write           INTEGER, -- Cache write tokens; NULL when not reported; example 0.
  output                INTEGER, -- Output tokens; NULL when not reported; example 80.
  reasoning             INTEGER, -- Reasoning tokens when reported apart from output; NULL otherwise; example 40.
  cost_usd_estimate     REAL, -- Cost in USD of this record; NULL when it cannot be derived, which is not a cost of zero; example 0.0031.
  cost_kind             TEXT NOT NULL DEFAULT 'UNKNOWN', -- PROVIDER_API_EQUIVALENT_ESTIMATE, HARNESS_REPORTED or UNKNOWN; example 'UNKNOWN'.
  normalization_version INTEGER NOT NULL DEFAULT 0, -- Version of the rules that normalized the figures; 0 when they were stored as reported; example 2.
  raw                   TEXT NOT NULL DEFAULT '{}', -- The harness's own usage object; example {"input_tokens":1200}.
  cumulative            TEXT NOT NULL DEFAULT '', -- The session's cumulative figures this record was derived from, as JSON; empty when none; example {"costUsd":0.0123}.
  peak_context          INTEGER, -- Largest uncached input + cache read + cache write of one request; NULL when unknown; example 65410.
  coverage              TEXT NOT NULL DEFAULT 'COMPLETE', -- COMPLETE or PARTIAL when the harness did not report every request; example 'COMPLETE'.
  created_at            TEXT NOT NULL, -- UTC RFC3339 time; example '2026-12-12T09:00:00Z'.
  CONSTRAINT chk_usage_subject CHECK ((turn_id IS NULL) <> (message_seq IS NULL)),
  CONSTRAINT chk_usage_counts CHECK (
    (uncached_input IS NULL OR uncached_input >= 0) AND (cache_read IS NULL OR cache_read >= 0) AND
    (cache_write IS NULL OR cache_write >= 0) AND (output IS NULL OR output >= 0) AND (reasoning IS NULL OR reasoning >= 0)),
  CONSTRAINT chk_usage_cost CHECK (cost_usd_estimate IS NULL OR cost_usd_estimate >= 0),
  CONSTRAINT chk_usage_peak_context CHECK (peak_context IS NULL OR peak_context >= 0),
  CONSTRAINT chk_usage_coverage CHECK (coverage IN ('COMPLETE', 'PARTIAL'))
);

-- One record per turn, provider and model; one per chat reply.
CREATE UNIQUE INDEX uq_usage_turn ON usage(turn_id, provider, model) WHERE turn_id IS NOT NULL;
CREATE UNIQUE INDEX uq_usage_message ON usage(message_seq) WHERE message_seq IS NOT NULL;

INSERT INTO usage(turn_id, provider, model, uncached_input, cache_read, cache_write, output, reasoning, cost_usd_estimate,
    cost_kind, normalization_version, raw, cumulative, peak_context, coverage, created_at)
  SELECT turn_id, provider, model, uncached_input, cache_read, cache_write, output, reasoning, cost_usd_estimate,
    cost_kind, normalization_version, raw, cumulative, peak_context, coverage, created_at
  FROM usage_records ORDER BY id;

-- A chat reply's figures take the same columns; its session cost is the cumulative figure.
INSERT INTO usage(message_seq, provider, model, uncached_input, cache_read, cache_write, output, cost_usd_estimate,
    cost_kind, cumulative, created_at)
  SELECT (SELECT coalesce(max(seq), 0) FROM messages WHERE id IS NOT NULL) + (SELECT count(*) FROM chat_messages x WHERE x.id <= u.message_id),
    u.provider, '', u.input_tokens, u.cache_read, u.cache_write, u.output_tokens, u.cost_usd_estimate,
    CASE WHEN u.cost_usd_estimate IS NULL THEN 'UNKNOWN' ELSE 'HARNESS_REPORTED' END,
    CASE WHEN u.cost_cumulative IS NULL THEN '' ELSE json_object('costUsd', u.cost_cumulative) END,
    u.created_at
  FROM chat_usage u ORDER BY u.message_id;

CREATE TABLE migration_guard (
  lost_usage INTEGER NOT NULL CHECK (lost_usage = 0)
);
INSERT INTO migration_guard SELECT
  (SELECT count(*) FROM usage_records) + (SELECT count(*) FROM chat_usage) - (SELECT count(*) FROM usage);
DROP TABLE migration_guard;

DROP TABLE chat_usage;
DROP TABLE chat_messages;
DROP TABLE chat_conversations;
DROP TABLE usage_records;
