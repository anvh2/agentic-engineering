-- Expand/backfill/contract the first desktop persistence draft. Migration 004 is
-- deliberately left immutable because developers may already have opened it.
-- All timestamps are UTC RFC3339 text; IDs are opaque stable strings.
CREATE TABLE agents (
  id              TEXT NOT NULL PRIMARY KEY,
  handle          TEXT NOT NULL UNIQUE,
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
INSERT INTO agents (
  id, handle, name, role, harness, model, knowledge_root,
  languages_json, assigned_json, config_json, updated_at
)
SELECT id,
       COALESCE(json_extract(profile, '$.handle'), id),
       COALESCE(json_extract(profile, '$.name'), ''),
       COALESCE(json_extract(profile, '$.role'), ''),
       COALESCE(json_extract(profile, '$.harness'), ''),
       COALESCE(json_extract(profile, '$.model'), ''),
       COALESCE(json_extract(profile, '$.knowledgeRoot'), ''),
       COALESCE(json_extract(profile, '$.languages'), '[]'),
       COALESCE(json_extract(profile, '$.assigned'), '[]'),
       profile, strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
FROM desktop_agents;
DROP TABLE desktop_agents;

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
INSERT INTO issues (
  id, issue_key, project_id, title, description, acceptance_criteria,
  assignee_id, reviewer_id, repository_id, priority, status, created_at,
  updated_at, record_json
)
SELECT id,
       COALESCE(json_extract(record, '$.issueKey'), ''),
       COALESCE(json_extract(record, '$.project'), ''),
       COALESCE(json_extract(record, '$.title'), ''),
       COALESCE(json_extract(record, '$.description'), ''),
       COALESCE(json_extract(record, '$.criteria'), ''),
       COALESCE(json_extract(record, '$.assignee'), ''),
       COALESCE(json_extract(record, '$.reviewer'), ''),
       COALESCE(json_extract(record, '$.repository'), ''),
       COALESCE(json_extract(record, '$.priority'), 'No priority'),
       COALESCE(json_extract(record, '$.status'), 'Backlog'),
       COALESCE(json_extract(record, '$.createdAt'), strftime('%Y-%m-%dT%H:%M:%fZ','now')),
       strftime('%Y-%m-%dT%H:%M:%fZ','now'), record
FROM desktop_issues;
DROP TABLE desktop_issues;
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
INSERT INTO issue_comments (id, issue_id, seq, body, created_at)
SELECT issues.id || ':import:' || comments.key, issues.id,
       CAST(comments.key AS INTEGER) + 1,
       COALESCE(json_extract(comments.value, '$.body'), ''),
       COALESCE(json_extract(comments.value, '$.at'), issues.created_at)
FROM issues, json_each(issues.record_json, '$.comments') AS comments;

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

ALTER TABLE desktop_agent_snapshots RENAME TO agent_run_snapshots;
ALTER TABLE agent_run_snapshots RENAME COLUMN profile TO configuration_json;
ALTER TABLE agent_run_snapshots ADD COLUMN created_at TEXT NOT NULL DEFAULT '1970-01-01T00:00:00Z';
CREATE INDEX idx_agent_run_snapshots_agent_id ON agent_run_snapshots(agent_id);
