-- The native harness is the enum CLAUDE or CODEX in the database, the API and
-- the logic; only the UI writes Claude or Codex (DB-20). Execution participants
-- and turn usage already stored it that way, so the application converted the
-- agent's profile value at every use. This migration makes the stored values the
-- same: agents, the harness consoles of Chat, Chat usage and the harness
-- executable settings, and the copies of an agent's profile that an execution
-- keeps in its checkpoint and context snapshots.

-- 1. Agents and the profile copies that name the harness.
UPDATE agents SET harness = upper(harness) WHERE harness IN ('Claude', 'Codex');
UPDATE agents SET configuration = replace(replace(configuration, '"harness":"Claude"', '"harness":"CLAUDE"'), '"harness":"Codex"', '"harness":"CODEX"')
  WHERE configuration LIKE '%"harness":"Claude"%' OR configuration LIKE '%"harness":"Codex"%';
UPDATE executions SET checkpoint = replace(replace(checkpoint, '"harness":"Claude"', '"harness":"CLAUDE"'), '"harness":"Codex"', '"harness":"CODEX"')
  WHERE checkpoint LIKE '%"harness":"Claude"%' OR checkpoint LIKE '%"harness":"Codex"%';
UPDATE executions SET context_snapshots = replace(replace(context_snapshots, '"harness":"Claude"', '"harness":"CLAUDE"'), '"harness":"Codex"', '"harness":"CODEX"')
  WHERE context_snapshots LIKE '%"harness":"Claude"%' OR context_snapshots LIKE '%"harness":"Codex"%';
UPDATE execution_turns SET launch = replace(replace(launch, '"harness":"Claude"', '"harness":"CLAUDE"'), '"harness":"Codex"', '"harness":"CODEX"')
  WHERE launch LIKE '%"harness":"Claude"%' OR launch LIKE '%"harness":"Codex"%';

-- 2. Director-selected native CLI executables.
-- Example {"harness":"CLAUDE","executable_path":"/opt/homebrew/bin/claude"}.
CREATE TABLE harness_settings_rebuilt (
  harness TEXT PRIMARY KEY NOT NULL, -- Native harness, CLAUDE or CODEX; example 'CODEX'.
  executable_path TEXT NOT NULL, -- Absolute or '~/' path; empty string means automatic discovery, example '/opt/homebrew/bin/codex'.
  CONSTRAINT chk_harness_settings_harness CHECK(harness IN ('CLAUDE', 'CODEX'))
);
INSERT INTO harness_settings_rebuilt(harness, executable_path) SELECT upper(harness), executable_path FROM harness_settings;
DROP TABLE harness_settings;
ALTER TABLE harness_settings_rebuilt RENAME TO harness_settings;

-- 3. Chat conversations.
-- Chat page conversations, for a Team agent or a native harness console.
-- Example {"id":1,"agent_id":1,"harness":null,"project_id":"project-1"}.
CREATE TABLE chat_conversations_rebuilt (
  id             INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal conversation key; example 1.
  agent_id       INTEGER, -- Team agent key; NULL for a harness console, otherwise example 1.
  harness        TEXT, -- Harness console, CLAUDE or CODEX; NULL for an agent conversation, otherwise example 'CODEX'.
  project_id     TEXT, -- Project scope; NULL outside any project, otherwise example 'project-1'.
  repository_dir TEXT NOT NULL DEFAULT '', -- Chosen working directory; empty keeps the default, example '/src/app'.
  last_session   TEXT NOT NULL DEFAULT '{}', -- Harness-reported session; example {"sessionId":"s-1","commands":[]}; sessionId is the native id and commands the slash commands it offers.
  created_at     TEXT NOT NULL, -- UTC RFC3339 creation time; example '2026-12-01T08:00:00Z'.
  updated_at     TEXT NOT NULL, -- UTC RFC3339 last change; example '2026-12-01T08:05:00Z'.
  CONSTRAINT chk_chat_conversations_participant CHECK ((agent_id IS NULL) <> (harness IS NULL)),
  CONSTRAINT chk_chat_conversations_harness CHECK (harness IS NULL OR harness IN ('CLAUDE', 'CODEX')),
  CONSTRAINT chk_chat_conversations_last_session CHECK (json_valid(last_session)),
  CONSTRAINT fk_chat_conversations_agent_id FOREIGN KEY (agent_id) REFERENCES agents(id) ON DELETE RESTRICT,
  CONSTRAINT fk_chat_conversations_project_id FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE RESTRICT
);
INSERT INTO chat_conversations_rebuilt(id, agent_id, harness, project_id, repository_dir, last_session, created_at, updated_at)
  SELECT id, agent_id, upper(harness), project_id, repository_dir, last_session, created_at, updated_at FROM chat_conversations ORDER BY id;

-- 4. Chat usage.
-- What the harness reported for one Director Chat reply; one row per reply, unknown is NULL, never zero.
-- Example {"message_id":7,"provider":"CLAUDE","source":"ACP","input_tokens":1200,"output_tokens":80}.
CREATE TABLE chat_usage_rebuilt (
  message_id        INTEGER PRIMARY KEY, -- The AGENT reply this usage belongs to; one row per reply, example 7.
  provider          TEXT NOT NULL, -- Harness that answered, CLAUDE or CODEX; example 'CLAUDE'.
  source            TEXT NOT NULL, -- Where the figures come from; 'ACP' for the prompt response, 'NATIVE_CLI' for the legacy process.
  input_tokens      INTEGER, -- Input tokens as the harness reported them (cache counts are separate fields only when it reports them); NULL when not reported, example 1200.
  cache_read        INTEGER, -- Cache read tokens; NULL when not reported, example 900.
  cache_write       INTEGER, -- Cache write tokens; NULL when not reported, example 0.
  output_tokens     INTEGER, -- Output tokens; NULL when not reported, example 80.
  cost_cumulative   REAL, -- The harness's cumulative session cost in USD at this reply; NULL when not reported, example 0.0123.
  cost_usd_estimate REAL, -- This reply's share of that cost, the difference to the previous reply of the same live session; NULL when it cannot be derived, example 0.0031.
  created_at        TEXT NOT NULL, -- UTC RFC3339 time; example '2026-12-12T09:00:00Z'.
  CONSTRAINT chk_chat_usage_provider CHECK (provider IN ('CLAUDE', 'CODEX')),
  CONSTRAINT chk_chat_usage_source CHECK (source IN ('ACP', 'NATIVE_CLI')),
  CONSTRAINT chk_chat_usage_counts CHECK (
    (input_tokens IS NULL OR input_tokens >= 0) AND (cache_read IS NULL OR cache_read >= 0) AND
    (cache_write IS NULL OR cache_write >= 0) AND (output_tokens IS NULL OR output_tokens >= 0)),
  CONSTRAINT chk_chat_usage_costs CHECK (
    (cost_cumulative IS NULL OR cost_cumulative >= 0) AND (cost_usd_estimate IS NULL OR cost_usd_estimate >= 0)),
  CONSTRAINT fk_chat_usage_message_id FOREIGN KEY (message_id) REFERENCES chat_messages(id) ON DELETE CASCADE
);
INSERT INTO chat_usage_rebuilt(message_id, provider, source, input_tokens, cache_read, cache_write, output_tokens,
    cost_cumulative, cost_usd_estimate, created_at)
  SELECT message_id, upper(provider), source, input_tokens, cache_read, cache_write, output_tokens,
    cost_cumulative, cost_usd_estimate, created_at FROM chat_usage ORDER BY message_id;

-- 5. Swap. Chat messages keep their references by name.
DROP TABLE chat_usage;
DROP TABLE chat_conversations;
ALTER TABLE chat_conversations_rebuilt RENAME TO chat_conversations;
ALTER TABLE chat_usage_rebuilt RENAME TO chat_usage;
-- One conversation per participant and project; serves WHERE ifnull(agent_id, 0) = ? AND ifnull(harness, '') = ? AND ifnull(project_id, '') = ?.
CREATE UNIQUE INDEX uq_chat_conversations_scope
  ON chat_conversations(ifnull(agent_id, 0), ifnull(harness, ''), ifnull(project_id, ''));
