-- Delivery module: deliveries and delivery_events only.
--
-- A delivery is one row. The GROUP row of an execution attempt holds the
-- reviewed plan and the Director's acceptance; its REPOSITORY rows are the
-- per-repository deliveries. The dependency gates a repository waits on and
-- the idempotent operations it ran are stored on its row as JSON, keyed by the
-- upstream delivery and by operation kind, because they are read and written
-- with the repository delivery and are never queried across deliveries.
CREATE TABLE deliveries (
  id                      INTEGER PRIMARY KEY AUTOINCREMENT,
  uid                     VARCHAR(64) NOT NULL,
  kind                    TEXT NOT NULL,
  group_id                INTEGER REFERENCES deliveries(id) ON DELETE RESTRICT,
  attempt_id              INTEGER REFERENCES execution_attempts(id) ON DELETE RESTRICT,
  issue_id                INTEGER REFERENCES issues(id) ON DELETE RESTRICT,
  repository_id           TEXT REFERENCES repositories(id) ON DELETE RESTRICT,
  status                  TEXT NOT NULL,
  version                 INTEGER NOT NULL DEFAULT 1,
  policy                  TEXT,
  plan_revision           TEXT,
  plan                    TEXT,
  remote_authorization    TEXT,
  dependency_confirmed_at TEXT,
  accept_note             TEXT,
  accepted_at             TEXT,
  path                    TEXT,
  stage                   INTEGER,
  base_commit             TEXT,
  snapshot_commit         TEXT,
  patch_sha256            TEXT,
  target_branch           TEXT,
  delivery_branch         TEXT,
  recovery_class          TEXT,
  recovery_revision       INTEGER,
  failure_reason          TEXT,
  next_action             TEXT,
  patch_path              TEXT,
  delivery_commit         TEXT,
  pr_number               INTEGER,
  pr_url                  TEXT,
  pr_head                 TEXT,
  ci_status               TEXT,
  approval_status         TEXT,
  protection_status       TEXT,
  merge_authorized_head   TEXT,
  merged_commit           TEXT,
  next_check_at           TEXT,
  gates                   TEXT NOT NULL DEFAULT '[]',
  operations              TEXT NOT NULL DEFAULT '{}',
  created_at              TEXT NOT NULL,
  updated_at              TEXT NOT NULL,
  completed_at            TEXT,
  CONSTRAINT uq_deliveries_uid UNIQUE (uid),
  CONSTRAINT chk_deliveries_version CHECK (version > 0),
  CONSTRAINT chk_deliveries_gates CHECK (json_valid(gates) AND json_type(gates) = 'array'),
  CONSTRAINT chk_deliveries_operations CHECK (json_valid(operations) AND json_type(operations) = 'object'),
  CONSTRAINT chk_deliveries_group CHECK (kind <> 'GROUP' OR (
    group_id IS NULL AND attempt_id IS NOT NULL AND issue_id IS NOT NULL AND repository_id IS NULL AND policy IN ('KEEP_ISOLATED', 'EXPORT_PATCHES', 'LOCAL_COMMITS', 'PULL_REQUESTS')
    AND plan_revision IS NOT NULL AND json_valid(plan) AND remote_authorization IN ('NONE', 'PUSH_AND_DRAFT_PR') AND accept_note IS NOT NULL
    AND status IN ('PLANNED', 'PENDING', 'RUNNING', 'PARTIAL_SUCCESS', 'BLOCKED', 'FAILED', 'COMPLETED'))),
  CONSTRAINT chk_deliveries_repository CHECK (kind <> 'REPOSITORY' OR (
    group_id IS NOT NULL AND attempt_id IS NULL AND issue_id IS NULL AND repository_id IS NOT NULL AND path IS NOT NULL AND stage >= 0
    AND base_commit IS NOT NULL AND snapshot_commit IS NOT NULL AND patch_sha256 IS NOT NULL AND target_branch IS NOT NULL AND delivery_branch IS NOT NULL
    AND status IN ('PENDING', 'PREPARING', 'COMMITTING', 'PUSHING', 'PR_OPEN', 'VERIFYING', 'READY_TO_MERGE', 'MERGING', 'COMPLETED', 'BLOCKED', 'FAILED')
    AND recovery_class IN ('NONE', 'RETRYABLE', 'WAITING', 'REVIEW_REQUIRED') AND recovery_revision >= 0
    AND failure_reason IS NOT NULL AND next_action IS NOT NULL AND patch_path IS NOT NULL AND delivery_commit IS NOT NULL
    AND pr_number IS NOT NULL AND pr_url IS NOT NULL AND pr_head IS NOT NULL AND ci_status IS NOT NULL AND approval_status IS NOT NULL
    AND protection_status IS NOT NULL AND merge_authorized_head IS NOT NULL AND merged_commit IS NOT NULL)),
  CONSTRAINT chk_deliveries_kind CHECK (kind IN ('GROUP', 'REPOSITORY'))
);
CREATE UNIQUE INDEX uq_deliveries_attempt_id ON deliveries(attempt_id) WHERE kind = 'GROUP';
CREATE INDEX idx_deliveries_issue_id_attempt_id ON deliveries(issue_id, attempt_id DESC) WHERE kind = 'GROUP';
CREATE INDEX idx_deliveries_group_status ON deliveries(status) WHERE kind = 'GROUP';
CREATE UNIQUE INDEX uq_deliveries_group_id_repository_id ON deliveries(group_id, repository_id) WHERE kind = 'REPOSITORY';
CREATE INDEX idx_deliveries_group_id_stage_path ON deliveries(group_id, stage, path) WHERE kind = 'REPOSITORY';
CREATE INDEX idx_deliveries_next_check_at ON deliveries(next_check_at) WHERE next_check_at IS NOT NULL;

INSERT INTO deliveries(uid, kind, attempt_id, issue_id, status, version, policy, plan_revision, plan, remote_authorization,
    dependency_confirmed_at, accept_note, accepted_at, created_at, updated_at, completed_at)
  SELECT uid, 'GROUP', attempt_id, issue_id, status, version, policy, plan_revision, plan, remote_authorization,
    dependency_confirmed_at, accept_note, accepted_at, created_at, updated_at, completed_at
  FROM delivery_groups ORDER BY id;

INSERT INTO deliveries(uid, kind, group_id, repository_id, status, version, path, stage, base_commit, snapshot_commit, patch_sha256,
    target_branch, delivery_branch, recovery_class, recovery_revision, failure_reason, next_action, patch_path, delivery_commit,
    pr_number, pr_url, pr_head, ci_status, approval_status, protection_status, merge_authorized_head, merged_commit,
    next_check_at, gates, operations, created_at, updated_at, completed_at)
  SELECT r.uid, 'REPOSITORY', (SELECT d.id FROM deliveries d JOIN delivery_groups g ON g.uid = d.uid WHERE g.id = r.group_id),
    r.repository_id, r.status, r.version, r.path, r.stage, r.base_commit, r.snapshot_commit, r.patch_sha256,
    r.target_branch, r.delivery_branch, r.recovery_class, r.recovery_revision, r.failure_reason, r.next_action, r.patch_path,
    r.delivery_commit, r.pr_number, r.pr_url, r.pr_head, r.ci_status, r.approval_status, r.protection_status,
    r.merge_authorized_head, r.merged_commit, r.next_check_at,
    coalesce((SELECT json_group_array(json_object('upstream', u.uid, 'kind', t.kind, 'status', t.status, 'module', t.module,
        'version', t.version, 'detail', t.detail, 'checkedAt', coalesce(t.checked_at, '')))
      FROM (SELECT * FROM delivery_gates ORDER BY id) t JOIN repository_deliveries u ON u.id = t.upstream_id
      WHERE t.downstream_id = r.id), '[]'),
    coalesce((SELECT json_group_object(o.kind, json_object('idempotencyKey', o.idempotency_key, 'status', o.status,
        'intent', json(o.intent), 'result', json(o.result), 'error', o.error, 'attempts', o.attempts,
        'createdAt', o.created_at, 'updatedAt', o.updated_at))
      FROM (SELECT * FROM delivery_operations ORDER BY id) o WHERE o.delivery_id = r.id), '{}'),
    r.created_at, r.updated_at, r.completed_at
  FROM repository_deliveries r ORDER BY r.id;

CREATE TABLE delivery_events_rebuilt (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  group_id    INTEGER NOT NULL REFERENCES deliveries(id) ON DELETE RESTRICT,
  delivery_id INTEGER REFERENCES deliveries(id) ON DELETE RESTRICT,
  seq         INTEGER NOT NULL,
  kind        TEXT NOT NULL,
  status      TEXT NOT NULL DEFAULT '',
  actor       TEXT NOT NULL,
  summary     TEXT NOT NULL,
  created_at  TEXT NOT NULL,
  CONSTRAINT uq_delivery_events_group_id_seq UNIQUE (group_id, seq),
  CONSTRAINT chk_delivery_events_actor CHECK (actor IN ('DIRECTOR', 'RUNTIME', 'PROVIDER'))
);
INSERT INTO delivery_events_rebuilt(id, group_id, delivery_id, seq, kind, status, actor, summary, created_at)
  SELECT e.id,
    (SELECT d.id FROM deliveries d JOIN delivery_groups g ON g.uid = d.uid WHERE g.id = e.group_id),
    (SELECT d.id FROM deliveries d JOIN repository_deliveries r ON r.uid = d.uid WHERE r.id = e.delivery_id),
    e.seq, e.kind, e.status, e.actor, e.summary, e.created_at
  FROM delivery_events e ORDER BY e.id;

DROP TABLE delivery_events;
DROP TABLE delivery_gates;
DROP TABLE delivery_operations;
DROP TABLE repository_deliveries;
DROP TABLE delivery_groups;
ALTER TABLE delivery_events_rebuilt RENAME TO delivery_events;
