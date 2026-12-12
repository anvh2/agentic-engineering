package sqlite

import (
	"context"
	"testing"

	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"
)

// The five delivery tables become deliveries and delivery_events. Gates and
// operations move onto the repository delivery that owns them.
func TestDeliveryMigrationKeepsGroupsRepositoriesGatesOperationsAndEvents(t *testing.T) {
	const at = "'2026-12-06T09:00:00Z'"
	db := upgradeFrom(t, 43,
		`INSERT INTO projects(id, name, created_at) VALUES ('p1', 'P', `+at+`)`,
		`INSERT INTO repositories(id, canonical_id, name, local_path, created_at) VALUES ('r1', 'c1', 'api', '/work/api', `+at+`), ('r2', 'c2', 'web', '/work/web', `+at+`)`,
		`INSERT INTO issues(id, uid, issue_key, project_id, title, created_at, updated_at, record) VALUES (1, 'i1', 'P-1', 'p1', 'One', `+at+`, `+at+`, '{}')`,
		`INSERT INTO executions(id, uid, issue_id, phase, version, checkpoint, created_at, updated_at) VALUES (1, 'e1', 1, 'ACCEPTED', 3, '{}', `+at+`, `+at+`)`,
		`INSERT INTO execution_attempts(id, execution_id, number, status, started_at, updated_at) VALUES (1, 1, 1, 'ACCEPTED', `+at+`, `+at+`)`,
		`INSERT INTO delivery_groups(id, uid, attempt_id, issue_id, policy, status, plan_revision, plan, remote_authorization, accept_note, version, created_at, accepted_at, updated_at)
			VALUES (7, 'g1', 1, 1, 'PULL_REQUESTS', 'RUNNING', 'rev', '{"stages":[["r1"],["r2"]]}', 'PUSH_AND_DRAFT_PR', 'note', 3, `+at+`, `+at+`, `+at+`)`,
		`INSERT INTO repository_deliveries(id, uid, group_id, repository_id, path, stage, base_commit, snapshot_commit, patch_sha256, target_branch, delivery_branch, status, pr_number, version, created_at, updated_at)
			VALUES (5, 'd-api', 7, 'r1', '/work/api', 0, 'b1', 's1', 'p1', 'main', 'delivery/api', 'PR_OPEN', 57, 2, `+at+`, `+at+`),
			       (9, 'd-web', 7, 'r2', '/work/web', 1, 'b2', 's2', 'p2', 'main', 'delivery/web', 'PENDING', 0, 1, `+at+`, `+at+`)`,
		`INSERT INTO delivery_gates(downstream_id, upstream_id, kind, status, module, version, detail, checked_at)
			VALUES (9, 5, 'UPSTREAM_MERGE', 'PENDING', '', '', 'waiting', NULL), (9, 5, 'VERSION_AVAILABLE', 'PASSED', 'example.com/api', 'v1.2.3', '', `+at+`)`,
		`INSERT INTO delivery_operations(delivery_id, kind, idempotency_key, status, intent, result, attempts, created_at, updated_at)
			VALUES (5, 'PUSH', 'd-api:PUSH', 'SUCCEEDED', '{"branch":"delivery/api"}', '{"pushed":true}', 2, `+at+`, `+at+`),
			       (5, 'CREATE_PR', 'd-api:CREATE_PR', 'PENDING', '{"title":"t"}', '{}', 1, `+at+`, `+at+`)`,
		`INSERT INTO delivery_events(id, group_id, delivery_id, seq, kind, status, actor, summary, created_at)
			VALUES (1, 7, NULL, 1, 'ACCEPTED', 'PENDING', 'DIRECTOR', 'accepted', `+at+`), (2, 7, 5, 2, 'PR_OPENED', 'PR_OPEN', 'RUNTIME', 'opened', `+at+`)`,
	)
	store := NewCoordination(db)
	ctx := context.Background()
	group, err := store.DeliveryGroup(ctx, "g1")
	if err != nil || group.Policy != delivery.PullRequests || group.Status != delivery.Running || group.Attempt != 1 ||
		group.Note != "note" || len(group.Repositories) != 2 {
		t.Fatalf("group = %+v, %v", group, err)
	}
	api, web := group.Repositories[0], group.Repositories[1]
	if api.UID != "d-api" || api.PullRequest.Number != 57 || api.Status != delivery.PROpen || web.UID != "d-web" || web.Stage != 1 {
		t.Fatalf("repositories = %+v %+v", api, web)
	}
	if len(web.Gates) != 2 || web.Gates[0].Kind != delivery.UpstreamMerge || web.Gates[0].Detail != "waiting" || web.Gates[0].UpstreamUID != "d-api" ||
		web.Gates[1].Kind != delivery.VersionAvailable || web.Gates[1].Status != delivery.GatePassed || web.Gates[1].Version != "v1.2.3" {
		t.Fatalf("gates = %+v", web.Gates)
	}
	pending, err := store.PendingOperations(ctx)
	if err != nil || len(pending) != 1 || pending[0].RepositoryUID != "d-api" || pending[0].Kind != delivery.CreatePullRequest || pending[0].GroupUID != "g1" {
		t.Fatalf("pending operations = %+v, %v", pending, err)
	}
	pushed, err := store.StartOperation(ctx, "d-api", delivery.Push, nil)
	if err != nil || !pushed.Resumed || pushed.Status != delivery.OperationSucceeded || string(pushed.Result) != `{"pushed":true}` {
		t.Fatalf("a finished operation was not reported as it was: %+v, %v", pushed, err)
	}
	events, err := store.DeliveryEvents(ctx, "g1", 10)
	if err != nil || len(events) != 2 || events[1].RepositoryUID != "d-api" || events[1].Kind != "PR_OPENED" {
		t.Fatalf("events = %+v, %v", events, err)
	}
	for _, gone := range []string{"delivery_groups", "repository_deliveries", "delivery_gates", "delivery_operations"} {
		if n := count(t, db, `SELECT count(*) FROM sqlite_master WHERE name = ?`, gone); n != 0 {
			t.Errorf("%s still exists", gone)
		}
	}
	if rows, err := db.Query(`PRAGMA foreign_key_check`); err != nil {
		t.Fatal(err)
	} else {
		defer rows.Close()
		if rows.Next() {
			t.Fatal("foreign_key_check reports a violation")
		}
	}
}
