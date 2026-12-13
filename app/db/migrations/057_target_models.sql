-- Target schema for the approved persisted models (PR #207, Owner Decision
-- Baseline). The product has not shipped, so the 22 business tables are
-- rebuilt to the target shape and their old rows are discarded instead of
-- translated; the number of rows discarded per table is counted in the upgrade
-- report, and the upgrade keeps its verified pre-upgrade backup. schema_migrations
-- is untouched.
--
-- Identity: every table has one INTEGER id; there is no public uid. Business keys
-- are named key (projects.key, issues.key) and idempotency keys are nullable key
-- columns. Times are DATETIME so modernc scans them into time.Time. Typed
-- documents are one metadata column per table. Money is integer micro-USD.
--
-- Rules a CHECK cannot read across tables are composite foreign keys (messages
-- to attempts and turns) or triggers (a message matches its conversation).

CREATE TEMP TABLE IF NOT EXISTS upgrade_removed (item TEXT PRIMARY KEY, amount REAL NOT NULL);

INSERT INTO upgrade_removed SELECT 'discarded_agents', count(*) FROM agents HAVING count(*) > 0;
INSERT INTO upgrade_removed SELECT 'discarded_conversations', count(*) FROM conversations HAVING count(*) > 0;
INSERT INTO upgrade_removed SELECT 'discarded_deliveries', count(*) FROM deliveries HAVING count(*) > 0;
INSERT INTO upgrade_removed SELECT 'discarded_delivery_events', count(*) FROM delivery_events HAVING count(*) > 0;
INSERT INTO upgrade_removed SELECT 'discarded_delivery_repositories', count(*) FROM delivery_repositories HAVING count(*) > 0;
INSERT INTO upgrade_removed SELECT 'discarded_execution_attempts', count(*) FROM execution_attempts HAVING count(*) > 0;
INSERT INTO upgrade_removed SELECT 'discarded_execution_events', count(*) FROM execution_events HAVING count(*) > 0;
INSERT INTO upgrade_removed SELECT 'discarded_execution_participants', count(*) FROM execution_participants HAVING count(*) > 0;
INSERT INTO upgrade_removed SELECT 'discarded_execution_sessions', count(*) FROM execution_sessions HAVING count(*) > 0;
INSERT INTO upgrade_removed SELECT 'discarded_execution_turns', count(*) FROM execution_turns HAVING count(*) > 0;
INSERT INTO upgrade_removed SELECT 'discarded_executions', count(*) FROM executions HAVING count(*) > 0;
INSERT INTO upgrade_removed SELECT 'discarded_issue_activities', count(*) FROM issue_activities HAVING count(*) > 0;
INSERT INTO upgrade_removed SELECT 'discarded_issue_comments', count(*) FROM issue_comments HAVING count(*) > 0;
INSERT INTO upgrade_removed SELECT 'discarded_issues', count(*) FROM issues HAVING count(*) > 0;
INSERT INTO upgrade_removed SELECT 'discarded_knowledge', count(*) FROM knowledge HAVING count(*) > 0;
INSERT INTO upgrade_removed SELECT 'discarded_messages', count(*) FROM messages HAVING count(*) > 0;
INSERT INTO upgrade_removed SELECT 'discarded_project_repositories', count(*) FROM project_repositories HAVING count(*) > 0;
INSERT INTO upgrade_removed SELECT 'discarded_projects', count(*) FROM projects HAVING count(*) > 0;
INSERT INTO upgrade_removed SELECT 'discarded_repositories', count(*) FROM repositories HAVING count(*) > 0;
INSERT INTO upgrade_removed SELECT 'discarded_roles', count(*) FROM roles HAVING count(*) > 0;
INSERT INTO upgrade_removed SELECT 'discarded_settings', count(*) FROM settings HAVING count(*) > 0;
INSERT INTO upgrade_removed SELECT 'discarded_usage', count(*) FROM usage HAVING count(*) > 0;

DROP TABLE usage;
DROP TABLE delivery_events;
DROP TABLE delivery_repositories;
DROP TABLE deliveries;
DROP TABLE messages;
DROP TABLE conversations;
DROP TABLE execution_events;
DROP TABLE execution_turns;
DROP TABLE execution_sessions;
DROP TABLE execution_participants;
DROP TABLE execution_attempts;
DROP TABLE executions;
DROP TABLE issue_activities;
DROP TABLE issue_comments;
DROP TABLE issues;
DROP TABLE settings;
DROP TABLE knowledge;
DROP TABLE agents;
DROP TABLE roles;
DROP TABLE project_repositories;
DROP TABLE projects;
DROP TABLE repositories;

CREATE TABLE repositories (
  id         INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key; example 1.
  name       TEXT NOT NULL, -- Display name; example 'api'.
  local_path TEXT NOT NULL, -- Normalized absolute checkout path; Git is the identity; example '/work/api'.
  created_at DATETIME NOT NULL, -- UTC creation time; example '2026-12-01T08:00:00Z'.
  updated_at DATETIME NOT NULL, -- UTC time of the last change; example '2026-12-01T08:00:00Z'.
  CONSTRAINT uq_repositories_local_path UNIQUE (local_path),
  CONSTRAINT chk_repositories_local_path CHECK (local_path <> '')
);

CREATE TABLE projects (
  id              INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key; example 1.
  name            TEXT NOT NULL, -- Display name; example 'Antra'.
  description     TEXT NOT NULL DEFAULT '', -- What the project is; empty means none.
  key             TEXT NOT NULL, -- Project key; prefix of issue keys; example 'AEP'.
  delivery_policy TEXT NOT NULL DEFAULT 'KEEP_ISOLATED', -- Policy the acceptance dialog preselects; it authorizes nothing by itself; example 'PULL_REQUESTS'.
  metadata        TEXT NOT NULL DEFAULT '{}', -- Typed ProjectMetadata: profile, knowledge, sources, tools, environments; example {"profile":{"languages":"Go"}}.
  created_at      DATETIME NOT NULL, -- UTC creation time; example '2026-12-01T08:00:00Z'.
  updated_at      DATETIME NOT NULL, -- UTC time of the last change; example '2026-12-01T08:05:00Z'.
  CONSTRAINT uq_projects_key UNIQUE (key),
  CONSTRAINT chk_projects_key CHECK (key <> ''),
  CONSTRAINT chk_projects_delivery_policy CHECK (delivery_policy IN ('KEEP_ISOLATED', 'EXPORT_PATCHES', 'LOCAL_COMMITS', 'PULL_REQUESTS')),
  CONSTRAINT chk_projects_metadata CHECK (json_valid(metadata))
);

CREATE TABLE project_repositories (
  id            INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key; example 1.
  project_id    INTEGER NOT NULL, -- Linked project; example 1.
  repository_id INTEGER NOT NULL, -- Linked repository; example 1.
  created_at    DATETIME NOT NULL, -- UTC link time; example '2026-12-01T08:00:00Z'.
  CONSTRAINT uq_project_repositories_pair UNIQUE (project_id, repository_id),
  CONSTRAINT fk_project_repositories_project_id FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE RESTRICT,
  CONSTRAINT fk_project_repositories_repository_id FOREIGN KEY (repository_id) REFERENCES repositories(id) ON DELETE RESTRICT
);

CREATE TABLE roles (
  id           INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key; example 1.
  name         TEXT NOT NULL, -- Role label, unique ignoring case; example 'Developer'.
  instructions TEXT NOT NULL DEFAULT '', -- Role instructions; example 'Verify changes before delivery'.
  status       TEXT NOT NULL DEFAULT 'ACTIVE', -- ACTIVE or INACTIVE; example 'ACTIVE'.
  metadata     TEXT NOT NULL DEFAULT '{}', -- Typed RoleMetadata: import identity and skill exclusions per harness; example {"skill_exclusions":{"CLAUDE":["review"]}}.
  created_at   DATETIME NOT NULL, -- UTC creation time; example '2026-12-01T08:00:00Z'.
  updated_at   DATETIME NOT NULL, -- UTC time of the last change; example '2026-12-01T08:00:00Z'.
  CONSTRAINT chk_roles_name CHECK (trim(name) <> ''),
  CONSTRAINT chk_roles_status CHECK (status IN ('ACTIVE', 'INACTIVE')),
  CONSTRAINT chk_roles_metadata CHECK (json_valid(metadata))
);
CREATE UNIQUE INDEX uq_roles_name ON roles(name COLLATE NOCASE);
CREATE UNIQUE INDEX uq_roles_import ON roles(json_extract(metadata, '$.import.source_id'), json_extract(metadata, '$.import.stable_id'))
  WHERE json_extract(metadata, '$.import') IS NOT NULL;

CREATE TABLE agents (
  id         INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal identity; example 1.
  username   TEXT NOT NULL, -- Routing protocol and historical attribution; mention identifier; example 'emma'.
  name       TEXT NOT NULL, -- Display name; example 'Emma'.
  role_id    INTEGER NOT NULL, -- Role the agent works as; example 1.
  status     TEXT NOT NULL DEFAULT 'ACTIVE', -- ACTIVE or INACTIVE; example 'ACTIVE'.
  harness    TEXT NOT NULL, -- Native runner, CLAUDE or CODEX; example 'CLAUDE'.
  model      TEXT NOT NULL DEFAULT '', -- Native model override or the sentinel 'Default'; example 'sonnet'.
  effort     TEXT NOT NULL DEFAULT '', -- Native reasoning effort as the harness spells it; empty keeps the native default; example 'high'.
  metadata   TEXT NOT NULL DEFAULT '{}', -- Typed AgentMetadata: knowledge_root, languages, assigned, assigned_groups; example {"languages":["go"]}.
  created_at DATETIME NOT NULL, -- UTC creation time; example '2026-12-01T08:00:00Z'.
  updated_at DATETIME NOT NULL, -- UTC time of the last change; example '2026-12-01T08:00:00Z'.
  CONSTRAINT uq_agents_username UNIQUE (username),
  CONSTRAINT fk_agents_role_id FOREIGN KEY (role_id) REFERENCES roles(id) ON DELETE RESTRICT,
  CONSTRAINT chk_agents_username CHECK (username <> ''),
  CONSTRAINT chk_agents_status CHECK (status IN ('ACTIVE', 'INACTIVE')),
  CONSTRAINT chk_agents_harness CHECK (harness IN ('CLAUDE', 'CODEX')),
  CONSTRAINT chk_agents_metadata CHECK (json_valid(metadata))
);

CREATE TABLE knowledge (
  id         INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key; example 1.
  name       TEXT NOT NULL, -- Document name; example 'Release checklist'.
  status     TEXT NOT NULL, -- DRAFT or PUBLISHED; example 'PUBLISHED'.
  content    TEXT NOT NULL DEFAULT '', -- Markdown body.
  created_at DATETIME NOT NULL, -- UTC creation time; example '2026-12-01T08:00:00Z'.
  updated_at DATETIME NOT NULL, -- UTC time of the last change; example '2026-12-01T08:00:00Z'.
  CONSTRAINT uq_knowledge_name_status UNIQUE (name, status),
  CONSTRAINT chk_knowledge_name CHECK (name <> ''),
  CONSTRAINT chk_knowledge_status CHECK (status IN ('DRAFT', 'PUBLISHED'))
);

CREATE TABLE settings (
  id         INTEGER PRIMARY KEY, -- Singleton key, always 1.
  project_id INTEGER, -- Project the Director last selected; NULL means every project; example 1.
  metadata   TEXT NOT NULL DEFAULT '{}', -- Typed SettingsMetadata: desktop, harness_paths, knowledge_source; example {"desktop":{"budget_cents":1000}}.
  created_at DATETIME NOT NULL, -- UTC creation time; example '2026-12-01T08:00:00Z'.
  updated_at DATETIME NOT NULL, -- UTC time of the last change; example '2026-12-01T08:00:00Z'.
  CONSTRAINT chk_settings_singleton CHECK (id = 1),
  CONSTRAINT chk_settings_metadata CHECK (json_valid(metadata)),
  CONSTRAINT fk_settings_project_id FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE SET NULL
);

CREATE TABLE issues (
  id               INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key; example 1.
  key              TEXT NOT NULL, -- Human-facing key, the project key and a number; example 'AEP-12'.
  project_id       INTEGER NOT NULL, -- Owning project; an issue may span several of its repositories; example 1.
  assignee_id      INTEGER, -- Assigned agent; NULL when unassigned; example 1.
  reviewer_id      INTEGER, -- Reviewing agent; NULL when none; example 2.
  title            TEXT NOT NULL, -- Issue title; example 'Add retry handling'.
  description      TEXT NOT NULL DEFAULT '', -- Requirements; empty means none.
  priority         TEXT NOT NULL DEFAULT 'NO_PRIORITY', -- Priority; example 'HIGH'.
  status           TEXT NOT NULL DEFAULT 'BACKLOG', -- Lifecycle; example 'IN_PROGRESS'.
  workspace_policy TEXT NOT NULL DEFAULT 'ISOLATED', -- Where the work runs, ISOLATED worktree or CURRENT checkout; example 'ISOLATED'.
  commit_policy    TEXT NOT NULL DEFAULT 'ALLOW_COMMITS', -- Whether agents may commit; example 'ALLOW_COMMITS'.
  version          INTEGER NOT NULL DEFAULT 1, -- Optimistic concurrency version; example 1.
  created_at       DATETIME NOT NULL, -- UTC creation time; example '2026-11-29T08:00:00Z'.
  updated_at       DATETIME NOT NULL, -- UTC time of the last change; example '2026-11-29T08:05:00Z'.
  CONSTRAINT uq_issues_key UNIQUE (key),
  CONSTRAINT fk_issues_project_id FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE RESTRICT,
  CONSTRAINT fk_issues_assignee_id FOREIGN KEY (assignee_id) REFERENCES agents(id) ON DELETE RESTRICT,
  CONSTRAINT fk_issues_reviewer_id FOREIGN KEY (reviewer_id) REFERENCES agents(id) ON DELETE RESTRICT,
  CONSTRAINT chk_issues_key CHECK (key <> ''),
  CONSTRAINT chk_issues_priority CHECK (priority IN ('URGENT', 'HIGH', 'MEDIUM', 'LOW', 'LOWEST', 'NO_PRIORITY')),
  CONSTRAINT chk_issues_status CHECK (status IN ('BACKLOG', 'TODO', 'IN_PROGRESS', 'IN_REVIEW', 'DONE')),
  CONSTRAINT chk_issues_workspace_policy CHECK (workspace_policy IN ('ISOLATED', 'CURRENT')),
  CONSTRAINT chk_issues_commit_policy CHECK (commit_policy IN ('NO_COMMITS', 'ALLOW_COMMITS')),
  CONSTRAINT chk_issues_version CHECK (version > 0)
);
CREATE INDEX idx_issues_project_id_status ON issues(project_id, status);

CREATE TABLE issue_comments (
  id         INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key and per-issue order; example 1.
  issue_id   INTEGER NOT NULL, -- Parent issue; example 1.
  key        TEXT, -- Idempotency key of the request that wrote it; NULL when none; example 'req-1'.
  actor      TEXT NOT NULL, -- HUMAN or RUNTIME; example 'HUMAN'.
  content    TEXT NOT NULL, -- Comment text; example 'Please verify retry safety'.
  created_at DATETIME NOT NULL, -- UTC time; example '2026-11-29T08:05:00Z'.
  CONSTRAINT fk_issue_comments_issue_id FOREIGN KEY (issue_id) REFERENCES issues(id) ON DELETE CASCADE,
  CONSTRAINT chk_issue_comments_actor CHECK (actor IN ('HUMAN', 'RUNTIME'))
);
CREATE UNIQUE INDEX uq_issue_comments_key ON issue_comments(issue_id, key) WHERE key IS NOT NULL;

CREATE TABLE issue_activities (
  id         INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key and per-issue order; example 1.
  issue_id   INTEGER NOT NULL, -- Parent issue; example 1.
  kind       TEXT NOT NULL, -- Event kind; example 'STATUS_CHANGED'.
  actor      TEXT NOT NULL, -- HUMAN or RUNTIME; example 'HUMAN'.
  metadata   TEXT NOT NULL DEFAULT '{}', -- Typed IssueActivityMetadata: from, to, override, reason; example {"from":"TODO","to":"DONE","override":true}.
  created_at DATETIME NOT NULL, -- UTC time; example '2026-11-29T08:00:00Z'.
  CONSTRAINT fk_issue_activities_issue_id FOREIGN KEY (issue_id) REFERENCES issues(id) ON DELETE CASCADE,
  CONSTRAINT chk_issue_activities_kind CHECK (kind IN ('CREATED', 'STATUS_CHANGED', 'COMPLETED_MANUALLY', 'COMMENTED')),
  CONSTRAINT chk_issue_activities_actor CHECK (actor IN ('HUMAN', 'RUNTIME')),
  CONSTRAINT chk_issue_activities_metadata CHECK (json_valid(metadata))
);
CREATE INDEX idx_issue_activities_issue_id ON issue_activities(issue_id, id);

CREATE TABLE executions (
  id          INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key; ExecutionID replaces the former generation; example 1.
  issue_id    INTEGER NOT NULL, -- Issue that owns the execution; an issue has many executions over time; example 1.
  phase       TEXT NOT NULL, -- Runtime phase; example 'RUNNING'.
  version     INTEGER NOT NULL DEFAULT 1, -- Compare-and-swap checkpoint version; example 5.
  metadata    TEXT NOT NULL, -- Typed ExecutionMetadata checkpoint: frozen request, repositories, cause, review state; example {"request":{"title":"Add retry"}}.
  accepted_at DATETIME, -- UTC time the Director accepted it; NULL until then.
  created_at  DATETIME NOT NULL, -- UTC creation time; example '2026-12-12T09:00:00Z'.
  updated_at  DATETIME NOT NULL, -- UTC time of the last durable transition; example '2026-12-12T09:05:00Z'.
  CONSTRAINT fk_executions_issue_id FOREIGN KEY (issue_id) REFERENCES issues(id) ON DELETE RESTRICT,
  CONSTRAINT chk_executions_phase CHECK (phase IN ('PREPARING', 'RUNNING', 'STOPPING', 'IN_REVIEW', 'ACCEPTING', 'ACCEPTED',
    'STOPPED', 'INTERRUPTED', 'FAILED', 'CANCELLED')),
  CONSTRAINT chk_executions_version CHECK (version > 0),
  CONSTRAINT chk_executions_metadata CHECK (json_valid(metadata))
);
CREATE UNIQUE INDEX uq_executions_issue_id_active ON executions(issue_id) WHERE phase NOT IN ('ACCEPTED', 'CANCELLED');

CREATE TABLE execution_attempts (
  id           INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key (AttemptID); example 1.
  execution_id INTEGER NOT NULL, -- Parent execution; example 1.
  number       INTEGER NOT NULL, -- One-based ordinal inside the execution (AttemptNumber); example 2.
  key          TEXT, -- Idempotency key of the request that created it; NULL when none.
  status       TEXT NOT NULL, -- Attempt lifecycle; example 'IN_PROGRESS'.
  created_at   DATETIME NOT NULL, -- UTC start time; example '2026-12-12T09:00:00Z'.
  updated_at   DATETIME NOT NULL, -- UTC time of the last status change; example '2026-12-12T09:05:00Z'.
  CONSTRAINT uq_execution_attempts_execution_id_number UNIQUE (execution_id, number),
  CONSTRAINT uq_execution_attempts_id_execution_id UNIQUE (id, execution_id),
  CONSTRAINT fk_execution_attempts_execution_id FOREIGN KEY (execution_id) REFERENCES executions(id) ON DELETE RESTRICT,
  CONSTRAINT chk_execution_attempts_number CHECK (number > 0),
  CONSTRAINT chk_execution_attempts_status CHECK (status IN ('IN_PROGRESS', 'IN_REVIEW', 'ACCEPTED', 'STOPPED', 'INTERRUPTED', 'FAILED', 'CANCELLED'))
);
CREATE UNIQUE INDEX uq_execution_attempts_key ON execution_attempts(key) WHERE key IS NOT NULL;

CREATE TABLE execution_participants (
  id              INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key; example 1.
  execution_id    INTEGER NOT NULL, -- Owning execution; example 1.
  agent_id        INTEGER NOT NULL, -- Configured Team agent; example 1.
  username        TEXT NOT NULL, -- Agent username at Prepare, the routing and attribution name; example 'emma'.
  harness         TEXT NOT NULL, -- Harness at Prepare; example 'CLAUDE'.
  duty            TEXT NOT NULL, -- ASSIGNEE or REVIEWER; example 'REVIEWER'.
  workdir         TEXT NOT NULL, -- Directory its sessions run in; example '/work/api'.
  read_message_id INTEGER NOT NULL DEFAULT 0, -- Mailbox cursor: highest message id it has read; 0 when none; example 12.
  metadata        TEXT NOT NULL DEFAULT '{}', -- Typed ParticipantMetadata: frozen context written at Prepare, requested model; example {"model":"sonnet","context":{"role_bytes":120}}.
  created_at      DATETIME NOT NULL, -- UTC creation time; example '2026-12-12T09:00:00Z'.
  updated_at      DATETIME NOT NULL, -- UTC time of the last change; example '2026-12-12T09:05:00Z'.
  CONSTRAINT uq_execution_participants_execution_id_username UNIQUE (execution_id, username),
  CONSTRAINT uq_execution_participants_execution_id_duty UNIQUE (execution_id, duty),
  CONSTRAINT fk_execution_participants_execution_id FOREIGN KEY (execution_id) REFERENCES executions(id) ON DELETE RESTRICT,
  CONSTRAINT fk_execution_participants_agent_id FOREIGN KEY (agent_id) REFERENCES agents(id) ON DELETE RESTRICT,
  CONSTRAINT chk_execution_participants_harness CHECK (harness IN ('CLAUDE', 'CODEX')),
  CONSTRAINT chk_execution_participants_duty CHECK (duty IN ('ASSIGNEE', 'REVIEWER')),
  CONSTRAINT chk_execution_participants_read_message_id CHECK (read_message_id >= 0),
  CONSTRAINT chk_execution_participants_metadata CHECK (json_valid(metadata))
);

CREATE TABLE execution_sessions (
  id                INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key; created only at native launch; example 1.
  participant_id    INTEGER NOT NULL, -- Participant it belongs to; example 1.
  native_session_id TEXT NOT NULL DEFAULT '', -- Provider session id; empty until the harness reports it; example 'b2c1d4'.
  status            TEXT NOT NULL, -- ACTIVE, CLOSED or FAILED; example 'ACTIVE'.
  workdir           TEXT NOT NULL, -- Working directory; example '/work/api'.
  metadata          TEXT NOT NULL DEFAULT '{}', -- Typed SessionMetadata: binary path and version; example {"binary_version":"2.1.59"}.
  created_at        DATETIME NOT NULL, -- UTC creation time; example '2026-12-12T09:00:00Z'.
  updated_at        DATETIME NOT NULL, -- UTC time of the last change; example '2026-12-12T09:05:00Z'.
  closed_at         DATETIME, -- UTC time it ended; NULL while active.
  CONSTRAINT fk_execution_sessions_participant_id FOREIGN KEY (participant_id) REFERENCES execution_participants(id) ON DELETE RESTRICT,
  CONSTRAINT chk_execution_sessions_status CHECK (status IN ('ACTIVE', 'CLOSED', 'FAILED')),
  CONSTRAINT chk_execution_sessions_metadata CHECK (json_valid(metadata))
);
CREATE UNIQUE INDEX uq_execution_sessions_participant_id_active ON execution_sessions(participant_id) WHERE status = 'ACTIVE';

CREATE TABLE execution_turns (
  id         INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key and order inside the session; example 1.
  session_id INTEGER NOT NULL, -- Session it ran in; example 1.
  attempt_id INTEGER NOT NULL, -- Attempt it belongs to; example 1.
  trigger    TEXT NOT NULL, -- Why it started: START, WAKE or HUMAN; example 'START'.
  status     TEXT NOT NULL, -- Turn lifecycle; example 'RUNNING'.
  prompt     TEXT NOT NULL, -- Prompt text.
  final_text TEXT NOT NULL DEFAULT '', -- Provider final text.
  metadata   TEXT NOT NULL DEFAULT '{}', -- Typed TurnMetadata: resolved launch (model, effort, groups), exit code, log path and checksum, native error; example {"launch":{"model":"sonnet"}}.
  created_at DATETIME NOT NULL, -- UTC start time; example '2026-12-12T09:00:00Z'.
  updated_at DATETIME NOT NULL, -- UTC time of the last change; example '2026-12-12T09:05:00Z'.
  ended_at   DATETIME, -- UTC time it ended; NULL while running.
  CONSTRAINT uq_execution_turns_id_attempt_id UNIQUE (id, attempt_id),
  CONSTRAINT fk_execution_turns_session_id FOREIGN KEY (session_id) REFERENCES execution_sessions(id) ON DELETE RESTRICT,
  CONSTRAINT fk_execution_turns_attempt_id FOREIGN KEY (attempt_id) REFERENCES execution_attempts(id) ON DELETE RESTRICT,
  CONSTRAINT chk_execution_turns_trigger CHECK (trigger IN ('START', 'WAKE', 'HUMAN')),
  CONSTRAINT chk_execution_turns_status CHECK (status IN ('RUNNING', 'SUCCEEDED', 'FAILED', 'INTERRUPTED')),
  CONSTRAINT chk_execution_turns_metadata CHECK (json_valid(metadata))
);
CREATE UNIQUE INDEX uq_execution_turns_session_id_running ON execution_turns(session_id) WHERE status = 'RUNNING';
CREATE INDEX idx_execution_turns_attempt_id ON execution_turns(attempt_id);

CREATE TABLE execution_events (
  id          INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key; example 1.
  turn_id     INTEGER NOT NULL, -- Turn that reported it; example 1.
  sequence    INTEGER NOT NULL, -- One-based position in the turn's stream; example 5.
  kind        TEXT NOT NULL, -- Provider event type, kept for the idempotency check; example 'item.completed'.
  payload     TEXT NOT NULL, -- Typed observations, an array of objects with kind and its fields; example [{"kind":"COMMAND","command":"go test ./..."}].
  occurred_at DATETIME NOT NULL, -- UTC receipt time; example '2026-12-12T09:00:00Z'.
  CONSTRAINT uq_execution_events_turn_id_sequence UNIQUE (turn_id, sequence),
  CONSTRAINT fk_execution_events_turn_id FOREIGN KEY (turn_id) REFERENCES execution_turns(id) ON DELETE RESTRICT,
  CONSTRAINT chk_execution_events_sequence CHECK (sequence > 0),
  CONSTRAINT chk_execution_events_payload CHECK (json_valid(payload))
);

CREATE TABLE conversations (
  id         INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key; example 1.
  project_id INTEGER, -- Project a chat is scoped to; NULL outside any project and for an issue; example 1.
  ref_id     TEXT NOT NULL, -- Referenced entity: the issue id or agent id as text, or CLAUDE or CODEX for a harness; example '12'.
  type       TEXT NOT NULL, -- ISSUE, AGENT or HARNESS; example 'ISSUE'.
  metadata   TEXT NOT NULL DEFAULT '{}', -- Typed ConversationMetadata: repository_dir and latest_session; example {"latest_session":{"session_id":"s-1"}}.
  created_at DATETIME NOT NULL, -- UTC creation time; example '2026-12-01T08:00:00Z'.
  updated_at DATETIME NOT NULL, -- UTC time of the last change; example '2026-12-01T08:05:00Z'.
  CONSTRAINT fk_conversations_project_id FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE RESTRICT,
  CONSTRAINT chk_conversations_type CHECK (type IN ('ISSUE', 'AGENT', 'HARNESS')),
  CONSTRAINT chk_conversations_ref_id CHECK (ref_id <> ''),
  CONSTRAINT chk_conversations_harness CHECK (type <> 'HARNESS' OR ref_id IN ('CLAUDE', 'CODEX')),
  CONSTRAINT chk_conversations_issue_scope CHECK (type <> 'ISSUE' OR project_id IS NULL),
  CONSTRAINT chk_conversations_metadata CHECK (json_valid(metadata))
);
CREATE UNIQUE INDEX uq_conversations_scope ON conversations(type, ref_id, ifnull(project_id, 0));

CREATE TABLE messages (
  id              INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key and global order; the mailbox cursor compares against it; example 42.
  conversation_id INTEGER NOT NULL, -- Conversation it belongs to, across the executions of an issue; example 1.
  execution_id    INTEGER, -- Execution it was sent in; NULL outside an execution; example 3.
  attempt_id      INTEGER, -- Attempt it was sent in; belongs to execution_id; example 4.
  turn_id         INTEGER, -- Turn that sent it; belongs to attempt_id; example 9.
  key             TEXT, -- Idempotency key of the sender's request; NULL when none; example 'handoff-9'.
  checksum        TEXT, -- SHA-256 of the content, compared when its key is repeated.
  type            TEXT NOT NULL, -- TEXT, HANDOFF or REVIEW; example 'TEXT'.
  verdict         TEXT NOT NULL DEFAULT '', -- APPROVED or CHANGES_REQUESTED for a REVIEW; empty otherwise.
  sender_type     TEXT NOT NULL, -- HUMAN, AGENT or SYSTEM; example 'AGENT'.
  sender          TEXT NOT NULL, -- Username of the writer, the display name in a chat; example 'dev'.
  recipient       TEXT NOT NULL DEFAULT '', -- Inbox routing key; empty when addressed to nobody in particular; example 'reviewer'.
  content         TEXT NOT NULL DEFAULT '', -- Message text; for a review the rendered notice that was delivered.
  metadata        TEXT NOT NULL DEFAULT '{}', -- Typed MessageMetadata: review details, deliveries, blocks, error; example {"deliveries":[{"recipient":"dev","status":"DELIVERED"}]}.
  created_at      DATETIME NOT NULL, -- UTC time; example '2026-12-12T09:00:00Z'.
  updated_at      DATETIME NOT NULL, -- UTC time of the last change, including a delivery state change; example '2026-12-12T09:01:00Z'.
  CONSTRAINT fk_messages_conversation_id FOREIGN KEY (conversation_id) REFERENCES conversations(id) ON DELETE CASCADE,
  CONSTRAINT fk_messages_execution_id FOREIGN KEY (execution_id) REFERENCES executions(id) ON DELETE RESTRICT,
  CONSTRAINT fk_messages_attempt_id FOREIGN KEY (attempt_id, execution_id) REFERENCES execution_attempts(id, execution_id) ON DELETE RESTRICT,
  CONSTRAINT fk_messages_turn_id FOREIGN KEY (turn_id, attempt_id) REFERENCES execution_turns(id, attempt_id) ON DELETE RESTRICT,
  CONSTRAINT chk_messages_attempt_has_execution CHECK (attempt_id IS NULL OR execution_id IS NOT NULL),
  CONSTRAINT chk_messages_turn_has_attempt CHECK (turn_id IS NULL OR attempt_id IS NOT NULL),
  CONSTRAINT chk_messages_type CHECK (type IN ('TEXT', 'HANDOFF', 'REVIEW')),
  CONSTRAINT chk_messages_sender_type CHECK (sender_type IN ('HUMAN', 'AGENT', 'SYSTEM')),
  CONSTRAINT chk_messages_verdict CHECK ((type = 'REVIEW') = (verdict <> '') AND verdict IN ('', 'APPROVED', 'CHANGES_REQUESTED')),
  CONSTRAINT chk_messages_keyed CHECK (type = 'TEXT' OR (key IS NOT NULL AND checksum IS NOT NULL)),
  CONSTRAINT chk_messages_metadata CHECK (json_valid(metadata))
);
CREATE INDEX idx_messages_conversation_id ON messages(conversation_id, id);
CREATE INDEX idx_messages_execution_id ON messages(execution_id, id) WHERE execution_id IS NOT NULL;
CREATE INDEX idx_messages_attempt_id ON messages(attempt_id) WHERE attempt_id IS NOT NULL;
CREATE INDEX idx_messages_turn_id ON messages(turn_id) WHERE turn_id IS NOT NULL;
CREATE INDEX idx_messages_recipient ON messages(conversation_id, recipient, id) WHERE recipient <> '';
CREATE UNIQUE INDEX uq_messages_conversation_id_sender_key ON messages(conversation_id, sender, key) WHERE key IS NOT NULL;

CREATE TRIGGER trg_conversations_reference_exists BEFORE INSERT ON conversations
WHEN (NEW.type = 'ISSUE' AND NOT EXISTS (SELECT 1 FROM issues WHERE id = CAST(NEW.ref_id AS INTEGER) AND CAST(id AS TEXT) = NEW.ref_id))
  OR (NEW.type = 'AGENT' AND NOT EXISTS (SELECT 1 FROM agents WHERE id = CAST(NEW.ref_id AS INTEGER) AND CAST(id AS TEXT) = NEW.ref_id))
BEGIN
  SELECT RAISE(ABORT, 'conversation references an entity that does not exist');
END;

CREATE TRIGGER trg_issues_keep_conversation BEFORE DELETE ON issues
WHEN EXISTS (SELECT 1 FROM conversations WHERE type = 'ISSUE' AND ref_id = CAST(OLD.id AS TEXT))
BEGIN
  SELECT RAISE(ABORT, 'issue still has a conversation');
END;

CREATE TRIGGER trg_agents_keep_conversation BEFORE DELETE ON agents
WHEN EXISTS (SELECT 1 FROM conversations WHERE type = 'AGENT' AND ref_id = CAST(OLD.id AS TEXT))
BEGIN
  SELECT RAISE(ABORT, 'agent still has a conversation');
END;

CREATE TRIGGER trg_messages_match_conversation BEFORE INSERT ON messages
WHEN (NEW.type <> 'TEXT' AND (SELECT type FROM conversations WHERE id = NEW.conversation_id) <> 'ISSUE')
  OR (NEW.execution_id IS NOT NULL AND (SELECT type FROM conversations WHERE id = NEW.conversation_id) <> 'ISSUE')
  OR (NEW.execution_id IS NOT NULL AND (SELECT ref_id FROM conversations WHERE id = NEW.conversation_id)
      <> (SELECT CAST(issue_id AS TEXT) FROM executions WHERE id = NEW.execution_id))
BEGIN
  SELECT RAISE(ABORT, 'message does not match the conversation');
END;

CREATE TABLE usage (
  id                    INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key; rows are immutable; example 1.
  turn_id               INTEGER, -- Execution turn the usage was reported for; NULL for a chat reply; example 1.
  message_id            INTEGER, -- Chat reply the usage was reported for; NULL for an execution turn; example 7.
  harness               TEXT NOT NULL, -- Harness that answered; example 'CLAUDE'.
  model                 TEXT NOT NULL DEFAULT '', -- Model the figures are for; empty for a chat reply; example 'sonnet'.
  uncached_input        INTEGER, -- Input tokens not served from the cache; NULL when not reported, never zero; example 1200.
  cache_read            INTEGER, -- Cache read tokens; NULL when not reported; example 900.
  cache_write           INTEGER, -- Cache write tokens; NULL when not reported; example 0.
  output                INTEGER, -- Output tokens, reasoning included only when the harness counts it there; NULL when not reported; example 80.
  reasoning             INTEGER, -- Reasoning tokens for analysis only, never added to output; NULL when not reported; example 40.
  peak_context          INTEGER, -- Largest uncached input + cache read + cache write of one request; NULL when unknown; example 65410.
  cost_micro_usd        INTEGER, -- Cost in millionths of a US dollar; NULL when it cannot be derived, which is not zero; example 3100.
  cost_kind             TEXT NOT NULL DEFAULT 'UNKNOWN', -- ESTIMATED, REPORTED or UNKNOWN; example 'UNKNOWN'.
  coverage              TEXT NOT NULL DEFAULT 'COMPLETE', -- COMPLETE or PARTIAL when the harness did not report every request; example 'COMPLETE'.
  normalization_version INTEGER NOT NULL DEFAULT 0, -- Version of the rules that normalized the figures; example 2.
  metadata              TEXT NOT NULL DEFAULT '{}', -- Typed UsageMetadata: the session's cumulative counters this record was derived from; example {"cumulative":{"output":1200}}.
  created_at            DATETIME NOT NULL, -- UTC time; example '2026-12-12T09:00:00Z'.
  CONSTRAINT fk_usage_turn_id FOREIGN KEY (turn_id) REFERENCES execution_turns(id) ON DELETE RESTRICT,
  CONSTRAINT fk_usage_message_id FOREIGN KEY (message_id) REFERENCES messages(id) ON DELETE CASCADE,
  CONSTRAINT chk_usage_subject CHECK ((turn_id IS NULL) <> (message_id IS NULL)),
  CONSTRAINT chk_usage_harness CHECK (harness IN ('CLAUDE', 'CODEX')),
  CONSTRAINT chk_usage_counts CHECK ((uncached_input IS NULL OR uncached_input >= 0) AND (cache_read IS NULL OR cache_read >= 0)
    AND (cache_write IS NULL OR cache_write >= 0) AND (output IS NULL OR output >= 0) AND (reasoning IS NULL OR reasoning >= 0)
    AND (peak_context IS NULL OR peak_context >= 0)),
  CONSTRAINT chk_usage_cost CHECK ((cost_micro_usd IS NULL OR cost_micro_usd >= 0) AND ((cost_kind = 'UNKNOWN') = (cost_micro_usd IS NULL))),
  CONSTRAINT chk_usage_cost_kind CHECK (cost_kind IN ('ESTIMATED', 'REPORTED', 'UNKNOWN')),
  CONSTRAINT chk_usage_coverage CHECK (coverage IN ('COMPLETE', 'PARTIAL')),
  CONSTRAINT chk_usage_metadata CHECK (json_valid(metadata))
);
CREATE UNIQUE INDEX uq_usage_turn_id_harness_model ON usage(turn_id, harness, model) WHERE turn_id IS NOT NULL;
CREATE UNIQUE INDEX uq_usage_message_id ON usage(message_id) WHERE message_id IS NOT NULL;

CREATE TABLE deliveries (
  id                INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key; example 1.
  attempt_id        INTEGER NOT NULL, -- Accepted attempt that owns the delivery; one delivery per attempt; example 3.
  policy            TEXT NOT NULL, -- Delivery policy chosen at acceptance; example 'PULL_REQUESTS'.
  status            TEXT NOT NULL, -- Derived from its repositories; PLANNED before acceptance; example 'PARTIAL_SUCCESS'.
  remote_authorized INTEGER NOT NULL DEFAULT 0, -- 1 when the Director authorized push and draft pull requests; example 1.
  plan_revision     TEXT NOT NULL, -- SHA-256 of the approved plan; example '9f2c'.
  version           INTEGER NOT NULL DEFAULT 1, -- Compare-and-swap version; example 4.
  subject           TEXT NOT NULL, -- Commit and pull request subject of the approved plan; example 'AEP-12: Retry'.
  created_at        DATETIME NOT NULL, -- UTC time the plan was stored; example '2026-12-06T09:00:00Z'.
  completed_at      DATETIME, -- UTC time the policy was satisfied for every repository; NULL until then.
  updated_at        DATETIME NOT NULL, -- UTC time of the last change; example '2026-12-06T09:05:00Z'.
  CONSTRAINT uq_deliveries_attempt_id UNIQUE (attempt_id),
  CONSTRAINT fk_deliveries_attempt_id FOREIGN KEY (attempt_id) REFERENCES execution_attempts(id) ON DELETE RESTRICT,
  CONSTRAINT chk_deliveries_policy CHECK (policy IN ('KEEP_ISOLATED', 'EXPORT_PATCHES', 'LOCAL_COMMITS', 'PULL_REQUESTS')),
  CONSTRAINT chk_deliveries_status CHECK (status IN ('PLANNED', 'PENDING', 'RUNNING', 'PARTIAL_SUCCESS', 'BLOCKED', 'FAILED', 'COMPLETED')),
  CONSTRAINT chk_deliveries_remote_authorized CHECK (remote_authorized IN (0, 1)),
  CONSTRAINT chk_deliveries_version CHECK (version > 0)
);
CREATE INDEX idx_deliveries_status ON deliveries(status);

CREATE TABLE delivery_repositories (
  id              INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key; example 1.
  delivery_id     INTEGER NOT NULL, -- Owning delivery; example 1.
  repository_id   INTEGER NOT NULL, -- Repository of the issue's project; checked by the service; example 1.
  status          TEXT NOT NULL, -- Repository delivery lifecycle; example 'COMPLETED'.
  path            TEXT NOT NULL, -- Checkout path the delivery is made from; example '/work/api'.
  base_commit     TEXT NOT NULL, -- Commit the execution started from; example '8a1b'.
  snapshot_commit TEXT NOT NULL, -- Reviewed snapshot commit; never rewritten; example '3f1a'.
  patch_checksum  TEXT NOT NULL, -- SHA-256 of the reviewed patch, checked before every operation; example 'ab12'.
  target_branch   TEXT NOT NULL, -- Branch the change is meant for; example 'main'.
  delivery_branch TEXT NOT NULL, -- Dedicated branch the reviewed change is committed to; example 'delivery/aep-12-a3-api'.
  version         INTEGER NOT NULL DEFAULT 1, -- Compare-and-swap version; the retry token; example 3.
  metadata        TEXT NOT NULL DEFAULT '{}', -- Typed DeliveryRepositoryMetadata: recovery and the operation ledger by kind; example {"operations":{"PUSH":{"status":"SUCCEEDED"}}}.
  created_at      DATETIME NOT NULL, -- UTC creation time; example '2026-12-06T09:00:00Z'.
  updated_at      DATETIME NOT NULL, -- UTC time of the last change; example '2026-12-06T09:05:00Z'.
  completed_at    DATETIME, -- UTC time the policy was satisfied; NULL until then.
  CONSTRAINT uq_delivery_repositories_delivery_id_repository_id UNIQUE (delivery_id, repository_id),
  CONSTRAINT fk_delivery_repositories_delivery_id FOREIGN KEY (delivery_id) REFERENCES deliveries(id) ON DELETE RESTRICT,
  CONSTRAINT fk_delivery_repositories_repository_id FOREIGN KEY (repository_id) REFERENCES repositories(id) ON DELETE RESTRICT,
  CONSTRAINT chk_delivery_repositories_status CHECK (status IN ('PENDING', 'RUNNING', 'COMPLETED', 'BLOCKED', 'FAILED')),
  CONSTRAINT chk_delivery_repositories_version CHECK (version > 0),
  CONSTRAINT chk_delivery_repositories_metadata CHECK (json_valid(metadata))
);

CREATE TABLE delivery_events (
  id                     INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key and order inside the delivery; example 1.
  delivery_id            INTEGER NOT NULL, -- Owning delivery; example 1.
  delivery_repository_id INTEGER, -- Repository delivery it concerns; NULL for a delivery-wide event.
  kind                   TEXT NOT NULL, -- Event type; example 'PR_OPENED'.
  actor                  TEXT NOT NULL, -- HUMAN or RUNTIME; example 'HUMAN'.
  summary                TEXT NOT NULL, -- Sanitized description without secrets; example 'Opened draft pull request #57.'.
  created_at             DATETIME NOT NULL, -- UTC time; example '2026-12-06T09:07:00Z'.
  CONSTRAINT fk_delivery_events_delivery_id FOREIGN KEY (delivery_id) REFERENCES deliveries(id) ON DELETE RESTRICT,
  CONSTRAINT fk_delivery_events_delivery_repository_id FOREIGN KEY (delivery_repository_id) REFERENCES delivery_repositories(id) ON DELETE RESTRICT,
  CONSTRAINT chk_delivery_events_kind CHECK (kind IN ('ACCEPTED', 'EXPORT_STARTED', 'PATCH_EXPORTED', 'COMMIT_STARTED', 'COMMITTED',
    'PR_OPENED', 'BLOCKED', 'FAILED', 'RETRY_REQUESTED', 'COMPLETED')),
  CONSTRAINT chk_delivery_events_actor CHECK (actor IN ('HUMAN', 'RUNTIME'))
);
CREATE INDEX idx_delivery_events_delivery_id ON delivery_events(delivery_id, id);
