-- Delivery Management: how an accepted execution attempt leaves its isolated workspaces.
-- Acceptance and delivery have independent lifecycles. An attempt owns one group and a group owns one
-- repository delivery per changed repository. Additive: no existing table is rewritten, and executions
-- accepted before this migration simply have no group (their issue is already DONE).

-- The project's default delivery policy and its declared repository dependencies. The default is only a
-- preselection in the acceptance dialog; it never authorizes a remote operation.
ALTER TABLE working_projects ADD COLUMN delivery_policy TEXT NOT NULL DEFAULT 'KEEP_ISOLATED' -- Default policy offered at acceptance; example 'LOCAL_COMMITS'.
  CONSTRAINT chk_working_projects_delivery_policy CHECK(delivery_policy IN ('KEEP_ISOLATED','EXPORT_PATCHES','LOCAL_COMMITS','PULL_REQUESTS'));
ALTER TABLE working_projects ADD COLUMN delivery_dependencies TEXT NOT NULL DEFAULT '[]' -- Declared upstream/downstream repositories by repository key; example [{"upstream":"repo-1","downstream":"repo-2","kinds":["UPSTREAM_MERGE","PACKAGE_PUBLISHED"],"module":"example.com/lib","version":"v1.2.3"}]. Kinds are separate gates.
  CONSTRAINT chk_working_projects_delivery_dependencies CHECK(json_valid(delivery_dependencies));

-- One delivery group per accepted attempt. Example {"uid":"7b0c…","attempt_id":3,"policy":"PULL_REQUESTS","status":"RUNNING"}.
CREATE TABLE delivery_groups (
  id INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key; example 1.
  uid VARCHAR(64) NOT NULL, -- Public UUID; example '7b0c1f0e-6a6c-4a1e-9a55-6d1d6b4f2f10'.
  attempt_id INTEGER NOT NULL, -- Execution attempt that owns the group; one group per attempt; example 3.
  issue_id INTEGER NOT NULL, -- Issue of that attempt, kept for project and issue queries; example 12.
  policy TEXT NOT NULL, -- Delivery policy chosen at acceptance; example 'EXPORT_PATCHES'.
  status TEXT NOT NULL, -- Derived from its repository deliveries; PLANNED before acceptance; example 'PARTIAL_SUCCESS'.
  plan_revision TEXT NOT NULL, -- SHA-256 of the reviewed plan the Director accepted; example '9f2c…'.
  plan TEXT NOT NULL, -- Reviewed plan snapshot with its stages by repository key; example {"stages":[["repo-1"],["repo-2"]]}.
  remote_authorization TEXT NOT NULL DEFAULT 'NONE', -- Whether the Director authorized push and draft pull requests; merge is never covered; example 'PUSH_AND_DRAFT_PR'.
  dependency_confirmed_at TEXT, -- UTC time the Director confirmed the dependency plan; NULL when not confirmed.
  accept_note TEXT NOT NULL DEFAULT '', -- Director's acceptance note; empty means none.
  version INTEGER NOT NULL DEFAULT 1, -- Compare-and-swap version of the group row; example 4.
  created_at TEXT NOT NULL, -- UTC RFC3339 time the plan was stored; example '2026-12-06T09:00:00Z'.
  accepted_at TEXT, -- UTC time acceptance activated the group; NULL while PLANNED.
  completed_at TEXT, -- UTC time the policy was satisfied for every repository; NULL until then.
  updated_at TEXT NOT NULL, -- UTC time of the last change; example '2026-12-06T09:05:00Z'.
  CONSTRAINT uq_delivery_groups_uid UNIQUE(uid),
  CONSTRAINT uq_delivery_groups_attempt_id UNIQUE(attempt_id),
  CONSTRAINT fk_delivery_groups_attempt_id FOREIGN KEY(attempt_id) REFERENCES execution_attempts(id) ON DELETE RESTRICT,
  CONSTRAINT fk_delivery_groups_issue_id FOREIGN KEY(issue_id) REFERENCES issues(id) ON DELETE RESTRICT,
  CONSTRAINT chk_delivery_groups_policy CHECK(policy IN ('KEEP_ISOLATED','EXPORT_PATCHES','LOCAL_COMMITS','PULL_REQUESTS')),
  CONSTRAINT chk_delivery_groups_status CHECK(status IN ('PLANNED','PENDING','RUNNING','PARTIAL_SUCCESS','BLOCKED','FAILED','COMPLETED')),
  CONSTRAINT chk_delivery_groups_remote_authorization CHECK(remote_authorization IN ('NONE','PUSH_AND_DRAFT_PR')),
  CONSTRAINT chk_delivery_groups_plan CHECK(json_valid(plan)),
  CONSTRAINT chk_delivery_groups_version CHECK(version > 0)
);
-- History of an issue by attempt, newest first: WHERE issue_id = ? AND attempt_id < ? ORDER BY attempt_id DESC LIMIT 20.
CREATE INDEX idx_delivery_groups_issue_id_attempt_id ON delivery_groups(issue_id, attempt_id DESC);
-- Groups that still have work: WHERE status IN ('PENDING','RUNNING','BLOCKED') at startup recovery.
CREATE INDEX idx_delivery_groups_status ON delivery_groups(status);

-- One changed repository of a group, bound to the exact reviewed snapshot. Unchanged repositories have no row.
-- Example {"path":"/work/api","status":"PR_OPEN","snapshot_commit":"3f1a…","delivery_branch":"delivery/aep-12-a3-api"}.
CREATE TABLE repository_deliveries (
  id INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key; example 1.
  uid VARCHAR(64) NOT NULL, -- Public UUID; example '0c5f9c3e-3d6b-4d39-8b9a-2b1d3c9f7a11'.
  group_id INTEGER NOT NULL, -- Owning group; example 1.
  repository_id TEXT NOT NULL, -- Linked repository key; example 'repo-1'.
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
-- A group's repositories in delivery order: WHERE group_id = ? ORDER BY stage, path.
CREATE INDEX idx_repository_deliveries_group_id_stage_path ON repository_deliveries(group_id, stage, path);
-- Pull requests due for a provider read: WHERE next_check_at IS NOT NULL AND next_check_at <= ?.
CREATE INDEX idx_repository_deliveries_next_check_at ON repository_deliveries(next_check_at) WHERE next_check_at IS NOT NULL;

-- A dependency gate between two repository deliveries of one group. The three kinds are separate rows.
-- Example {"downstream_id":2,"upstream_id":1,"kind":"PACKAGE_PUBLISHED","status":"PENDING"}.
CREATE TABLE delivery_gates (
  id INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key; example 1.
  downstream_id INTEGER NOT NULL, -- Repository delivery that waits; example 2.
  upstream_id INTEGER NOT NULL, -- Repository delivery it waits for; example 1.
  kind TEXT NOT NULL, -- UPSTREAM_MERGE, PACKAGE_PUBLISHED or VERSION_AVAILABLE; example 'VERSION_AVAILABLE'.
  status TEXT NOT NULL, -- PENDING, PASSED, BLOCKED or NOT_REQUIRED; example 'PASSED'.
  module TEXT NOT NULL DEFAULT '', -- Upstream module the package gates check; empty for UPSTREAM_MERGE; example 'example.com/lib'.
  version TEXT NOT NULL DEFAULT '', -- Upstream version the downstream reviewed change consumes; empty for UPSTREAM_MERGE; example 'v1.2.3'.
  detail TEXT NOT NULL DEFAULT '', -- Sanitized reason while the gate is not passed; empty otherwise.
  checked_at TEXT, -- UTC time the condition was last evaluated; NULL if never.
  CONSTRAINT uq_delivery_gates_downstream_id_upstream_id_kind UNIQUE(downstream_id, upstream_id, kind),
  CONSTRAINT fk_delivery_gates_downstream_id FOREIGN KEY(downstream_id) REFERENCES repository_deliveries(id) ON DELETE RESTRICT,
  CONSTRAINT fk_delivery_gates_upstream_id FOREIGN KEY(upstream_id) REFERENCES repository_deliveries(id) ON DELETE RESTRICT,
  CONSTRAINT chk_delivery_gates_kind CHECK(kind IN ('UPSTREAM_MERGE','PACKAGE_PUBLISHED','VERSION_AVAILABLE')),
  CONSTRAINT chk_delivery_gates_status CHECK(status IN ('PENDING','PASSED','BLOCKED','NOT_REQUIRED'))
);
-- Gates that an upstream completion releases: WHERE upstream_id = ?.
CREATE INDEX idx_delivery_gates_upstream_id ON delivery_gates(upstream_id);

-- External operations of a repository delivery. The intent is committed before the call, the outcome after it,
-- so an interrupted operation is reconciled instead of repeated. Example {"kind":"PUSH","status":"PENDING"}.
CREATE TABLE delivery_operations (
  id INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key; example 1.
  delivery_id INTEGER NOT NULL, -- Repository delivery; example 1.
  kind TEXT NOT NULL, -- EXPORT_PATCH, COMMIT, PUSH, CREATE_PR or MERGE; example 'PUSH'.
  idempotency_key TEXT NOT NULL, -- Stable business key '<repository delivery uid>:<kind>', reused by every retry; example '0c5f…:PUSH'.
  status TEXT NOT NULL, -- PENDING while the outcome is unknown, then SUCCEEDED or FAILED; example 'SUCCEEDED'.
  intent TEXT NOT NULL, -- What was about to be done; example {"branch":"delivery/aep-12-a3-api","commit":"c7d2…"}.
  result TEXT NOT NULL DEFAULT '{}', -- What was confirmed; example {"pr_number":57}.
  error TEXT NOT NULL DEFAULT '', -- Sanitized failure; empty unless FAILED.
  attempts INTEGER NOT NULL DEFAULT 1, -- Times the operation was started; example 2.
  created_at TEXT NOT NULL, -- UTC RFC3339 time the intent was recorded; example '2026-12-06T09:01:00Z'.
  updated_at TEXT NOT NULL, -- UTC time of the last change; example '2026-12-06T09:01:03Z'.
  CONSTRAINT uq_delivery_operations_idempotency_key UNIQUE(idempotency_key),
  CONSTRAINT uq_delivery_operations_delivery_id_kind UNIQUE(delivery_id, kind),
  CONSTRAINT fk_delivery_operations_delivery_id FOREIGN KEY(delivery_id) REFERENCES repository_deliveries(id) ON DELETE RESTRICT,
  CONSTRAINT chk_delivery_operations_kind CHECK(kind IN ('EXPORT_PATCH','COMMIT','PUSH','CREATE_PR','MERGE')),
  CONSTRAINT chk_delivery_operations_status CHECK(status IN ('PENDING','SUCCEEDED','FAILED')),
  CONSTRAINT chk_delivery_operations_intent CHECK(json_valid(intent)),
  CONSTRAINT chk_delivery_operations_result CHECK(json_valid(result))
);
-- Unresolved operations of a restart: WHERE status = 'PENDING'.
CREATE INDEX idx_delivery_operations_status ON delivery_operations(status);

-- Append-only audit trail and activity timeline of a group. Example {"seq":4,"kind":"MERGE_AUTHORIZED","actor":"DIRECTOR"}.
CREATE TABLE delivery_events (
  id INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key; example 1.
  group_id INTEGER NOT NULL, -- Owning group; example 1.
  delivery_id INTEGER, -- Repository delivery it concerns; NULL for group-wide events.
  seq INTEGER NOT NULL, -- Position in the group, from 1; example 4.
  kind TEXT NOT NULL, -- Event type; example 'MERGE_AUTHORIZED'.
  status TEXT NOT NULL DEFAULT '', -- Status the event moved to; empty when it moved none; example 'READY_TO_MERGE'.
  actor TEXT NOT NULL, -- DIRECTOR, RUNTIME or PROVIDER; example 'DIRECTOR'.
  summary TEXT NOT NULL, -- Sanitized description without secrets; example 'Authorized merge of head c7d2…'.
  created_at TEXT NOT NULL, -- UTC RFC3339 time; example '2026-12-06T09:07:00Z'.
  CONSTRAINT uq_delivery_events_group_id_seq UNIQUE(group_id, seq),
  CONSTRAINT fk_delivery_events_group_id FOREIGN KEY(group_id) REFERENCES delivery_groups(id) ON DELETE RESTRICT,
  CONSTRAINT fk_delivery_events_delivery_id FOREIGN KEY(delivery_id) REFERENCES repository_deliveries(id) ON DELETE RESTRICT,
  CONSTRAINT chk_delivery_events_actor CHECK(actor IN ('DIRECTOR','RUNTIME','PROVIDER'))
);
