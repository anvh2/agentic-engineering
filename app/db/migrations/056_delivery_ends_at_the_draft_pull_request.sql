-- Delivery ends at the draft pull request. Review, checks and merge belong to
-- the hosting provider, so the application keeps no dependency gates, package
-- or version checks, merge authorization, provider polling or delivery stages.
--
-- A repository delivery that was waiting on the provider (PR_OPEN, VERIFYING,
-- READY_TO_MERGE, MERGING) is COMPLETED: its pull request exists and is on
-- GitHub. One that waited on an upstream gate becomes PENDING and runs on its
-- own. The group status is derived again from its repositories, and an issue
-- whose delivery this completes moves to Done as a finished delivery does.

CREATE TABLE deliveries_rebuilt (
  id INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key; example 1.
  uid VARCHAR(64) NOT NULL, -- Public UUID; example '7b0c1f0e-6a6c-4a1e-9a55-6d1d6b4f2f10'.
  attempt_id INTEGER NOT NULL, -- Execution attempt that owns the delivery; one delivery per attempt; example 3.
  issue_id INTEGER NOT NULL, -- Issue of that attempt, kept for project and issue queries; example 12.
  policy TEXT NOT NULL, -- Delivery policy chosen at acceptance; example 'PULL_REQUESTS'.
  status TEXT NOT NULL, -- Derived from its repository deliveries; PLANNED before acceptance; example 'PARTIAL_SUCCESS'.
  plan_revision TEXT NOT NULL, -- SHA-256 of the reviewed plan the Director accepted; example '9f2c…'.
  plan TEXT NOT NULL, -- Reviewed plan snapshot: subject and the changed repositories with their snapshots and branches; example {"subject":"AEP-12: Retry","repositories":[{"id":"r1","path":"/work/api"}]}.
  remote_authorization TEXT NOT NULL DEFAULT 'NONE', -- Whether the Director authorized push and draft pull requests; example 'PUSH_AND_DRAFT_PR'.
  accept_note TEXT NOT NULL DEFAULT '', -- Director's acceptance note; empty means none.
  version INTEGER NOT NULL DEFAULT 1, -- Compare-and-swap version of the row; example 4.
  created_at TEXT NOT NULL, -- UTC RFC3339 time the plan was stored; example '2026-12-06T09:00:00Z'.
  accepted_at TEXT, -- UTC time acceptance activated the delivery; NULL while PLANNED.
  completed_at TEXT, -- UTC time the policy was satisfied for every repository; NULL until then.
  updated_at TEXT NOT NULL, -- UTC time of the last change; example '2026-12-06T09:05:00Z'.
  CONSTRAINT uq_deliveries_uid UNIQUE(uid),
  CONSTRAINT uq_deliveries_attempt_id UNIQUE(attempt_id),
  CONSTRAINT fk_deliveries_attempt_id FOREIGN KEY(attempt_id) REFERENCES execution_attempts(id) ON DELETE RESTRICT,
  CONSTRAINT fk_deliveries_issue_id FOREIGN KEY(issue_id) REFERENCES issues(id) ON DELETE RESTRICT,
  CONSTRAINT chk_deliveries_policy CHECK(policy IN ('KEEP_ISOLATED','EXPORT_PATCHES','LOCAL_COMMITS','PULL_REQUESTS')),
  CONSTRAINT chk_deliveries_status CHECK(status IN ('PLANNED','PENDING','RUNNING','PARTIAL_SUCCESS','BLOCKED','FAILED','COMPLETED')),
  CONSTRAINT chk_deliveries_remote_authorization CHECK(remote_authorization IN ('NONE','PUSH_AND_DRAFT_PR')),
  CONSTRAINT chk_deliveries_plan CHECK(json_valid(plan)),
  CONSTRAINT chk_deliveries_version CHECK(version > 0)
);

INSERT INTO deliveries_rebuilt(id, uid, attempt_id, issue_id, policy, status, plan_revision, plan, remote_authorization, accept_note,
                               version, created_at, accepted_at, completed_at, updated_at)
  SELECT id, uid, attempt_id, issue_id, policy, status, plan_revision, json_remove(plan, '$.dependencies', '$.stages'), remote_authorization,
         accept_note, version, created_at, accepted_at, completed_at, updated_at
  FROM deliveries ORDER BY id;

CREATE TABLE delivery_repositories_rebuilt (
  id INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key; example 1.
  uid VARCHAR(64) NOT NULL, -- Public UUID; example '0c5f9c3e-3d6b-4d39-8b9a-2b1d3c9f7a11'.
  group_id INTEGER NOT NULL, -- Owning delivery; example 1.
  repository_id INTEGER NOT NULL, -- Linked repository key; example 1.
  path TEXT NOT NULL, -- Checkout path the delivery is made from; example '/work/api'.
  base_commit TEXT NOT NULL, -- Commit the execution started from; example '8a1b…'.
  snapshot_commit TEXT NOT NULL, -- Reviewed snapshot commit; never rewritten; example '3f1a…'.
  patch_sha256 TEXT NOT NULL, -- SHA-256 of the reviewed patch, checked before every operation; example 'ab12…'.
  target_branch TEXT NOT NULL, -- Branch the change is meant for; example 'main'.
  delivery_branch TEXT NOT NULL, -- Dedicated branch the reviewed change is committed to; example 'delivery/aep-12-a3-api'.
  status TEXT NOT NULL, -- Repository delivery lifecycle; COMPLETED once the policy is satisfied, for a pull request when the draft is open; example 'COMPLETED'.
  recovery_class TEXT NOT NULL DEFAULT 'NONE', -- What a FAILED or BLOCKED delivery needs; example 'RETRYABLE'.
  recovery_revision INTEGER NOT NULL DEFAULT 0, -- Increases with every recorded failure, block and retry; a retry must name the current one; example 2.
  failure_reason TEXT NOT NULL DEFAULT '', -- Sanitized cause of FAILED or BLOCKED; empty otherwise; example 'The remote rejected the push.'.
  next_action TEXT NOT NULL DEFAULT '', -- What the Director can do next; empty means nothing; example 'Retry after restoring network access.'.
  patch_path TEXT NOT NULL DEFAULT '', -- Exported patch file; empty until exported; example '/data/evidence/deliveries/7b0c/api.patch'.
  delivery_commit TEXT NOT NULL DEFAULT '', -- Commit on the delivery branch; empty until committed; example 'c7d2…'.
  pr_number INTEGER NOT NULL DEFAULT 0, -- Provider pull request number; 0 until opened; example 57.
  pr_url TEXT NOT NULL DEFAULT '', -- Provider pull request URL; empty until opened; example 'https://github.com/org/api/pull/57'.
  pr_head TEXT NOT NULL DEFAULT '', -- Head of the delivery branch the pull request was opened for; empty until opened; example 'c7d2…'.
  operations TEXT NOT NULL DEFAULT '{}', -- Ledger of external operations by kind; the intent is committed before the call and the outcome after it, so an interrupted operation is reconciled instead of repeated; example {"PUSH":{"status":"SUCCEEDED","intent":{"branch":"delivery/aep-12-a3-api"},"result":{},"error":"","attempts":1,"createdAt":"2026-12-06T09:01:00Z","updatedAt":"2026-12-06T09:01:03Z"}}; kind is EXPORT_PATCH, COMMIT, PUSH or CREATE_PR, status PENDING while the outcome is unknown, then SUCCEEDED or FAILED.
  version INTEGER NOT NULL DEFAULT 1, -- Compare-and-swap version; example 3.
  created_at TEXT NOT NULL, -- UTC RFC3339 creation time; example '2026-12-06T09:00:00Z'.
  updated_at TEXT NOT NULL, -- UTC time of the last change; example '2026-12-06T09:05:00Z'.
  completed_at TEXT, -- UTC time the policy was satisfied; NULL until then.
  CONSTRAINT uq_delivery_repositories_uid UNIQUE(uid),
  CONSTRAINT uq_delivery_repositories_group_id_repository_id UNIQUE(group_id, repository_id),
  CONSTRAINT fk_delivery_repositories_group_id FOREIGN KEY(group_id) REFERENCES deliveries_rebuilt(id) ON DELETE RESTRICT,
  CONSTRAINT fk_delivery_repositories_repository_id FOREIGN KEY(repository_id) REFERENCES repositories(id) ON DELETE RESTRICT,
  CONSTRAINT chk_delivery_repositories_status CHECK(status IN ('PENDING','PREPARING','COMMITTING','PUSHING','COMPLETED','BLOCKED','FAILED')),
  CONSTRAINT chk_delivery_repositories_recovery_class CHECK(recovery_class IN ('NONE','RETRYABLE','REVIEW_REQUIRED')),
  CONSTRAINT chk_delivery_repositories_operations CHECK(json_valid(operations)),
  CONSTRAINT chk_delivery_repositories_version CHECK(version > 0)
);

INSERT INTO delivery_repositories_rebuilt(id, uid, group_id, repository_id, path, base_commit, snapshot_commit, patch_sha256, target_branch,
                                          delivery_branch, status, recovery_class, recovery_revision, failure_reason, next_action, patch_path,
                                          delivery_commit, pr_number, pr_url, pr_head, operations, version, created_at, updated_at, completed_at)
  SELECT id, uid, group_id, repository_id, path, base_commit, snapshot_commit, patch_sha256, target_branch, delivery_branch,
         CASE WHEN status IN ('PR_OPEN','VERIFYING','READY_TO_MERGE','MERGING') THEN 'COMPLETED'
              WHEN status = 'BLOCKED' AND recovery_class = 'WAITING' THEN 'PENDING'
              ELSE status END,
         CASE WHEN recovery_class = 'WAITING' THEN CASE WHEN status = 'BLOCKED' THEN 'NONE' ELSE 'RETRYABLE' END ELSE recovery_class END,
         recovery_revision,
         CASE WHEN status = 'BLOCKED' AND recovery_class = 'WAITING' THEN '' ELSE failure_reason END,
         CASE WHEN status = 'BLOCKED' AND recovery_class = 'WAITING' THEN '' ELSE next_action END,
         patch_path, delivery_commit, pr_number, pr_url, pr_head, json_remove(operations, '$.MERGE'), version, created_at, updated_at,
         CASE WHEN status IN ('PR_OPEN','VERIFYING','READY_TO_MERGE','MERGING') THEN coalesce(completed_at, updated_at) ELSE completed_at END
  FROM delivery_repositories ORDER BY id;

CREATE TABLE delivery_events_rebuilt (
  id INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key; example 1.
  group_id INTEGER NOT NULL, -- Owning delivery; example 1.
  delivery_id INTEGER, -- Repository delivery it concerns; NULL for delivery-wide events.
  seq INTEGER NOT NULL, -- Position in the delivery, from 1; example 4.
  kind TEXT NOT NULL, -- Event type; example 'PR_OPENED'.
  status TEXT NOT NULL DEFAULT '', -- Status the event moved to; empty when it moved none; example 'COMPLETED'.
  actor TEXT NOT NULL, -- DIRECTOR or RUNTIME; example 'DIRECTOR'.
  summary TEXT NOT NULL, -- Sanitized description without secrets; example 'Opened draft pull request #57.'.
  created_at TEXT NOT NULL, -- UTC RFC3339 time; example '2026-12-06T09:07:00Z'.
  CONSTRAINT uq_delivery_events_group_id_seq UNIQUE(group_id, seq),
  CONSTRAINT fk_delivery_events_group_id FOREIGN KEY(group_id) REFERENCES deliveries_rebuilt(id) ON DELETE RESTRICT,
  CONSTRAINT fk_delivery_events_delivery_id FOREIGN KEY(delivery_id) REFERENCES delivery_repositories_rebuilt(id) ON DELETE RESTRICT,
  CONSTRAINT chk_delivery_events_actor CHECK(actor IN ('DIRECTOR','RUNTIME'))
);

INSERT INTO delivery_events_rebuilt(id, group_id, delivery_id, seq, kind, status, actor, summary, created_at)
  SELECT e.id, e.group_id, e.delivery_id, e.seq, e.kind,
         CASE WHEN e.status IN ('PR_OPEN','VERIFYING','READY_TO_MERGE','MERGING') THEN 'COMPLETED' ELSE e.status END,
         CASE WHEN e.actor = 'PROVIDER' THEN 'RUNTIME' ELSE e.actor END, e.summary, e.created_at
  FROM delivery_events e ORDER BY e.id;

CREATE TABLE migration_guard (
  lost_deliveries INTEGER NOT NULL CHECK (lost_deliveries = 0),
  lost_repositories INTEGER NOT NULL CHECK (lost_repositories = 0),
  lost_events INTEGER NOT NULL CHECK (lost_events = 0),
  lost_projects INTEGER NOT NULL CHECK (lost_projects = 0),
  lost_pending_operations INTEGER NOT NULL CHECK (lost_pending_operations = 0)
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
  CONSTRAINT uq_projects_uid UNIQUE (uid),
  CONSTRAINT fk_projects_default_repository_id FOREIGN KEY (default_repository_id) REFERENCES repositories(id) ON DELETE RESTRICT,
  CONSTRAINT chk_projects_knowledge CHECK (json_valid(knowledge)),
  CONSTRAINT chk_projects_profile CHECK (json_valid(profile)),
  CONSTRAINT chk_projects_sources CHECK (json_valid(sources)),
  CONSTRAINT chk_projects_tools CHECK (json_valid(tools)),
  CONSTRAINT chk_projects_environments CHECK (json_valid(environments)),
  CONSTRAINT chk_projects_delivery_policy CHECK (delivery_policy IN ('KEEP_ISOLATED', 'EXPORT_PATCHES', 'LOCAL_COMMITS', 'PULL_REQUESTS'))
);

INSERT INTO projects_rebuilt(id, uid, name, description, created_at, default_repository_id, knowledge, issue_prefix, profile, sources, tools,
                             environments, delivery_policy)
  SELECT id, uid, name, description, created_at, default_repository_id, knowledge, issue_prefix, profile, sources, tools, environments,
         delivery_policy
  FROM projects ORDER BY id;

INSERT INTO migration_guard SELECT
  (SELECT count(*) FROM deliveries) - (SELECT count(*) FROM deliveries_rebuilt),
  (SELECT count(*) FROM delivery_repositories) - (SELECT count(*) FROM delivery_repositories_rebuilt),
  (SELECT count(*) FROM delivery_events) - (SELECT count(*) FROM delivery_events_rebuilt),
  (SELECT count(*) FROM projects) - (SELECT count(*) FROM projects_rebuilt),
  (SELECT count(*) FROM delivery_repositories o, json_each(o.operations) p
     WHERE p.key <> 'MERGE' AND json_extract(p.value, '$.status') = 'PENDING')
   - (SELECT count(*) FROM delivery_repositories_rebuilt o, json_each(o.operations) p WHERE json_extract(p.value, '$.status') = 'PENDING');
DROP TABLE migration_guard;

-- Tell the Director what changed for a repository whose delivery was waiting.
INSERT INTO delivery_events_rebuilt(group_id, delivery_id, seq, kind, status, actor, summary, created_at)
  SELECT r.group_id, r.id,
         (SELECT coalesce(max(seq), 0) FROM delivery_events_rebuilt x WHERE x.group_id = r.group_id)
           + row_number() OVER (PARTITION BY r.group_id ORDER BY r.id),
         'DELIVERY_SIMPLIFIED', r.status, 'RUNTIME',
         CASE WHEN r.status = 'COMPLETED' THEN 'Delivery now ends at the draft pull request. Review, checks and merge are on GitHub.'
              ELSE 'Dependency gates were removed. This repository is delivered on its own.' END,
         strftime('%Y-%m-%dT%H:%M:%SZ', 'now')
  FROM delivery_repositories_rebuilt r JOIN delivery_repositories o ON o.id = r.id
  WHERE r.status <> o.status;

-- The delivery status follows its repositories, as DeriveGroup computes it.
UPDATE deliveries_rebuilt SET status = CASE
    WHEN EXISTS (SELECT 1 FROM delivery_repositories_rebuilt r WHERE r.group_id = deliveries_rebuilt.id AND r.status IN ('PREPARING','COMMITTING','PUSHING')) THEN 'RUNNING'
    WHEN NOT EXISTS (SELECT 1 FROM delivery_repositories_rebuilt r WHERE r.group_id = deliveries_rebuilt.id AND r.status <> 'COMPLETED') THEN 'COMPLETED'
    WHEN EXISTS (SELECT 1 FROM delivery_repositories_rebuilt r WHERE r.group_id = deliveries_rebuilt.id AND r.status IN ('FAILED','BLOCKED'))
         AND EXISTS (SELECT 1 FROM delivery_repositories_rebuilt r WHERE r.group_id = deliveries_rebuilt.id AND r.status = 'COMPLETED') THEN 'PARTIAL_SUCCESS'
    WHEN EXISTS (SELECT 1 FROM delivery_repositories_rebuilt r WHERE r.group_id = deliveries_rebuilt.id AND r.status = 'FAILED') THEN 'FAILED'
    WHEN EXISTS (SELECT 1 FROM delivery_repositories_rebuilt r WHERE r.group_id = deliveries_rebuilt.id AND r.status = 'BLOCKED') THEN 'BLOCKED'
    WHEN EXISTS (SELECT 1 FROM delivery_repositories_rebuilt r WHERE r.group_id = deliveries_rebuilt.id AND r.status = 'COMPLETED') THEN 'RUNNING'
    ELSE 'PENDING' END
  WHERE status <> 'PLANNED' AND status <> 'COMPLETED'
    AND EXISTS (SELECT 1 FROM delivery_repositories_rebuilt r WHERE r.group_id = deliveries_rebuilt.id);
UPDATE deliveries_rebuilt SET completed_at = coalesce(completed_at, updated_at) WHERE status = 'COMPLETED';

INSERT INTO delivery_events_rebuilt(group_id, delivery_id, seq, kind, status, actor, summary, created_at)
  SELECT n.id, NULL, (SELECT coalesce(max(seq), 0) + 1 FROM delivery_events_rebuilt x WHERE x.group_id = n.id),
         'GROUP_COMPLETED', 'COMPLETED', 'RUNTIME', 'The delivery policy is satisfied for every repository.', strftime('%Y-%m-%dT%H:%M:%SZ', 'now')
  FROM deliveries_rebuilt n JOIN deliveries o ON o.id = n.id WHERE n.status = 'COMPLETED' AND o.status <> 'COMPLETED';

-- An issue waiting for a delivery this completes is Done, as at the end of any delivery.
INSERT INTO issue_activities(issue_id, seq, kind, actor, summary, created_at)
  SELECT i.id, (SELECT coalesce(max(seq), 0) + 1 FROM issue_activities a WHERE a.issue_id = i.id), 'STATUS_CHANGED', 'Runtime',
         'IN_REVIEW -> DONE', strftime('%Y-%m-%dT%H:%M:%SZ', 'now')
  FROM issues i WHERE i.status = 'IN_REVIEW' AND i.id IN (
    SELECT n.issue_id FROM deliveries_rebuilt n JOIN deliveries o ON o.id = n.id WHERE n.status = 'COMPLETED' AND o.status <> 'COMPLETED');
UPDATE issues SET status = 'DONE', revision = revision + 1, updated_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now'),
                  record = json_set(record, '$.status', 'DONE')
  WHERE status = 'IN_REVIEW' AND id IN (
    SELECT n.issue_id FROM deliveries_rebuilt n JOIN deliveries o ON o.id = n.id WHERE n.status = 'COMPLETED' AND o.status <> 'COMPLETED');

DROP TABLE delivery_events;
DROP TABLE delivery_repositories;
DROP TABLE deliveries;
DROP TABLE projects;
ALTER TABLE deliveries_rebuilt RENAME TO deliveries;
ALTER TABLE delivery_repositories_rebuilt RENAME TO delivery_repositories;
ALTER TABLE delivery_events_rebuilt RENAME TO delivery_events;
ALTER TABLE projects_rebuilt RENAME TO projects;

CREATE INDEX idx_deliveries_issue_id_attempt_id ON deliveries(issue_id, attempt_id DESC);
CREATE INDEX idx_deliveries_status ON deliveries(status);
CREATE INDEX idx_delivery_repositories_group_id_path ON delivery_repositories(group_id, path);
