-- Projects and repositories get an internal integer key and a public uid, as
-- agents, issues, executions and deliveries have (DB-15). Their text primary
-- keys were generated identifiers that every table and the frontend repeated;
-- the integer is now the relational key and the old value becomes the uid, so
-- every public identifier, and every JSON document that names a project or a
-- repository (project sources, delivery dependencies, issue records,
-- execution checkpoints), stays valid without being rewritten.
--
-- Not changed, on purpose: repositories.canonical_id (an external identifier,
-- the normalized remote URL or checkout path), roles.name, harness_settings.harness,
-- global_knowledge(kind, name) and role_skill_preferences (business keys), and
-- the identifiers of execution participants, sessions and turns, reviews and
-- messages, which the runtime mints and hands to native processes and MCP calls.

-- 1. The tables that carry the new keys.
CREATE TABLE repositories_rebuilt (
  id           INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal relational key; example 1.
  uid          VARCHAR(64) NOT NULL, -- Stable public repository ID; example '6f1c2b9e-3d52-4c1a-9d57-0a1b2c3d4e5f'.
  canonical_id TEXT NOT NULL, -- Normalized remote URL, else absolute path of the primary checkout; example 'github.com/acme/api'.
  name         TEXT NOT NULL, -- Display name; example 'api'.
  local_path   TEXT NOT NULL DEFAULT '', -- Checkout on this machine; empty until one is chosen, example '/work/api'.
  created_at   TEXT NOT NULL, -- UTC RFC3339 registration time; example '2026-12-01T08:00:00Z'.
  CONSTRAINT uq_repositories_uid UNIQUE (uid),
  CONSTRAINT uq_repositories_canonical_id UNIQUE (canonical_id)
);

CREATE TABLE projects_rebuilt (
  id                    INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal relational key; example 1.
  uid                   VARCHAR(64) NOT NULL, -- Stable public project ID; example '2b7a9c1e-5d34-4e8f-8a10-3c4d5e6f7a8b'.
  name                  TEXT NOT NULL, -- Display name; example 'Antra'.
  description           TEXT NOT NULL DEFAULT '', -- What the project is; empty string means none.
  created_at            TEXT NOT NULL, -- UTC RFC3339 creation time; example '2026-12-01T08:00:00Z'.
  default_repository_id INTEGER, -- Primary repository key; NULL when none is chosen, otherwise example 1.
  knowledge             TEXT NOT NULL DEFAULT '{}', -- Selected knowledge pack per scope; keys and values are free text; example {"pack":"engineering"}.
  issue_prefix          TEXT NOT NULL DEFAULT '', -- Prefix of the project's issue keys; empty until set; example 'AEP'.
  profile               TEXT NOT NULL DEFAULT '{}', -- Project description given to agents; keys application, architecture, languages, frameworks, storage, capabilities, exclude and instructions; example {"languages":"Go","storage":"SQLite"}.
  sources               TEXT NOT NULL DEFAULT '{}', -- Reference links by category; example {"docs":["https://example.com/spec"]}.
  tools                 TEXT NOT NULL DEFAULT '{}', -- Per tool name: whether agents may use it and how; example {"github":{"enabled":true,"notes":"PRs only"}}.
  environments          TEXT NOT NULL DEFAULT '[]', -- Deployment environments as name, access, target and tools; example [{"name":"staging","access":"read","target":"https://staging.example.com","tools":"logs"}].
  delivery_policy       TEXT NOT NULL DEFAULT 'KEEP_ISOLATED', -- Policy the acceptance dialog preselects; it authorizes nothing by itself; example 'PULL_REQUESTS'.
  delivery_dependencies TEXT NOT NULL DEFAULT '[]', -- Which linked repositories build on others: upstream and downstream repository uids, gate kinds, Go module and version; example [{"upstream":"repo-1","downstream":"repo-2","kinds":["UPSTREAM_MERGE"],"module":"","version":""}].
  CONSTRAINT uq_projects_uid UNIQUE (uid),
  CONSTRAINT fk_projects_default_repository_id FOREIGN KEY (default_repository_id) REFERENCES repositories(id) ON DELETE RESTRICT,
  CONSTRAINT chk_projects_knowledge CHECK (json_valid(knowledge)),
  CONSTRAINT chk_projects_profile CHECK (json_valid(profile)),
  CONSTRAINT chk_projects_sources CHECK (json_valid(sources)),
  CONSTRAINT chk_projects_tools CHECK (json_valid(tools)),
  CONSTRAINT chk_projects_environments CHECK (json_valid(environments)),
  CONSTRAINT chk_projects_delivery_policy CHECK (delivery_policy IN ('KEEP_ISOLATED', 'EXPORT_PATCHES', 'LOCAL_COMMITS', 'PULL_REQUESTS')),
  CONSTRAINT chk_projects_delivery_dependencies CHECK (json_valid(delivery_dependencies))
);

CREATE TABLE project_repositories_rebuilt (
  project_id    INTEGER NOT NULL, -- Linked project key; example 1.
  repository_id INTEGER NOT NULL, -- Linked repository key; example 1.
  created_at    TEXT NOT NULL, -- UTC RFC3339 link time; example '2026-12-01T08:00:00Z'.
  CONSTRAINT pk_project_repositories PRIMARY KEY (project_id, repository_id),
  CONSTRAINT fk_project_repositories_project_id FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE RESTRICT,
  CONSTRAINT fk_project_repositories_repository_id FOREIGN KEY (repository_id) REFERENCES repositories(id) ON DELETE RESTRICT
);

CREATE TABLE issues_rebuilt (
  id               INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal relational key; example 1.
  uid              VARCHAR(64) NOT NULL, -- Stable public UUID; example '00000000-0000-4000-8000-000000000002'.
  issue_key        TEXT NOT NULL DEFAULT '', -- Human-facing project key; example 'AEP-12'.
  project_id       INTEGER, -- Optional project key; NULL when unlinked, otherwise example 1.
  title            TEXT NOT NULL DEFAULT '', -- Issue title; example 'Add retry handling'.
  description      TEXT NOT NULL DEFAULT '', -- Issue details; empty string means none.
  assignee_id      INTEGER, -- Optional internal agent key; NULL when unassigned, otherwise example 1.
  reviewer_id      INTEGER, -- Optional internal reviewer key; NULL when unassigned, otherwise example 2.
  repository_id    INTEGER, -- Optional repository key; NULL when unlinked, otherwise example 1.
  priority         TEXT NOT NULL DEFAULT 'NO_PRIORITY', -- UPPER_SNAKE_CASE priority; example 'HIGH'.
  status           TEXT NOT NULL DEFAULT 'BACKLOG', -- UPPER_SNAKE_CASE lifecycle; example 'IN_PROGRESS'.
  revision         INTEGER NOT NULL DEFAULT 1, -- Optimistic concurrency version; example 1.
  created_at       TEXT NOT NULL, -- UTC RFC3339 creation time; example '2026-11-29T08:00:00Z'.
  updated_at       TEXT NOT NULL, -- UTC RFC3339 update time; example '2026-11-29T08:05:00Z'.
  record           TEXT NOT NULL, -- Frontend compatibility JSON; example {"id":"00000000-0000-4000-8000-000000000002","status":"TODO"}; id is the public issue ID and status is its lifecycle.
  workspace_policy TEXT NOT NULL DEFAULT 'ISOLATED', -- Where the work runs, ISOLATED worktree or CURRENT checkout; example 'ISOLATED'.
  commit_policy    TEXT NOT NULL DEFAULT 'ALLOW_COMMITS', -- Whether agents may commit, NO_COMMITS or ALLOW_COMMITS; example 'ALLOW_COMMITS'.
  CONSTRAINT uq_issues_uid UNIQUE (uid),
  CONSTRAINT chk_issues_priority CHECK (priority IN ('URGENT', 'HIGH', 'MEDIUM', 'LOW', 'LOWEST', 'NO_PRIORITY')),
  CONSTRAINT chk_issues_status CHECK (status IN ('BACKLOG', 'TODO', 'IN_PROGRESS', 'IN_REVIEW', 'DONE')),
  CONSTRAINT chk_issues_revision CHECK (revision > 0),
  CONSTRAINT chk_issues_record CHECK (json_valid(record)),
  CONSTRAINT chk_issues_workspace_policy CHECK (workspace_policy IN ('ISOLATED', 'CURRENT')),
  CONSTRAINT chk_issues_commit_policy CHECK (commit_policy IN ('NO_COMMITS', 'ALLOW_COMMITS')),
  CONSTRAINT fk_issues_project_id FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE RESTRICT,
  CONSTRAINT fk_issues_assignee_id FOREIGN KEY (assignee_id) REFERENCES agents(id) ON DELETE RESTRICT,
  CONSTRAINT fk_issues_reviewer_id FOREIGN KEY (reviewer_id) REFERENCES agents(id) ON DELETE RESTRICT,
  CONSTRAINT fk_issues_repository_id FOREIGN KEY (repository_id) REFERENCES repositories(id) ON DELETE RESTRICT
);

CREATE TABLE chat_conversations_rebuilt (
  id             INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal conversation key; example 1.
  agent_id       INTEGER, -- Team agent key; NULL for a harness console, otherwise example 1.
  harness        TEXT, -- Harness console, CLAUDE or CODEX; NULL for an agent conversation, otherwise example 'CODEX'.
  project_id     INTEGER, -- Project scope key; NULL outside any project, otherwise example 1.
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

CREATE TABLE desktop_settings_rebuilt (
  id                  INTEGER PRIMARY KEY, -- Singleton key; example 1.
  budget_cents        INTEGER NOT NULL DEFAULT 0, -- Estimated cost budget per issue in USD cents; 0 means no budget; example 1000.
  budget_enforcement  TEXT NOT NULL DEFAULT 'WARN', -- WARN records and shows when the budget is passed, HARD stops before the next turn; example 'HARD'.
  native_profile      TEXT NOT NULL DEFAULT 'NATIVE', -- NATIVE leaves the harness as configured, LEAN starts Claude with only this app's MCP server; example 'LEAN'.
  knowledge_loading   TEXT NOT NULL DEFAULT 'MANIFEST_FIRST', -- What a new native session is given up front, MANIFEST_FIRST or FULL_BOOTSTRAP; example 'MANIFEST_FIRST'.
  selected_project_id INTEGER, -- Project the Director last selected; NULL means every project; example 1.
  CONSTRAINT chk_desktop_settings_singleton CHECK (id = 1),
  CONSTRAINT chk_desktop_settings_budget_cents CHECK (budget_cents >= 0),
  CONSTRAINT chk_desktop_settings_budget_enforcement CHECK (budget_enforcement IN ('WARN', 'HARD')),
  CONSTRAINT chk_desktop_settings_native_profile CHECK (native_profile IN ('NATIVE', 'LEAN')),
  CONSTRAINT chk_desktop_settings_knowledge_loading CHECK (knowledge_loading IN ('MANIFEST_FIRST', 'FULL_BOOTSTRAP')),
  CONSTRAINT fk_desktop_settings_selected_project_id FOREIGN KEY (selected_project_id) REFERENCES projects(id) ON DELETE SET NULL
);

CREATE TABLE repository_deliveries_rebuilt (
  id INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key; example 1.
  uid VARCHAR(64) NOT NULL, -- Public UUID; example '0c5f9c3e-3d6b-4d39-8b9a-2b1d3c9f7a11'.
  group_id INTEGER NOT NULL, -- Owning group; example 1.
  repository_id INTEGER NOT NULL, -- Linked repository key; example 1.
  path TEXT NOT NULL, -- Checkout path the delivery is made from; example '/work/api'.
  stage INTEGER NOT NULL, -- Zero-based dependency level in the reviewed plan; repositories of one level are independent; example 0.
  base_commit TEXT NOT NULL, -- Commit the execution started from; example '8a1b…'.
  snapshot_commit TEXT NOT NULL, -- Reviewed snapshot commit; never rewritten; example '3f1a…'.
  patch_sha256 TEXT NOT NULL, -- SHA-256 of the reviewed patch, checked before every operation; example 'ab12…'.
  target_branch TEXT NOT NULL, -- Branch the change is meant for; example 'main'.
  delivery_branch TEXT NOT NULL, -- Dedicated branch the reviewed change is committed to; example 'delivery/aep-12-a3-api'.
  status TEXT NOT NULL, -- Repository delivery lifecycle; example 'READY_TO_MERGE'.
  recovery_class TEXT NOT NULL DEFAULT 'NONE', -- What a FAILED or BLOCKED delivery needs; example 'RETRYABLE'.
  recovery_revision INTEGER NOT NULL DEFAULT 0, -- Increases with every recorded failure, block and retry; a retry must name the current one; example 2.
  failure_reason TEXT NOT NULL DEFAULT '', -- Sanitized cause of FAILED or BLOCKED; empty otherwise; example 'The remote rejected the push.'.
  next_action TEXT NOT NULL DEFAULT '', -- What the Director can do next; empty means nothing; example 'Retry after restoring network access.'.
  patch_path TEXT NOT NULL DEFAULT '', -- Exported patch file; empty until exported; example '/data/evidence/deliveries/7b0c/api.patch'.
  delivery_commit TEXT NOT NULL DEFAULT '', -- Commit on the delivery branch; empty until committed; example 'c7d2…'.
  pr_number INTEGER NOT NULL DEFAULT 0, -- Provider pull request number; 0 until opened; example 57.
  pr_url TEXT NOT NULL DEFAULT '', -- Provider pull request URL; empty until opened; example 'https://github.com/org/api/pull/57'.
  pr_head TEXT NOT NULL DEFAULT '', -- Exact pull request head last observed; empty until observed; example 'c7d2…'.
  ci_status TEXT NOT NULL DEFAULT 'UNKNOWN', -- Checks reported for pr_head: PASSED, FAILED, PENDING, NONE or UNKNOWN; example 'PASSED'.
  approval_status TEXT NOT NULL DEFAULT 'UNKNOWN', -- Required approvals for pr_head; example 'SATISFIED'.
  protection_status TEXT NOT NULL DEFAULT 'UNKNOWN', -- Branch protection for pr_head; example 'SATISFIED'.
  merge_authorized_head TEXT NOT NULL DEFAULT '', -- Exact pull request head the Director authorized to merge; empty until authorized; example 'c7d2…'.
  merged_commit TEXT NOT NULL DEFAULT '', -- Merge commit reported by the provider; empty until merged; example 'd41e…'.
  next_check_at TEXT, -- UTC time the provider is read again; NULL when nothing is awaited.
  version INTEGER NOT NULL DEFAULT 1, -- Compare-and-swap version; example 3.
  created_at TEXT NOT NULL, -- UTC RFC3339 creation time; example '2026-12-06T09:00:00Z'.
  updated_at TEXT NOT NULL, -- UTC time of the last change; example '2026-12-06T09:05:00Z'.
  completed_at TEXT, -- UTC time the policy was satisfied; NULL until then.
  CONSTRAINT uq_repository_deliveries_uid UNIQUE(uid),
  CONSTRAINT uq_repository_deliveries_group_id_repository_id UNIQUE(group_id, repository_id),
  CONSTRAINT fk_repository_deliveries_group_id FOREIGN KEY(group_id) REFERENCES delivery_groups(id) ON DELETE RESTRICT,
  CONSTRAINT fk_repository_deliveries_repository_id FOREIGN KEY(repository_id) REFERENCES repositories(id) ON DELETE RESTRICT,
  CONSTRAINT chk_repository_deliveries_status CHECK(status IN ('PENDING','PREPARING','COMMITTING','PUSHING','PR_OPEN','VERIFYING','READY_TO_MERGE','MERGING','COMPLETED','BLOCKED','FAILED')),
  CONSTRAINT chk_repository_deliveries_recovery_class CHECK(recovery_class IN ('NONE','RETRYABLE','WAITING','REVIEW_REQUIRED')),
  CONSTRAINT chk_repository_deliveries_stage CHECK(stage >= 0),
  CONSTRAINT chk_repository_deliveries_version CHECK(version > 0)
);

-- 2. Copy the rows. The old text key becomes the uid, and every reference is
-- translated through it. A reference to a row that does not exist leaves a NULL
-- (or fails a NOT NULL column and stops the upgrade) instead of being dropped.
INSERT INTO repositories_rebuilt(uid, canonical_id, name, local_path, created_at)
  SELECT id, canonical_id, name, local_path, created_at FROM repositories ORDER BY rowid;

INSERT INTO projects_rebuilt(uid, name, description, created_at, default_repository_id, knowledge, issue_prefix, profile, sources, tools, environments, delivery_policy, delivery_dependencies)
  SELECT p.id, p.name, p.description, p.created_at,
         (SELECT r.id FROM repositories_rebuilt r WHERE r.uid = p.default_repository_id),
         p.knowledge, p.issue_prefix, p.profile, p.sources, p.tools, p.environments, p.delivery_policy, p.delivery_dependencies
  FROM projects p ORDER BY p.rowid;

INSERT INTO project_repositories_rebuilt(project_id, repository_id, created_at)
  SELECT (SELECT p.id FROM projects_rebuilt p WHERE p.uid = l.project_id),
         (SELECT r.id FROM repositories_rebuilt r WHERE r.uid = l.repository_id), l.created_at
  FROM project_repositories l;

INSERT INTO issues_rebuilt(id, uid, issue_key, project_id, title, description, assignee_id, reviewer_id, repository_id, priority, status, revision, created_at, updated_at, record, workspace_policy, commit_policy)
  SELECT i.id, i.uid, i.issue_key,
         (SELECT p.id FROM projects_rebuilt p WHERE p.uid = i.project_id),
         i.title, i.description, i.assignee_id, i.reviewer_id,
         (SELECT r.id FROM repositories_rebuilt r WHERE r.uid = i.repository_id),
         i.priority, i.status, i.revision, i.created_at, i.updated_at, i.record, i.workspace_policy, i.commit_policy
  FROM issues i;

INSERT INTO chat_conversations_rebuilt(id, agent_id, harness, project_id, repository_dir, last_session, created_at, updated_at)
  SELECT c.id, c.agent_id, c.harness,
         (SELECT p.id FROM projects_rebuilt p WHERE p.uid = c.project_id),
         c.repository_dir, c.last_session, c.created_at, c.updated_at
  FROM chat_conversations c;

INSERT INTO desktop_settings_rebuilt(id, budget_cents, budget_enforcement, native_profile, knowledge_loading, selected_project_id)
  SELECT d.id, d.budget_cents, d.budget_enforcement, d.native_profile, d.knowledge_loading,
         (SELECT p.id FROM projects_rebuilt p WHERE p.uid = d.selected_project_id)
  FROM desktop_settings d;

INSERT INTO repository_deliveries_rebuilt(id, uid, group_id, repository_id, path, stage, base_commit, snapshot_commit, patch_sha256, target_branch, delivery_branch, status, recovery_class, recovery_revision, failure_reason, next_action, patch_path, delivery_commit, pr_number, pr_url, pr_head, ci_status, approval_status, protection_status, merge_authorized_head, merged_commit, next_check_at, version, created_at, updated_at, completed_at)
  SELECT d.id, d.uid, d.group_id,
         (SELECT r.id FROM repositories_rebuilt r WHERE r.uid = d.repository_id),
         d.path, d.stage, d.base_commit, d.snapshot_commit, d.patch_sha256, d.target_branch, d.delivery_branch, d.status, d.recovery_class, d.recovery_revision, d.failure_reason, d.next_action, d.patch_path, d.delivery_commit, d.pr_number, d.pr_url, d.pr_head, d.ci_status, d.approval_status, d.protection_status, d.merge_authorized_head, d.merged_commit, d.next_check_at, d.version, d.created_at, d.updated_at, d.completed_at
  FROM repository_deliveries d;

-- 3. Replace the old tables.
DROP TABLE repository_deliveries;
DROP TABLE desktop_settings;
DROP TABLE chat_conversations;
DROP TABLE issues;
DROP TABLE project_repositories;
DROP TABLE projects;
DROP TABLE repositories;

ALTER TABLE repositories_rebuilt RENAME TO repositories;
ALTER TABLE projects_rebuilt RENAME TO projects;
ALTER TABLE project_repositories_rebuilt RENAME TO project_repositories;
ALTER TABLE issues_rebuilt RENAME TO issues;
ALTER TABLE chat_conversations_rebuilt RENAME TO chat_conversations;
ALTER TABLE desktop_settings_rebuilt RENAME TO desktop_settings;
ALTER TABLE repository_deliveries_rebuilt RENAME TO repository_deliveries;

CREATE UNIQUE INDEX uq_chat_conversations_scope
  ON chat_conversations(ifnull(agent_id, 0), ifnull(harness, ''), ifnull(project_id, 0));
CREATE INDEX idx_repository_deliveries_group_id_stage_path ON repository_deliveries(group_id, stage, path);
CREATE INDEX idx_repository_deliveries_next_check_at ON repository_deliveries(next_check_at) WHERE next_check_at IS NOT NULL;
