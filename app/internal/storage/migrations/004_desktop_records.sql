-- Persistent Team agent registry; example: {"uid":"00000000-0000-4000-8000-000000000001","username":"emma","name":"Emma"}.
CREATE TABLE agents (
  id                    INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal relational key; example 1.
  uid                   VARCHAR(64) NOT NULL, -- Stable public UUID; example '00000000-0000-4000-8000-000000000001'.
  status                TEXT NOT NULL DEFAULT 'ACTIVE', -- Registry lifecycle; example 'ACTIVE'.
  username              TEXT NOT NULL, -- Unique mention identifier; example 'emma'.
  name                  TEXT NOT NULL, -- Display name; example 'Emma'.
  role                  TEXT NOT NULL, -- Team role label; example 'Developer'.
  harness               TEXT NOT NULL, -- Native runner name; example 'Claude'.
  model                 TEXT NOT NULL DEFAULT '', -- Native model override; example 'sonnet'.
  knowledge_root        TEXT NOT NULL DEFAULT '', -- Absolute knowledge source path; empty means unconfigured.
  languages             TEXT NOT NULL DEFAULT '[]', -- JSON language list; example ["go","typescript"], each value is a language identifier.
  assigned              TEXT NOT NULL DEFAULT '[]', -- JSON assigned document IDs; example ["standards.go.STANDARD.md"], each value is a stable knowledge entry ID.
  configuration         TEXT NOT NULL, -- Immutable profile payload; example {"id":"00000000-0000-4000-8000-000000000001","username":"emma"}; id is the public agent ID and username is its mention name.
  updated_at            TEXT NOT NULL, -- UTC RFC3339 update time; example '2026-11-29T08:00:00Z'.
  CONSTRAINT uq_agents_uid UNIQUE (uid),
  CONSTRAINT uq_agents_username UNIQUE (username),
  CONSTRAINT chk_agents_status CHECK (status IN ('ACTIVE', 'INACTIVE')),
  CONSTRAINT chk_agents_languages CHECK (json_valid(languages)),
  CONSTRAINT chk_agents_assigned CHECK (json_valid(assigned)),
  CONSTRAINT chk_agents_configuration CHECK (json_valid(configuration))
);

-- Durable Working issues; record preserves the frontend payload while relational columns support queries.
-- Example: {"uid":"00000000-0000-4000-8000-000000000002","status":"TODO","priority":"HIGH","revision":1}.
CREATE TABLE issues (
  id                    INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal relational key; example 1.
  uid                   VARCHAR(64) NOT NULL, -- Stable public UUID; example '00000000-0000-4000-8000-000000000002'.
  issue_key             TEXT NOT NULL DEFAULT '', -- Human-facing project key; example 'AEP-12'.
  project_id            TEXT, -- Optional project primary key; NULL when unlinked, otherwise example 'project-1'.
  title                 TEXT NOT NULL DEFAULT '', -- Issue title; example 'Add retry handling'.
  description           TEXT NOT NULL DEFAULT '', -- Issue details; empty string means none.
  acceptance_criteria   TEXT NOT NULL DEFAULT '', -- Acceptance conditions; empty string means none.
  assignee_id           INTEGER, -- Optional internal agent key; NULL when unassigned, otherwise example 1.
  reviewer_id           INTEGER, -- Optional internal reviewer key; NULL when unassigned, otherwise example 2.
  repository_id         TEXT, -- Optional repository primary key; NULL when unlinked, otherwise example 'repo-1'.
  priority              TEXT NOT NULL DEFAULT 'NO_PRIORITY', -- UPPER_SNAKE_CASE priority; example 'HIGH'.
  status                TEXT NOT NULL DEFAULT 'BACKLOG', -- UPPER_SNAKE_CASE lifecycle; example 'IN_PROGRESS'.
  revision              INTEGER NOT NULL DEFAULT 1, -- Optimistic concurrency version; example 1.
  created_at            TEXT NOT NULL, -- UTC RFC3339 creation time; example '2026-11-29T08:00:00Z'.
  updated_at            TEXT NOT NULL, -- UTC RFC3339 update time; example '2026-11-29T08:05:00Z'.
  record                TEXT NOT NULL, -- Frontend compatibility JSON; example {"id":"00000000-0000-4000-8000-000000000002","status":"TODO"}; id is the public issue ID and status is its lifecycle.
  CONSTRAINT uq_issues_uid UNIQUE (uid),
  CONSTRAINT chk_issues_priority CHECK (priority IN ('URGENT', 'HIGH', 'MEDIUM', 'LOW', 'LOWEST', 'NO_PRIORITY')),
  CONSTRAINT chk_issues_status CHECK (status IN ('BACKLOG', 'TODO', 'IN_PROGRESS', 'IN_REVIEW', 'DONE')),
  CONSTRAINT chk_issues_revision CHECK (revision > 0),
  CONSTRAINT chk_issues_record CHECK (json_valid(record)),
  CONSTRAINT fk_issues_project_id FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE RESTRICT,
  CONSTRAINT fk_issues_assignee_id FOREIGN KEY (assignee_id) REFERENCES agents(id) ON DELETE RESTRICT,
  CONSTRAINT fk_issues_reviewer_id FOREIGN KEY (reviewer_id) REFERENCES agents(id) ON DELETE RESTRICT,
  CONSTRAINT fk_issues_repository_id FOREIGN KEY (repository_id) REFERENCES repositories(id) ON DELETE RESTRICT
);

-- Director comments shown in issue activity; example {"issue_id":1,"seq":1,"actor":"Director","body":"Please verify retry safety"}.
CREATE TABLE issue_comments (
  id                    INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal relational key; example 1.
  issue_id              INTEGER NOT NULL, -- Parent issue key; example 1.
  seq                   INTEGER NOT NULL, -- Per-issue ordering starting at 1; example 1.
  actor                 TEXT NOT NULL DEFAULT 'Director', -- Comment author label; example 'Director'.
  body                  TEXT NOT NULL, -- Comment text; example 'Please verify retry safety'.
  created_at            TEXT NOT NULL, -- UTC RFC3339 comment time; example '2026-11-29T08:05:00Z'.
  CONSTRAINT uq_issue_comments_issue_id_seq UNIQUE (issue_id, seq),
  CONSTRAINT chk_issue_comments_seq CHECK (seq >= 1),
  CONSTRAINT fk_issue_comments_issue_id FOREIGN KEY (issue_id) REFERENCES issues(id) ON DELETE CASCADE
);
-- Append-only issue lifecycle/activity history; example {"issue_id":1,"seq":1,"kind":"CREATED","actor":"Director"}.
CREATE TABLE issue_activities (
  id                    INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal relational key; example 1.
  issue_id              INTEGER NOT NULL, -- Parent issue key; example 1.
  seq                   INTEGER NOT NULL, -- Per-issue ordering starting at 1; example 1.
  kind                  TEXT NOT NULL, -- Activity event kind; example 'CREATED'.
  actor                 TEXT NOT NULL, -- Actor display label; example 'Director'.
  summary               TEXT NOT NULL, -- Human-readable event summary; example 'Issue created'.
  created_at            TEXT NOT NULL, -- UTC RFC3339 event time; example '2026-11-29T08:00:00Z'.
  CONSTRAINT uq_issue_activities_issue_id_seq UNIQUE (issue_id, seq),
  CONSTRAINT chk_issue_activities_seq CHECK (seq >= 1),
  CONSTRAINT fk_issue_activities_issue_id FOREIGN KEY (issue_id) REFERENCES issues(id) ON DELETE CASCADE
);
-- Immutable agent configuration captured for a native run; example {"run_id":"run-1","agent_id":1,"configuration":{"username":"emma"}}.
CREATE TABLE agent_run_snapshots (
  id                    INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal relational key; example 1.
  run_id                TEXT NOT NULL, -- Existing native turn ID; example 'run-1'.
  agent_id              INTEGER NOT NULL, -- Internal agent key; example 1.
  configuration         TEXT NOT NULL, -- Immutable profile JSON; example {"id":"00000000-0000-4000-8000-000000000001","username":"emma"}; id is the public agent ID and username is its mention name.
  created_at            TEXT NOT NULL, -- UTC RFC3339 snapshot time; example '2026-11-29T08:00:00Z'.
  CONSTRAINT uq_agent_run_snapshots_run_id_agent_id UNIQUE (run_id, agent_id),
  CONSTRAINT chk_agent_run_snapshots_configuration CHECK (json_valid(configuration)),
  CONSTRAINT fk_agent_run_snapshots_run_id FOREIGN KEY (run_id) REFERENCES turns(id) ON DELETE RESTRICT,
  CONSTRAINT fk_agent_run_snapshots_agent_id FOREIGN KEY (agent_id) REFERENCES agents(id) ON DELETE RESTRICT
);
