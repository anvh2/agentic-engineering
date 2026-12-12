-- Delivery module: deliveries and delivery_events only.
--
-- A delivery is one row. The GROUP row of an execution attempt holds the
-- reviewed plan and the Director's acceptance; its REPOSITORY rows are the
-- per-repository deliveries. The dependency gates a repository waits on and
-- the idempotent operations it ran are stored on its row as JSON, keyed by the
-- upstream delivery and by operation kind, because they are read and written
-- with the repository delivery and are never queried across deliveries.
-- Example GROUP row {"kind":"GROUP","attempt_id":3,"policy":"LOCAL_COMMITS","status":"RUNNING"}; example
-- REPOSITORY row {"kind":"REPOSITORY","group_id":1,"repository_id":"repo-1","status":"PR_OPEN"}.
CREATE TABLE deliveries (
  id                      INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key; example 1.
  uid                     VARCHAR(64) NOT NULL, -- Public UUID; example '7b0c1f0e-6a6c-4a1e-9a55-6d1d6b4f2f10'.
  kind                    TEXT NOT NULL, -- GROUP or REPOSITORY; it decides which columns are required.
  group_id                INTEGER REFERENCES deliveries(id) ON DELETE RESTRICT, -- Owning GROUP row of a REPOSITORY row; NULL on a GROUP row; example 1.
  attempt_id              INTEGER REFERENCES execution_attempts(id) ON DELETE RESTRICT, -- GROUP: execution attempt it delivers; example 3.
  issue_id                INTEGER REFERENCES issues(id) ON DELETE RESTRICT, -- GROUP: issue of that attempt; example 12.
  repository_id           TEXT REFERENCES repositories(id) ON DELETE RESTRICT, -- REPOSITORY: linked repository; example 'repo-1'.
  status                  TEXT NOT NULL, -- Lifecycle of the row's kind, see the checks below; example 'READY_TO_MERGE'.
  version                 INTEGER NOT NULL DEFAULT 1, -- Compare-and-swap version; example 4.
  policy                  TEXT, -- GROUP: delivery policy chosen at acceptance; example 'EXPORT_PATCHES'.
  plan_revision           TEXT, -- GROUP: SHA-256 of the reviewed plan the Director accepted; example '9f2c'.
  plan                    TEXT, -- GROUP: reviewed plan snapshot with its stages by repository key; example {"stages":[["repo-1"],["repo-2"]]}.
  remote_authorization    TEXT, -- GROUP: NONE, or PUSH_AND_DRAFT_PR when the Director authorized it; merge is never covered.
  dependency_confirmed_at TEXT, -- GROUP: UTC time the Director confirmed the dependency plan; NULL when not confirmed.
  accept_note             TEXT, -- GROUP: the Director's acceptance note, empty when none; example 'Ship it.'.
  accepted_at             TEXT, -- GROUP: UTC time acceptance activated it; NULL while PLANNED.
  path                    TEXT, -- REPOSITORY: checkout the delivery is made from; example '/work/api'.
  stage                   INTEGER, -- REPOSITORY: zero-based dependency level in the plan; example 0.
  base_commit             TEXT, -- REPOSITORY: commit the execution started from; example '8a1b'.
  snapshot_commit         TEXT, -- REPOSITORY: reviewed snapshot commit, never rewritten; example '3f1a'.
  patch_sha256            TEXT, -- REPOSITORY: SHA-256 of the reviewed patch, checked before every operation; example 'ab12'.
  target_branch           TEXT, -- REPOSITORY: branch the change is meant for; example 'main'.
  delivery_branch         TEXT, -- REPOSITORY: branch the reviewed change is committed to; example 'delivery/aep-12-a3-api'.
  recovery_class          TEXT, -- REPOSITORY: what a FAILED or BLOCKED delivery needs, NONE, RETRYABLE, WAITING or REVIEW_REQUIRED.
  recovery_revision       INTEGER, -- REPOSITORY: increases with each failure, block and retry; a retry names the current one; example 2.
  failure_reason          TEXT, -- REPOSITORY: sanitized cause of FAILED or BLOCKED, empty otherwise; example 'The remote rejected the push.'.
  next_action             TEXT, -- REPOSITORY: what the Director can do next, empty for nothing; example 'Retry after restoring network access.'.
  patch_path              TEXT, -- REPOSITORY: exported patch file, empty until exported; example '/data/evidence/api.patch'.
  delivery_commit         TEXT, -- REPOSITORY: commit on the delivery branch, empty until committed; example 'c7d2'.
  pr_number               INTEGER, -- REPOSITORY: pull request number, 0 until opened; example 57.
  pr_url                  TEXT, -- REPOSITORY: pull request URL, empty until opened; example 'https://github.com/example/api/pull/57'.
  pr_head                 TEXT, -- REPOSITORY: exact pull request head last observed, empty until observed; example 'c7d2'.
  ci_status               TEXT, -- REPOSITORY: checks reported for pr_head, PASSED, FAILED, PENDING, NONE or UNKNOWN.
  approval_status         TEXT, -- REPOSITORY: review decision of the pull request; example 'APPROVED'.
  protection_status       TEXT, -- REPOSITORY: whether branch protection allows the merge; example 'UNKNOWN'.
  merge_authorized_head   TEXT, -- REPOSITORY: head the Director authorized to merge, empty until authorized; example 'c7d2'.
  merged_commit           TEXT, -- REPOSITORY: merge commit, empty until merged; example 'e91a'.
  next_check_at           TEXT, -- REPOSITORY: UTC time of the next pull request poll; NULL when not polled.
  gates                   TEXT NOT NULL DEFAULT '[]', -- Dependency gates: upstream delivery uid, kind, status, module, version, detail, checkedAt; example [{"upstream":"0c5f","kind":"UPSTREAM_MERGE","status":"PENDING","module":"","version":"","detail":"","checkedAt":""}].
  operations              TEXT NOT NULL DEFAULT '{}', -- Idempotent operations by kind: idempotencyKey, status, intent, result, error, attempts, createdAt, updatedAt; example {"PUSH":{"idempotencyKey":"k1","status":"SUCCEEDED","intent":{},"result":{},"error":"","attempts":1,"createdAt":"2026-12-12T09:00:00Z","updatedAt":"2026-12-12T09:00:01Z"}}.
  created_at              TEXT NOT NULL, -- UTC RFC3339 creation time; example '2026-12-12T09:00:00Z'.
  updated_at              TEXT NOT NULL, -- UTC time of the last change; example '2026-12-12T09:05:00Z'.
  completed_at            TEXT, -- UTC time the policy was satisfied; NULL until then.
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
-- One group per attempt; serves WHERE attempt_id = ? AND kind = 'GROUP'.
CREATE UNIQUE INDEX uq_deliveries_attempt_id ON deliveries(attempt_id) WHERE kind = 'GROUP';
-- An issue's groups, newest attempt first; serves WHERE issue_id = ? AND kind = 'GROUP' ORDER BY attempt_id DESC.
CREATE INDEX idx_deliveries_issue_id_attempt_id ON deliveries(issue_id, attempt_id DESC) WHERE kind = 'GROUP';
-- Groups to resume; serves WHERE kind = 'GROUP' AND status IN ('PENDING','RUNNING').
CREATE INDEX idx_deliveries_group_status ON deliveries(status) WHERE kind = 'GROUP';
-- One delivery per repository of a group; serves WHERE group_id = ? AND repository_id = ?.
CREATE UNIQUE INDEX uq_deliveries_group_id_repository_id ON deliveries(group_id, repository_id) WHERE kind = 'REPOSITORY';
-- A group's repositories in delivery order; serves WHERE group_id = ? AND kind = 'REPOSITORY' ORDER BY stage, path.
CREATE INDEX idx_deliveries_group_id_stage_path ON deliveries(group_id, stage, path) WHERE kind = 'REPOSITORY';
-- Pull requests due for a poll; serves WHERE next_check_at <= ?.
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

-- Append-only history of a delivery group (renamed to delivery_events below).
-- Example {"group_id":1,"seq":4,"kind":"MERGE_AUTHORIZED","actor":"DIRECTOR"}.
CREATE TABLE delivery_events_rebuilt (
  id          INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key; example 1.
  group_id    INTEGER NOT NULL REFERENCES deliveries(id) ON DELETE RESTRICT, -- Owning GROUP row; example 1.
  delivery_id INTEGER REFERENCES deliveries(id) ON DELETE RESTRICT, -- REPOSITORY row it concerns; NULL for group-wide events.
  seq         INTEGER NOT NULL, -- Position in the group, from 1; example 4.
  kind        TEXT NOT NULL, -- Event type; example 'MERGE_AUTHORIZED'.
  status      TEXT NOT NULL DEFAULT '', -- Status the event moved to, empty when it moved none; example 'READY_TO_MERGE'.
  actor       TEXT NOT NULL, -- DIRECTOR, RUNTIME or PROVIDER.
  summary     TEXT NOT NULL, -- Sanitized description without secrets; example 'Authorized merge of head c7d2.'.
  created_at  TEXT NOT NULL, -- UTC RFC3339 time; example '2026-12-12T09:07:00Z'.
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
