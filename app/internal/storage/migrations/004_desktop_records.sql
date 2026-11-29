-- All timestamps are UTC RFC3339 text; IDs are opaque stable strings.
CREATE TABLE agents (
  id              TEXT NOT NULL PRIMARY KEY,
  username          TEXT NOT NULL UNIQUE,
  name            TEXT NOT NULL,
  role            TEXT NOT NULL,
  harness         TEXT NOT NULL,
  model           TEXT NOT NULL DEFAULT '',
  knowledge_root  TEXT NOT NULL DEFAULT '',
  languages_json  TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(languages_json)),
  assigned_json   TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(assigned_json)),
  config_json     TEXT NOT NULL CHECK (json_valid(config_json)),
  updated_at      TEXT NOT NULL
);

CREATE TABLE issues (
  id                   TEXT NOT NULL PRIMARY KEY,
  issue_key            TEXT NOT NULL DEFAULT '',
  project_id           TEXT NOT NULL DEFAULT '',
  title                TEXT NOT NULL DEFAULT '',
  description          TEXT NOT NULL DEFAULT '',
  acceptance_criteria  TEXT NOT NULL DEFAULT '',
  assignee_id          TEXT NOT NULL DEFAULT '',
  reviewer_id          TEXT NOT NULL DEFAULT '',
  repository_id        TEXT NOT NULL DEFAULT '',
  priority             TEXT NOT NULL DEFAULT 'No priority',
  status               TEXT NOT NULL DEFAULT 'Backlog'
                       CHECK (status IN ('Backlog', 'Todo', 'In Progress', 'In Review', 'Done')),
  revision             INTEGER NOT NULL DEFAULT 1 CHECK (revision > 0),
  created_at           TEXT NOT NULL,
  updated_at           TEXT NOT NULL,
  record_json          TEXT NOT NULL CHECK (json_valid(record_json))
);
-- record_json is a temporary compatibility payload for the frontend board;
-- relational fields above are independently queryable. Remove only after
-- frontend migration and validated backfill, not in this migration.
CREATE INDEX idx_issues_project_id_status ON issues(project_id, status);
CREATE INDEX idx_issues_assignee_id_status ON issues(assignee_id, status);

CREATE TABLE issue_comments (
  id          TEXT NOT NULL PRIMARY KEY,
  issue_id    TEXT NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
  seq         INTEGER NOT NULL CHECK (seq >= 1),
  actor       TEXT NOT NULL DEFAULT 'Director',
  body        TEXT NOT NULL,
  created_at  TEXT NOT NULL,
  CONSTRAINT uq_issue_comments_issue_id_seq UNIQUE (issue_id, seq)
);
CREATE INDEX idx_issue_comments_issue_id_created_at ON issue_comments(issue_id, created_at);

CREATE TABLE issue_activities (
  id          TEXT NOT NULL PRIMARY KEY,
  issue_id    TEXT NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
  seq         INTEGER NOT NULL CHECK (seq >= 1),
  kind        TEXT NOT NULL,
  actor       TEXT NOT NULL,
  summary     TEXT NOT NULL,
  created_at  TEXT NOT NULL,
  CONSTRAINT uq_issue_activities_issue_id_seq UNIQUE (issue_id, seq)
);
CREATE INDEX idx_issue_activities_issue_id_created_at ON issue_activities(issue_id, created_at);

CREATE TABLE agent_run_snapshots (
  run_id TEXT NOT NULL,
  agent_id TEXT NOT NULL,
  configuration_json TEXT NOT NULL CHECK (json_valid(configuration_json)),
  created_at TEXT NOT NULL,
  PRIMARY KEY (run_id, agent_id)
);
CREATE INDEX idx_agent_run_snapshots_agent_id ON agent_run_snapshots(agent_id);
