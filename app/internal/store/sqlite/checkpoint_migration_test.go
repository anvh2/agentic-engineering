package sqlite

import (
	"context"
	"path/filepath"
	"testing"
)

// Migration 041 moves the context snapshots out of the execution checkpoint
// into their own column, without changing them, and drops the unread
// issue-to-objective links.
func TestSlimCheckpointMigrationMovesContextSnapshots(t *testing.T) {
	path := filepath.Join(t.TempDir(), "checkpoint.sqlite")
	db := buildAt(t, path, 40, map[int]string{34: ""})
	at := "'2026-12-01T00:00:00Z'"
	snapshots := `{"ASSIGNEE":{"agentId":"a","bootstrapContent":"# DNA"},"REVIEWER":{"agentId":"b"}}`
	for _, statement := range []string{
		"INSERT INTO projects(id,name,created_at) VALUES ('p','Project'," + at + ")",
		"INSERT INTO issues(uid,created_at,updated_at,record) VALUES ('i1'," + at + "," + at + ",'{}')",
		"INSERT INTO issues(uid,created_at,updated_at,record) VALUES ('i2'," + at + "," + at + ",'{}')",
		"INSERT INTO issues(uid,created_at,updated_at,record) VALUES ('i3'," + at + "," + at + ",'{}')",
		"INSERT INTO objectives(id,project_id,title,status,wake_budget,created_at,updated_at) VALUES ('o1','p','T','ACTIVE',0," + at + "," + at + ")",
		"INSERT INTO issue_conversations(issue_id,uid,created_at) VALUES (1,'c1'," + at + ")",
		"INSERT INTO issue_conversation_objectives(issue_id,objective_id) VALUES (1,'o1')",
		`INSERT INTO executions(uid,issue_id,objective_id,phase,version,checkpoint,created_at,updated_at) VALUES ('e1',1,'o1','IN_REVIEW',7,'{"view":{"phase":"IN_REVIEW"},"contextSnapshots":` + snapshots + `,"history":["old"]}',` + at + "," + at + ")",
		`INSERT INTO executions(uid,issue_id,objective_id,phase,version,checkpoint,created_at,updated_at) VALUES ('e2',2,NULL,'PREPARING',1,'{"view":{"phase":"PREPARING"}}',` + at + "," + at + ")",
		`INSERT INTO executions(uid,issue_id,objective_id,phase,version,checkpoint,created_at,updated_at) VALUES ('e3',3,NULL,'FAILED',2,'{"view":{"phase":"FAILED"},"contextSnapshots":null}',` + at + "," + at + ")",
		"INSERT INTO execution_attempts(execution_id,number,status,started_at,updated_at) VALUES (1,1,'IN_REVIEW'," + at + "," + at + "),(2,1,'IN_PROGRESS'," + at + "," + at + "),(3,1,'FAILED'," + at + "," + at + ")",
	} {
		exec(t, db, statement)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	upgraded, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := upgraded.Close(); err != nil {
			t.Error(err)
		}
	}()
	if n := count(t, upgraded, `SELECT count(*) FROM sqlite_master WHERE name = 'issue_conversation_objectives'`); n != 0 {
		t.Fatal("issue_conversation_objectives remains")
	}
	if n := count(t, upgraded, `SELECT count(*) FROM executions WHERE json_type(checkpoint,'$.contextSnapshots') IS NOT NULL`); n != 0 {
		t.Fatalf("%d checkpoints still carry context snapshots", n)
	}
	for uid, want := range map[string]string{"e1": snapshots, "e2": "", "e3": ""} {
		var got string
		if err := upgraded.QueryRow(`SELECT context_snapshots FROM executions WHERE uid = ?`, uid).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("%s: context_snapshots = %q, want %q", uid, got, want)
		}
	}
	var history string
	var version int
	if err := upgraded.QueryRow(`SELECT json_extract(checkpoint,'$.history[0]'), version FROM executions WHERE uid = 'e1'`).Scan(&history, &version); err != nil || history != "old" || version != 7 {
		t.Fatalf("the rest of the checkpoint changed: %q %d %v", history, version, err)
	}

	records, err := NewCoordination(upgraded).LoadExecutions(context.Background())
	if err != nil || len(records) != 3 {
		t.Fatalf("load: %d %v", len(records), err)
	}
	if string(records[0].ContextSnapshots) != snapshots || records[1].ContextSnapshots != nil {
		t.Fatalf("loaded snapshots: %q / %q", records[0].ContextSnapshots, records[1].ContextSnapshots)
	}
}
