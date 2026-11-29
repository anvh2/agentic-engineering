-- All timestamps are UTC RFC3339 text; UIDs are stable strings; internal IDs are integers.
CREATE TABLE agents (
  id                    INTEGER PRIMARY KEY AUTOINCREMENT,
  uid VARCHAR(64) NOT NULL UNIQUE,
  status                TEXT NOT NULL DEFAULT 'ACTIVE' CHECK (status IN ('ACTIVE', 'INACTIVE')),
  username              TEXT NOT NULL UNIQUE,
  name                  TEXT NOT NULL,
  role                  TEXT NOT NULL,
  harness               TEXT NOT NULL,
  model                 TEXT NOT NULL DEFAULT '',
  knowledge_root        TEXT NOT NULL DEFAULT '',
  languages             TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(languages)),
  assigned              TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(assigned)),
  configuration         TEXT NOT NULL CHECK (json_valid(configuration)),
  updated_at            TEXT NOT NULL
);

CREATE TABLE issues (
  id                    INTEGER PRIMARY KEY AUTOINCREMENT,
  uid VARCHAR(64) NOT NULL UNIQUE,
  issue_key             TEXT NOT NULL DEFAULT '',
  project_id            TEXT REFERENCES projects(id) ON DELETE RESTRICT,
  title                 TEXT NOT NULL DEFAULT '',
  description           TEXT NOT NULL DEFAULT '',
  acceptance_criteria   TEXT NOT NULL DEFAULT '',
  assignee_id           INTEGER REFERENCES agents(id) ON DELETE RESTRICT,
  reviewer_id           INTEGER REFERENCES agents(id) ON DELETE RESTRICT,
  repository_id         TEXT REFERENCES repositories(id) ON DELETE RESTRICT,
  priority              TEXT NOT NULL DEFAULT 'NO_PRIORITY'
                        CHECK (priority IN ('URGENT', 'HIGH', 'MEDIUM', 'LOW', 'LOWEST', 'NO_PRIORITY')),
  status                TEXT NOT NULL DEFAULT 'BACKLOG'
                       CHECK (status IN ('BACKLOG', 'TODO', 'IN_PROGRESS', 'IN_REVIEW', 'DONE')),
  revision              INTEGER NOT NULL DEFAULT 1 CHECK (revision > 0),
  created_at            TEXT NOT NULL,
  updated_at            TEXT NOT NULL,
  record                TEXT NOT NULL CHECK (json_valid(record))
);
-- record is a temporary compatibility payload for the frontend board;
-- relational fields above are independently queryable. Remove only after
-- frontend migration and validated backfill, not in this migration.
CREATE INDEX idx_issues_project_id_status ON issues(project_id, status);
CREATE INDEX idx_issues_assignee_id_status ON issues(assignee_id, status);

CREATE TABLE issue_comments (
  id                    INTEGER PRIMARY KEY AUTOINCREMENT,
  issue_id              INTEGER NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
  seq                   INTEGER NOT NULL CHECK (seq >= 1),
  actor                 TEXT NOT NULL DEFAULT 'Director',
  body                  TEXT NOT NULL,
  created_at            TEXT NOT NULL,
  CONSTRAINT uq_issue_comments_issue_id_seq UNIQUE (issue_id, seq)
);
CREATE INDEX idx_issue_comments_issue_id_created_at ON issue_comments(issue_id, created_at);

CREATE TABLE issue_activities (
  id                    INTEGER PRIMARY KEY AUTOINCREMENT,
  issue_id              INTEGER NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
  seq                   INTEGER NOT NULL CHECK (seq >= 1),
  kind                  TEXT NOT NULL,
  actor                 TEXT NOT NULL,
  summary               TEXT NOT NULL,
  created_at            TEXT NOT NULL,
  CONSTRAINT uq_issue_activities_issue_id_seq UNIQUE (issue_id, seq)
);
CREATE INDEX idx_issue_activities_issue_id_created_at ON issue_activities(issue_id, created_at);

CREATE TABLE agent_run_snapshots (
  id                    INTEGER PRIMARY KEY AUTOINCREMENT,
  run_id                TEXT NOT NULL REFERENCES turns(id) ON DELETE RESTRICT,
  agent_id              INTEGER NOT NULL REFERENCES agents(id) ON DELETE RESTRICT,
  configuration         TEXT NOT NULL CHECK (json_valid(configuration)),
  created_at            TEXT NOT NULL,
  CONSTRAINT uq_agent_run_snapshots_run_id_agent_id UNIQUE (run_id, agent_id)
);
CREATE INDEX idx_agent_run_snapshots_agent_id ON agent_run_snapshots(agent_id);
