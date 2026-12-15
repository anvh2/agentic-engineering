-- Delivery module: three tables. A delivery (one per accepted attempt), the
-- delivery of each repository it changes, and the events of its history.
--
-- The gates a repository delivery waits behind and the ledger of the remote
-- operations it performed are state of that one row, never read without it and
-- only a handful large, so they are JSON columns of it. Each is written inside
-- the transaction that changes the row, which keeps a retry from repeating an
-- operation: the ledger holds one entry per kind, and an entry that is not yet
-- SUCCEEDED is the one a restart finds and finishes.

ALTER TABLE delivery_groups RENAME TO deliveries;
ALTER TABLE repository_deliveries RENAME TO delivery_repositories;

DROP INDEX idx_delivery_groups_issue_id_attempt_id;
DROP INDEX idx_delivery_groups_status;
DROP INDEX idx_repository_deliveries_group_id_stage_path;
DROP INDEX idx_repository_deliveries_next_check_at;
CREATE INDEX idx_deliveries_issue_id_attempt_id ON deliveries(issue_id, attempt_id DESC);
CREATE INDEX idx_deliveries_status ON deliveries(status);
CREATE INDEX idx_delivery_repositories_group_id_stage_path ON delivery_repositories(group_id, stage, path);
CREATE INDEX idx_delivery_repositories_next_check_at ON delivery_repositories(next_check_at) WHERE next_check_at IS NOT NULL;

ALTER TABLE delivery_repositories ADD COLUMN gates TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(gates)); -- Conditions on other repository deliveries; example [{"upstreamId":"0c5f…","kind":"VERSION_AVAILABLE","status":"PASSED","module":"example.com/lib","version":"v1.2.3","detail":"","checkedAt":"2026-12-06T09:05:00Z"}]; kind is UPSTREAM_MERGE, PACKAGE_PUBLISHED or VERSION_AVAILABLE, status PENDING, PASSED, BLOCKED or NOT_REQUIRED.
ALTER TABLE delivery_repositories ADD COLUMN operations TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(operations)); -- Ledger of operations by kind; example {"PUSH":{"status":"SUCCEEDED","intent":{"branch":"delivery/aep-12-a3-api"},"result":{},"error":"","attempts":1,"createdAt":"2026-12-06T09:01:00Z","updatedAt":"2026-12-06T09:01:03Z"}}; kind is EXPORT_PATCH, COMMIT, PUSH, CREATE_PR or MERGE, status PENDING while the outcome is unknown, then SUCCEEDED or FAILED.

UPDATE delivery_repositories SET gates = (
  SELECT json_group_array(json(gate)) FROM (
    SELECT json_object('upstreamId', u.uid, 'kind', t.kind, 'status', t.status, 'module', t.module, 'version', t.version,
                       'detail', t.detail, 'checkedAt', t.checked_at) AS gate
    FROM delivery_gates t JOIN delivery_repositories u ON u.id = t.upstream_id
    WHERE t.downstream_id = delivery_repositories.id ORDER BY t.id));

UPDATE delivery_repositories SET operations = coalesce((
  SELECT json_group_object(kind, json(operation)) FROM (
    SELECT o.kind AS kind, json_object('status', o.status, 'intent', json(o.intent), 'result', json(o.result), 'error', o.error,
                                       'attempts', o.attempts, 'createdAt', o.created_at, 'updatedAt', o.updated_at) AS operation
    FROM delivery_operations o WHERE o.delivery_id = delivery_repositories.id ORDER BY o.id)), '{}');

CREATE TABLE migration_guard (
  lost_gates      INTEGER NOT NULL CHECK (lost_gates = 0),
  lost_operations INTEGER NOT NULL CHECK (lost_operations = 0)
);
INSERT INTO migration_guard SELECT
  (SELECT count(*) FROM delivery_gates) - (SELECT coalesce(sum(json_array_length(gates)), 0) FROM delivery_repositories),
  (SELECT count(*) FROM delivery_operations) - (SELECT coalesce(sum((SELECT count(*) FROM json_each(operations))), 0) FROM delivery_repositories);
DROP TABLE migration_guard;

DROP TABLE delivery_gates;
DROP TABLE delivery_operations;
