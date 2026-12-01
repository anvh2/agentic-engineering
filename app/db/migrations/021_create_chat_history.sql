-- Chat page conversations, for a Team agent or a native harness console.
-- Example {"id":1,"agent_id":1,"harness":null,"project_id":"project-1"}.
CREATE TABLE chat_conversations (
  id             INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal conversation key; example 1.
  agent_id       INTEGER, -- Team agent key; NULL for a harness console, otherwise example 1.
  harness        TEXT, -- Harness console name; NULL for an agent conversation, otherwise example 'Codex'.
  project_id     TEXT, -- Project scope; NULL outside any project, otherwise example 'project-1'.
  repository_dir TEXT NOT NULL DEFAULT '', -- Chosen working directory; empty keeps the default, example '/src/app'.
  last_session   TEXT NOT NULL DEFAULT '{}', -- Harness-reported session; example {"sessionId":"s-1","commands":[]}; sessionId is the native id and commands the slash commands it offers.
  created_at     TEXT NOT NULL, -- UTC RFC3339 creation time; example '2026-12-01T08:00:00Z'.
  updated_at     TEXT NOT NULL, -- UTC RFC3339 last change; example '2026-12-01T08:05:00Z'.
  CONSTRAINT chk_chat_conversations_participant CHECK ((agent_id IS NULL) <> (harness IS NULL)),
  CONSTRAINT chk_chat_conversations_harness CHECK (harness IS NULL OR harness IN ('Claude', 'Codex')),
  CONSTRAINT chk_chat_conversations_last_session CHECK (json_valid(last_session)),
  CONSTRAINT fk_chat_conversations_agent_id FOREIGN KEY (agent_id) REFERENCES agents(id) ON DELETE RESTRICT,
  CONSTRAINT fk_chat_conversations_project_id FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE RESTRICT
);
-- One conversation per participant and project; used WHERE ifnull(agent_id,0) = ? AND ifnull(harness,'') = ? AND ifnull(project_id,'') = ?.
CREATE UNIQUE INDEX uq_chat_conversations_scope
  ON chat_conversations(ifnull(agent_id, 0), ifnull(harness, ''), ifnull(project_id, ''));

-- Ordered conversation entries. Example {"conversation_id":1,"seq":1,"role":"DIRECTOR","body":"What changed?"}.
CREATE TABLE chat_messages (
  id              INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal message key; example 1.
  conversation_id INTEGER NOT NULL, -- Parent conversation; example 1.
  seq             INTEGER NOT NULL, -- One-based order within the conversation; example 1.
  role            TEXT NOT NULL, -- Writer; example 'AGENT'.
  author          TEXT NOT NULL, -- Display name; example 'Emma'.
  body            TEXT NOT NULL, -- Message text; empty when a run produced none, example 'Two files changed.'.
  blocks          TEXT NOT NULL DEFAULT '[]', -- Reply parts; example [{"kind":"tool","id":"t1","label":"git diff","status":"completed","output":""}]; kind is text or tool.
  error           TEXT NOT NULL DEFAULT '', -- Why a reply did not finish; empty when it did, example 'prompt cancelled or timed out'.
  created_at      TEXT NOT NULL, -- UTC RFC3339 time; example '2026-12-01T08:00:00Z'.
  CONSTRAINT uq_chat_messages_conversation_id_seq UNIQUE (conversation_id, seq),
  CONSTRAINT chk_chat_messages_seq CHECK (seq >= 1),
  CONSTRAINT chk_chat_messages_role CHECK (role IN ('DIRECTOR', 'AGENT', 'SYSTEM')),
  CONSTRAINT chk_chat_messages_blocks CHECK (json_valid(blocks)),
  CONSTRAINT fk_chat_messages_conversation_id FOREIGN KEY (conversation_id) REFERENCES chat_conversations(id) ON DELETE CASCADE
);

-- View choices that must survive a restart. Example {"name":"SELECTED_PROJECT","value":"project-1"}.
CREATE TABLE desktop_preferences (
  name  TEXT PRIMARY KEY NOT NULL, -- Preference name; example 'SELECTED_PROJECT'.
  value TEXT NOT NULL, -- Preference value; example 'project-1', or 'all' for every project.
  CONSTRAINT chk_desktop_preferences_name CHECK (name IN ('SELECTED_PROJECT'))
);
