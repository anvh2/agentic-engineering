-- migrate: foreign-keys-off
-- Forward-only conformance of the coordination tables (DB-19, DB-20).
-- * Enum values become UPPER_SNAKE_CASE in the database. Existing rows are
--   converted, so no history is lost.
-- * `handle` becomes `username` everywhere it names an agent (participants,
--   tasks.owner_username, messages.from_username and to_username).
-- The CHECK constraints change, which SQLite only allows by rebuilding the
-- table, so each table is rebuilt with the documented procedure: foreign keys
-- off, create, copy, drop, rename, then a foreign key check before commit (the
-- migrator runs it). Primary keys, public IDs and every other column are kept.

-- Table purpose: one work objective of an execution. Example {"id":"o1","status":"ACTIVE"}.
CREATE TABLE objectives_next (
  id                  TEXT PRIMARY KEY, -- Public objective ID; example 'obj_ab12'.
  project_id          TEXT NOT NULL REFERENCES projects(id), -- Owning project; example 'p1'.
  title               TEXT NOT NULL, -- Short title; example 'Implement health monitoring'.
  description         TEXT NOT NULL DEFAULT '', -- Free text; example 'Add GET /health'.
  acceptance_criteria TEXT NOT NULL DEFAULT '', -- One criterion per line; example 'AC-01: ...'.
  status              TEXT NOT NULL, -- Lifecycle; example 'ACTIVE'.
  wake_budget         INTEGER NOT NULL, -- Maximum wake turns; 0 disables wakes, example 20.
  wakes_used          INTEGER NOT NULL DEFAULT 0, -- Wake turns taken so far; example 3.
  created_at          TEXT NOT NULL, -- UTC RFC3339; example '2026-12-02T08:00:00Z'.
  updated_at          TEXT NOT NULL, -- UTC RFC3339; example '2026-12-02T08:05:00Z'.
  CONSTRAINT chk_objectives_status CHECK (status IN ('ACTIVE', 'DONE', 'CANCELLED')),
  CONSTRAINT chk_objectives_wake_budget CHECK (wake_budget >= 0)
);
INSERT INTO objectives_next SELECT id, project_id, title, description, acceptance_criteria, UPPER(status), wake_budget, wakes_used, created_at, updated_at FROM objectives;
DROP TABLE objectives;
ALTER TABLE objectives_next RENAME TO objectives;

-- Table purpose: an agent in a role on one objective. Example {"id":"p1","username":"m1-claude-dev","agent":"CLAUDE","duty":"ASSIGNEE"}.
CREATE TABLE participants_next (
  id           TEXT PRIMARY KEY, -- Public participant ID; example 'par_ab12'.
  objective_id TEXT NOT NULL REFERENCES objectives(id), -- Objective; example 'obj_ab12'.
  username     TEXT NOT NULL, -- Mention name, unique per objective; example 'm1-claude-dev'.
  agent        TEXT NOT NULL, -- Native harness; example 'CLAUDE'.
  role         TEXT NOT NULL, -- Team role label; example 'Developer'.
  workdir      TEXT NOT NULL, -- Absolute working directory; example '/Users/me/repo/.worktrees/x'.
  read_seq     INTEGER NOT NULL DEFAULT 0, -- Highest message seq returned by read_messages (fetched, not acted upon); example 12.
  notified_seq INTEGER NOT NULL DEFAULT 0, -- Highest message seq covered by a wake notice; example 12.
  created_at   TEXT NOT NULL, -- UTC RFC3339.
  agent_id     TEXT NOT NULL DEFAULT '', -- Stable Team agent identity; example '00000000-0000-4000-8000-000000000001'.
  agent_name   TEXT NOT NULL DEFAULT '', -- Display name at launch; example 'Claude Developer'.
  model        TEXT NOT NULL DEFAULT '', -- Native model override; example 'sonnet'.
  knowledge_root TEXT NOT NULL DEFAULT '', -- Absolute knowledge checkout; empty means none.
  languages    TEXT NOT NULL DEFAULT '[]', -- JSON array of language identifiers; example ["go","typescript"].
  assigned     TEXT NOT NULL DEFAULT '[]', -- JSON array of knowledge entry IDs; example ["standards.go.STANDARD.md"].
  duty         TEXT NOT NULL DEFAULT '', -- Objective duty, empty when none; example 'ASSIGNEE'.
  CONSTRAINT uq_participants_objective_id_username UNIQUE (objective_id, username),
  CONSTRAINT chk_participants_agent CHECK (agent IN ('CLAUDE', 'CODEX')),
  CONSTRAINT chk_participants_duty CHECK (duty IN ('', 'ASSIGNEE', 'REVIEWER'))
);
INSERT INTO participants_next SELECT id, objective_id, handle, UPPER(agent), role, workdir, read_seq, notified_seq, created_at, agent_id, agent_name, model, knowledge_root, languages, assigned, UPPER(duty) FROM participants;
DROP TABLE participants;
ALTER TABLE participants_next RENAME TO participants;

-- Table purpose: one native session of a participant. Example {"id":"s1","state":"ACTIVE"}.
CREATE TABLE sessions_next (
  id                TEXT PRIMARY KEY, -- Public session ID; example 'ses_ab12'.
  participant_id    TEXT NOT NULL REFERENCES participants(id), -- Participant; example 'par_ab12'.
  native_session_id TEXT NOT NULL DEFAULT '', -- Provider session ID; example 'b2c1...'.
  binary_path       TEXT NOT NULL DEFAULT '', -- Executable used; example '/usr/local/bin/claude'.
  binary_version    TEXT NOT NULL DEFAULT '', -- Executable version; example '2.1.59'.
  workdir           TEXT NOT NULL, -- Working directory; example '/Users/me/repo/.worktrees/x'.
  context_text      TEXT NOT NULL DEFAULT '', -- Exact bootstrap injected at creation.
  context_digest    TEXT NOT NULL DEFAULT '', -- Hex SHA-256 of context_text.
  state             TEXT NOT NULL, -- Lifecycle; example 'ACTIVE'.
  created_at        TEXT NOT NULL, -- UTC RFC3339.
  closed_at         TEXT, -- UTC RFC3339; NULL while the session is active.
  CONSTRAINT chk_sessions_state CHECK (state IN ('ACTIVE', 'CLOSED', 'FAILED'))
);
INSERT INTO sessions_next SELECT id, participant_id, native_session_id, binary_path, binary_version, workdir, context_text, context_digest, UPPER(state), created_at, closed_at FROM sessions;
DROP TABLE sessions;
ALTER TABLE sessions_next RENAME TO sessions;
-- Index purpose: at most one active session per participant. Example predicate: WHERE participant_id = 'par_ab12' AND state = 'ACTIVE'.
CREATE UNIQUE INDEX uq_sessions_participant_id_active ON sessions(participant_id) WHERE state = 'ACTIVE';

-- Table purpose: one native process per turn. Example {"id":"t1","trigger":"START","state":"SUCCEEDED"}.
CREATE TABLE turns_next (
  id            TEXT PRIMARY KEY, -- Public turn ID; example 'trn_ab12'.
  session_id    TEXT NOT NULL REFERENCES sessions(id), -- Session; example 'ses_ab12'.
  seq           INTEGER NOT NULL, -- Turn number within the session; example 1.
  trigger       TEXT NOT NULL, -- Why the turn started; example 'START'.
  prompt        TEXT NOT NULL, -- Prompt text.
  state         TEXT NOT NULL, -- Lifecycle; example 'RUNNING'.
  exit_code     INTEGER, -- Native exit code; NULL until the process ends.
  tool_failures INTEGER NOT NULL DEFAULT 0, -- Failed calls to the app's own MCP tools; example 0.
  native_error  TEXT NOT NULL DEFAULT '', -- Provider error text; empty when none.
  final_text    TEXT NOT NULL DEFAULT '', -- Provider final text.
  log_path      TEXT NOT NULL DEFAULT '', -- Raw native stream, mode 0600, outside the database.
  log_sha256    TEXT NOT NULL DEFAULT '', -- Hex SHA-256 of the log.
  started_at    TEXT NOT NULL, -- UTC RFC3339.
  ended_at      TEXT, -- UTC RFC3339; NULL while running.
  CONSTRAINT uq_turns_session_id_seq UNIQUE (session_id, seq),
  CONSTRAINT chk_turns_trigger CHECK (trigger IN ('START', 'WAKE', 'HUMAN')),
  CONSTRAINT chk_turns_state CHECK (state IN ('RUNNING', 'SUCCEEDED', 'FAILED', 'INTERRUPTED'))
);
INSERT INTO turns_next SELECT id, session_id, seq, UPPER(trigger), prompt, UPPER(state), exit_code, tool_failures, native_error, final_text, log_path, log_sha256, started_at, ended_at FROM turns;
DROP TABLE turns;
ALTER TABLE turns_next RENAME TO turns;
-- Index purpose: at most one running turn per session (single flight). Example predicate: WHERE session_id = 'ses_ab12' AND state = 'RUNNING'.
CREATE UNIQUE INDEX uq_turns_session_id_running ON turns(session_id) WHERE state = 'RUNNING';

-- Table purpose: a unit of owned work in an objective. Example {"id":"tsk_1","status":"SUBMITTED","owner_username":"m1-claude-dev"}.
CREATE TABLE tasks_next (
  id             TEXT PRIMARY KEY, -- Public task ID.
  objective_id   TEXT NOT NULL REFERENCES objectives(id), -- Objective.
  title          TEXT NOT NULL, -- Short title.
  description    TEXT NOT NULL DEFAULT '', -- Free text.
  status         TEXT NOT NULL, -- Lifecycle; example 'IN_PROGRESS'.
  owner_username TEXT NOT NULL DEFAULT '', -- Owning participant; empty when unowned, example 'm1-claude-dev'.
  summary        TEXT NOT NULL DEFAULT '', -- Evidence summary from the owner.
  revision       INTEGER NOT NULL DEFAULT 1, -- Compare-and-swap token; example 4.
  created_at     TEXT NOT NULL, -- UTC RFC3339.
  updated_at     TEXT NOT NULL, -- UTC RFC3339.
  CONSTRAINT chk_tasks_status CHECK (status IN ('OPEN', 'IN_PROGRESS', 'BLOCKED', 'SUBMITTED', 'ACCEPTED', 'REJECTED'))
);
INSERT INTO tasks_next SELECT id, objective_id, title, description, UPPER(status), owner_handle, summary, revision, created_at, updated_at FROM tasks;
DROP TABLE tasks;
ALTER TABLE tasks_next RENAME TO tasks;
-- Index purpose: list the tasks of one objective. Example predicate: WHERE objective_id = 'obj_ab12'.
CREATE INDEX idx_tasks_objective_id ON tasks(objective_id);

-- Table purpose: an independent reviewer's recorded verdict. Example {"id":"rev_1","verdict":"APPROVED"}.
CREATE TABLE reviews_next (
  id             TEXT PRIMARY KEY, -- Public review ID.
  objective_id   TEXT NOT NULL REFERENCES objectives(id), -- Objective.
  participant_id TEXT NOT NULL REFERENCES participants(id), -- Reviewer participant.
  turn_id        TEXT NOT NULL REFERENCES turns(id), -- Turn that recorded the verdict.
  verdict        TEXT NOT NULL, -- Conclusion; example 'CHANGES_REQUESTED'.
  summary        TEXT NOT NULL, -- Findings.
  verification   TEXT NOT NULL, -- JSON array of criterion results; example [{"id":"AC-01","status":"PASSED","evidence":"ran go test"}].
  created_at     TEXT NOT NULL, -- UTC RFC3339.
  CONSTRAINT chk_reviews_verdict CHECK (verdict IN ('APPROVED', 'CHANGES_REQUESTED'))
);
INSERT INTO reviews_next SELECT id, objective_id, participant_id, turn_id, UPPER(verdict), summary, verification, created_at FROM reviews;
DROP TABLE reviews;
ALTER TABLE reviews_next RENAME TO reviews;
-- Index purpose: list the reviews of one objective. Example predicate: WHERE objective_id = 'obj_ab12'.
CREATE INDEX idx_reviews_objective_id ON reviews(objective_id);

-- Messages keep their rows; only the participant-name columns change.
-- Column meaning: sender username, or 'human' for the Director and 'system'; example 'm1-claude-dev'.
ALTER TABLE messages RENAME COLUMN from_handle TO from_username;
-- Column meaning: recipient username; empty means every participant.
ALTER TABLE messages RENAME COLUMN to_handle TO to_username;

-- usage_records values: provider is a harness (UPPER) and cost_kind an enum (UPPER).
UPDATE usage_records SET provider = UPPER(provider), cost_kind = UPPER(cost_kind);
