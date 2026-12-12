package sqlite

import (
	"context"
	"path/filepath"
	"testing"
)

// Migration 040 removes the tasks table without losing execution history: the
// task summary becomes the execution's submission, and an accepted task whose
// objective was left open settles that objective.
func TestRemoveTasksMigrationKeepsExecutionHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tasks.sqlite")
	db := buildAt(t, path, 39, map[int]string{34: ""})
	at := "'2026-12-01T00:00:00Z'"
	for _, statement := range []string{
		"INSERT INTO projects(id,name,created_at) VALUES ('p','Project'," + at + ")",
		"INSERT INTO issues(uid,created_at,updated_at,record) VALUES ('i1'," + at + "," + at + ",'{}')",
		"INSERT INTO issues(uid,created_at,updated_at,record) VALUES ('i2'," + at + "," + at + ",'{}')",
		"INSERT INTO issues(uid,created_at,updated_at,record) VALUES ('i3'," + at + "," + at + ",'{}')",
		"INSERT INTO objectives(id,project_id,title,status,wake_budget,created_at,updated_at) VALUES ('accepted','p','T','ACTIVE',0," + at + "," + at + ")",
		"INSERT INTO objectives(id,project_id,title,status,wake_budget,created_at,updated_at) VALUES ('review','p','T','ACTIVE',0," + at + "," + at + ")",
		"INSERT INTO objectives(id,project_id,title,status,wake_budget,created_at,updated_at) VALUES ('silent','p','T','ACTIVE',0," + at + "," + at + ")",
		"INSERT INTO participants(id,objective_id,username,agent,role,workdir,created_at,duty) VALUES ('a1','accepted','dev','CLAUDE','Developer','/w'," + at + ",'ASSIGNEE')",
		"INSERT INTO participants(id,objective_id,username,agent,role,workdir,created_at,duty) VALUES ('a2','review','dev','CLAUDE','Developer','/w'," + at + ",'ASSIGNEE')",
		"INSERT INTO sessions(id,participant_id,workdir,state,created_at) VALUES ('s1','a1','/w','ACTIVE'," + at + ")",
		"INSERT INTO sessions(id,participant_id,workdir,state,created_at) VALUES ('s2','a2','/w','ACTIVE'," + at + ")",
		"INSERT INTO tasks(id,objective_id,title,status,summary,revision,created_at,updated_at) VALUES ('t1','accepted','T','ACCEPTED','Director accepted.',4," + at + "," + at + ")",
		"INSERT INTO tasks(id,objective_id,title,status,summary,revision,created_at,updated_at) VALUES ('t2','review','T','SUBMITTED','Changed the greeting.',3," + at + "," + at + ")",
		"INSERT INTO tasks(id,objective_id,title,status,summary,revision,created_at,updated_at) VALUES ('t3','silent','T','IN_PROGRESS',''," + "2," + at + "," + at + ")",
		`INSERT INTO executions(uid,issue_id,objective_id,phase,version,checkpoint,created_at,updated_at) VALUES ('e1',1,'accepted','ACCEPTING',3,'{"view":{"phase":"ACCEPTING"},"submittedRevision":3,"history":["old"]}',` + at + "," + at + ")",
		`INSERT INTO executions(uid,issue_id,objective_id,phase,version,checkpoint,created_at,updated_at) VALUES ('e2',2,'review','IN_REVIEW',2,'{"view":{"phase":"IN_REVIEW"},"submittedRevision":3}',` + at + "," + at + ")",
		`INSERT INTO executions(uid,issue_id,objective_id,phase,version,checkpoint,created_at,updated_at) VALUES ('e3',3,'silent','FAILED',2,'{"view":{"phase":"FAILED"}}',` + at + "," + at + ")",
	} {
		exec(t, db, statement)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	for start := range 2 {
		upgraded, err := openThrough(context.Background(), path, 47)
		if err != nil {
			t.Fatal(err)
		}
		if n := count(t, upgraded, `SELECT count(*) FROM sqlite_master WHERE name IN ('tasks','idx_tasks_objective_id')`); n != 0 {
			t.Fatalf("start %d: %d task objects remain", start, n)
		}
		rows := map[string]string{}
		for _, query := range []struct{ key, sql string }{
			{"e1", `SELECT json_extract(checkpoint,'$.view.submission') || '|' || (json_type(checkpoint,'$.submittedRevision') IS NULL) || '|' || json_extract(checkpoint,'$.history[0]') FROM executions WHERE uid='e1'`},
			{"e2", `SELECT json_extract(checkpoint,'$.view.submission') FROM executions WHERE uid='e2'`},
			{"e3", `SELECT coalesce(json_extract(checkpoint,'$.view.submission'),'none') FROM executions WHERE uid='e3'`},
			{"objectives", `SELECT group_concat(id || '=' || status, ',') FROM (SELECT id, status FROM objectives ORDER BY id)`},
			{"sessions", `SELECT group_concat(id || '=' || state || ':' || (closed_at IS NOT NULL), ',') FROM (SELECT id, state, closed_at FROM sessions ORDER BY id)`},
		} {
			var got string
			if err := upgraded.QueryRow(query.sql).Scan(&got); err != nil {
				t.Fatalf("start %d: %s: %v", start, query.key, err)
			}
			rows[query.key] = got
		}
		want := map[string]string{
			"e1":         "Director accepted.|1|old",
			"e2":         "Changed the greeting.",
			"e3":         "none",
			"objectives": "accepted=DONE,review=ACTIVE,silent=ACTIVE",
			"sessions":   "s1=CLOSED:1,s2=ACTIVE:0",
		}
		for key, value := range want {
			if rows[key] != value {
				t.Errorf("start %d: %s = %q, want %q", start, key, rows[key], value)
			}
		}
		if err := upgraded.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
