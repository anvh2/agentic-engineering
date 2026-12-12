package sqlite

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

// seedRunHistory builds a version-41 database with two agents and three runs:
// two of a Team participant and one of a participant imported from the first
// desktop build, which names its agent only in the run snapshot.
func seedRunHistory(t *testing.T, path, legacySnapshotAgent string) {
	t.Helper()
	db := buildAt(t, path, 41, map[int]string{34: ""})
	at := "'2026-12-01T00:00:00Z'"
	for _, statement := range []string{
		"INSERT INTO projects(id,name,created_at) VALUES ('p','Project'," + at + ")",
		"INSERT INTO agents(uid,username,name,role,harness,configuration,updated_at) VALUES ('uid-ann','ann','Ann','Developer','CLAUDE','{}'," + at + "),('uid-bob','bob','Bob','Reviewer','CODEX','{}'," + at + ")",
		"INSERT INTO objectives(id,project_id,title,status,wake_budget,created_at,updated_at) VALUES ('o','p','T','ACTIVE',0," + at + "," + at + ")",
		"INSERT INTO participants(id,objective_id,username,agent,role,workdir,created_at,agent_id) VALUES ('team','o','ann','CLAUDE','Developer','/w'," + at + ",'uid-ann'),('legacy','o','bob','CODEX','Reviewer','/w'," + at + ",'')",
		"INSERT INTO sessions(id,participant_id,workdir,state,created_at) VALUES ('s1','team','/w','CLOSED'," + at + "),('s2','legacy','/w','CLOSED'," + at + ")",
		"INSERT INTO turns(id,session_id,seq,trigger,prompt,state,started_at,ended_at) VALUES ('t1','s1',1,'START','go','SUCCEEDED'," + at + ",'2026-12-01T00:01:00Z'),('t2','s1',2,'HUMAN','again','SUCCEEDED'," + at + ",'2026-12-01T00:05:00Z'),('t3','s2',1,'START','review','SUCCEEDED'," + at + ",'2026-12-01T00:03:00Z')",
		"INSERT INTO agent_run_snapshots(run_id,agent_id,configuration,created_at) VALUES ('t1',1,'{}'," + at + "),('t2',1,'{}'," + at + "),('t3',(SELECT id FROM agents WHERE uid='" + legacySnapshotAgent + "'),'{}'," + at + ")",
	} {
		exec(t, db, statement)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

// Migration 042 drops agent_run_snapshots. Run attribution moves to the
// participant, also for a participant imported without an agent ID, and an
// agent with runs still cannot be deleted.
func TestRunSnapshotMigrationKeepsRunAttribution(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "runs.sqlite")
	seedRunHistory(t, path, "uid-bob")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	if n := count(t, db, `SELECT count(*) FROM sqlite_master WHERE name = 'agent_run_snapshots'`); n != 0 {
		t.Fatal("agent_run_snapshots remains")
	}
	var legacy string
	if err := db.QueryRow(`SELECT agent_id FROM participants WHERE id = 'legacy'`).Scan(&legacy); err != nil || legacy != "uid-bob" {
		t.Fatalf("legacy participant attribution = %q, %v", legacy, err)
	}
	store := NewCoordination(db)
	activity, err := store.TeamAgentActivity(ctx)
	if err != nil || len(activity) != 2 {
		t.Fatalf("activity = %+v, %v", activity, err)
	}
	for _, entry := range activity {
		want := map[string]int{"uid-ann": 2, "uid-bob": 1}[entry.AgentID]
		if entry.Runs != want {
			t.Errorf("%s: %d runs, want %d", entry.AgentID, entry.Runs, want)
		}
	}
	if activity[0].LastActive != "2026-12-01T00:05:00Z" {
		t.Errorf("last active = %q", activity[0].LastActive)
	}
	for _, uid := range []string{"uid-ann", "uid-bob"} {
		if err := store.DeleteTeamAgent(ctx, uid); err == nil {
			t.Errorf("an agent with runs on record was deleted: %s", uid)
		}
	}
}

// When a snapshot names another agent than its participant, dropping it would
// change the run's attribution, so the upgrade is refused and nothing changes.
func TestRunSnapshotMigrationRefusesToChangeAttribution(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "runs.sqlite")
	seedRunHistory(t, path, "uid-bob")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, raw, "UPDATE agent_run_snapshots SET agent_id = (SELECT id FROM agents WHERE uid = 'uid-bob') WHERE run_id = 't1'")
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	if upgraded, err := Open(ctx, path); err == nil {
		_ = upgraded.Close()
		t.Fatal("the upgrade changed a run's attribution")
	} else if !strings.Contains(err.Error(), "042") {
		t.Fatalf("unexpected error: %v", err)
	}
	raw, err = sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := raw.Close(); err != nil {
			t.Error(err)
		}
	}()
	if n := count(t, raw, `SELECT count(*) FROM agent_run_snapshots`); n != 3 {
		t.Fatalf("%d snapshots remain, want 3", n)
	}
	if n := count(t, raw, `SELECT count(*) FROM participants WHERE id = 'legacy' AND agent_id = ''`); n != 1 {
		t.Fatal("a refused upgrade changed a participant")
	}
	if n := count(t, raw, `SELECT max(version) FROM schema_migrations`); n != 41 {
		t.Fatalf("schema version = %d", n)
	}
}
