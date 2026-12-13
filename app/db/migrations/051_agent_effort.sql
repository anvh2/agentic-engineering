-- An agent's profile was stored twice: once in its columns and once, whole, in
-- the configuration JSON, of which only the reasoning effort was ever read back.
-- Two copies of one fact can drift, and a JSON document is for data with no
-- fixed shape. The effort becomes a column and the copy goes; the lists that
-- stay JSON (languages, assigned, assigned_groups) hold identifiers from the
-- engineering-knowledge manifest, which are not rows of this database.

CREATE TABLE agents_rebuilt (
  id              INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal relational key; example 1.
  uid             VARCHAR(64) NOT NULL, -- Stable public UUID; example '00000000-0000-4000-8000-000000000001'.
  status          TEXT NOT NULL DEFAULT 'ACTIVE', -- Registry lifecycle; example 'ACTIVE'.
  username        TEXT NOT NULL, -- Unique mention identifier; example 'emma'.
  name            TEXT NOT NULL, -- Display name; example 'Emma'.
  role            TEXT NOT NULL, -- Name of the role the agent works as, case-insensitively unique in roles; example 'Developer'.
  harness         TEXT NOT NULL, -- Native runner, CLAUDE or CODEX; example 'CLAUDE'.
  model           TEXT NOT NULL DEFAULT '', -- Native model override, or the sentinel 'Default'; example 'sonnet'.
  effort          TEXT NOT NULL DEFAULT '', -- Native reasoning effort identifier, as the harness spells it; empty keeps the native default; example 'high'.
  knowledge_root  TEXT NOT NULL DEFAULT '', -- Absolute knowledge source path; empty means unconfigured.
  languages       TEXT NOT NULL DEFAULT '[]', -- JSON language list; example ["go","typescript"], each value is a language identifier.
  assigned        TEXT NOT NULL DEFAULT '[]', -- JSON assigned document IDs; example ["standards.go.STANDARD.md"], each value is a stable knowledge entry ID.
  assigned_groups TEXT NOT NULL DEFAULT '[]', -- JSON assigned knowledge group IDs; example ["quality"], each value is a group of the manifest.
  updated_at      TEXT NOT NULL, -- UTC RFC3339 update time; example '2026-11-29T08:00:00Z'.
  CONSTRAINT uq_agents_uid UNIQUE (uid),
  CONSTRAINT uq_agents_username UNIQUE (username),
  CONSTRAINT chk_agents_status CHECK (status IN ('ACTIVE', 'INACTIVE')),
  CONSTRAINT chk_agents_harness CHECK (harness IN ('CLAUDE', 'CODEX')),
  CONSTRAINT chk_agents_languages CHECK (json_valid(languages)),
  CONSTRAINT chk_agents_assigned CHECK (json_valid(assigned)),
  CONSTRAINT chk_agents_assigned_groups CHECK (json_valid(assigned_groups))
);

INSERT INTO agents_rebuilt(id, uid, status, username, name, role, harness, model, effort, knowledge_root, languages, assigned, assigned_groups, updated_at)
  SELECT id, uid, status, username, name, role, harness, model,
         coalesce(CASE WHEN json_type(configuration, '$.effort') = 'text' THEN json_extract(configuration, '$.effort') END, ''),
         knowledge_root, languages, assigned, assigned_groups, updated_at
  FROM agents;

DROP TABLE agents;
ALTER TABLE agents_rebuilt RENAME TO agents;
