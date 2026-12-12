package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	wfmodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/model"
	projectmodel "github.com/anvh2/agentic-engineering/app/internal/service/project/model"
	workmodel "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func TestExecutionCheckpointAndIssueLifecycleCommitTogether(t *testing.T) {
	ctx := context.Background()
	db, err := OpenStore(ctx, filepath.Join(t.TempDir(), "fixture.sqlite"), DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	issue := workmodel.Issue{
		ID:              "00000000-0000-4000-8000-000000000001",
		IssueKey:        "TEST",
		Project:         "test",
		Title:           "Fixture",
		Status:          workmodel.Todo,
		Priority:        workmodel.NoPriority,
		WorkspacePolicy: workmodel.Isolated,
		CommitPolicy:    workmodel.NoCommits,
	}
	projects := []projectmodel.Project{{ID: issue.Project, Name: "Fixture"}}
	if err := db.SaveWorkingProjects(ctx, projects); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveWorkingIssue(ctx, issue); err != nil {
		t.Fatal(err)
	}
	original := wfmodel.ExecutionCheckpoint{
		UID:      "00000000-0000-4000-8000-000000000002",
		IssueUID: issue.ID,
		Attempt:  1,
		Phase:    "PREPARING",
		Data:     []byte("{}"),
	}
	if err := db.SaveExecution(ctx, original); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveExecution(ctx, original); !errors.Is(err, store.ErrStale) {
		t.Fatalf("expected duplicate fenced, got %v", err)
	}
	current := original
	current.Phase, current.Version = "IN_REVIEW", 1
	if err := db.SaveExecution(ctx, current); err != nil {
		t.Fatal(err)
	}
	row, err := db.WorkingIssue(ctx, issue.ID)
	if err != nil {
		t.Fatal(err)
	}
	if row.Status != workmodel.InReview || row.IssueKey != "TEST-01" {
		t.Fatalf("unexpected issue row: %+v", row)
	}
	history, err := db.LoadExecutions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 || history[0].Phase != "IN_REVIEW" || history[0].Version != 2 {
		t.Fatalf("unexpected execution history: %+v", history)
	}
}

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

	records, err := NewStore(upgraded).LoadExecutions(context.Background())
	if err != nil || len(records) != 3 {
		t.Fatalf("load: %d %v", len(records), err)
	}
	if string(records[0].ContextSnapshots) != snapshots || records[1].ContextSnapshots != nil {
		t.Fatalf("loaded snapshots: %q / %q", records[0].ContextSnapshots, records[1].ContextSnapshots)
	}
}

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
	db, err := openThrough(ctx, path, 47)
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
	runs := map[string]int{}
	rows, err := db.QueryContext(ctx, `SELECT p.agent_id, count(*) FROM turns t JOIN sessions s ON s.id = t.session_id
		JOIN participants p ON p.id = s.participant_id GROUP BY p.agent_id`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var agentID string
		var n int
		if err := rows.Scan(&agentID, &n); err != nil {
			t.Fatal(err)
		}
		runs[agentID] = n
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	if runs["uid-ann"] != 2 || runs["uid-bob"] != 1 || len(runs) != 2 {
		t.Errorf("runs per agent = %v, want ann 2 and bob 1", runs)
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
	if upgraded, err := openThrough(ctx, path, 47); err == nil {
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
