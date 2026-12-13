package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"
)

// upgradeFrom builds a database at the given schema version with the embedded
// migrations, runs seeds against it as the previous build would have left
// it, and opens it with the current migrations.
func upgradeFrom(t *testing.T, version int, seeds ...string) *sql.DB {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "upgrade.sqlite")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)&_txlock=immediate")
	if err != nil {
		t.Fatal(err)
	}
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	if version > len(migrations) {
		t.Fatalf("version %d is newer than the %d embedded migrations", version, len(migrations))
	}
	if err := ensureMigrationTable(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := applyMigrations(ctx, db, migrations[:version], nil); err != nil {
		t.Fatalf("build version %d: %v", version, err)
	}
	for _, seed := range seeds {
		if _, err := db.ExecContext(ctx, seed); err != nil {
			t.Fatalf("seed %.60q: %v", seed, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	upgraded, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("upgrade from %d: %v", version, err)
	}
	t.Cleanup(func() {
		if err := upgraded.Close(); err != nil {
			t.Error(err)
		}
	})
	return upgraded
}

// openThrough opens a database at path after migrating it to the given
// version only. It lets a test of an older migration keep reading the schema
// that migration produced; later migrations have tests of their own.
func openThrough(ctx context.Context, path string, version int) (*sql.DB, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	migrations, err := loadMigrations()
	if err != nil {
		return nil, err
	}
	if err := ensureMigrationTable(ctx, db); err != nil {
		return nil, err
	}
	if err := applyMigrations(ctx, db, migrations[:version], nil); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate through %d: %w", version, err)
	}
	return db, nil
}

// seedReleasedV37 is an installation at version 37 with one issue waiting for
// review and one accepted issue, before tasks, acceptance criteria, per-agent
// checkouts and the separate context snapshots were removed.
var seedReleasedV37 = []string{
	`INSERT INTO projects(id, name, created_at) VALUES ('p1', 'P', '2026-11-01T00:00:00Z')`,
	`INSERT INTO working_projects(project_id, issue_prefix) VALUES ('p1', 'P')`,
	`INSERT INTO agents(id, uid, username, name, role, harness, configuration, updated_at)
		VALUES (1, 'a1', 'dev', 'Dev', 'Developer', 'Claude', '{}', '2026-11-01T00:00:00Z'),
		       (2, 'a2', 'rev', 'Rev', 'Reviewer', 'Codex', '{}', '2026-11-01T00:00:00Z')`,
	`INSERT INTO issues(id, uid, issue_key, project_id, title, description, acceptance_criteria, created_at, updated_at, record)
		VALUES (1, 'i1', 'P-1', 'p1', 'One', 'Do it', 'It works', '2026-11-01T00:00:00Z', '2026-11-01T00:00:00Z', '{}'),
		       (2, 'i2', 'P-2', 'p1', 'Two', 'Done already', '', '2026-11-01T00:00:00Z', '2026-11-01T00:00:00Z', '{}')`,
	`INSERT INTO objectives(id, project_id, title, status, wake_budget, created_at, updated_at) VALUES
		('obj_1', 'p1', 'one', 'ACTIVE', 5, '2026-11-01T00:00:00Z', '2026-11-01T01:00:00Z'),
		('obj_2', 'p1', 'two', 'ACTIVE', 5, '2026-11-01T00:00:00Z', '2026-11-01T02:00:00Z')`,
	`INSERT INTO executions(id, uid, issue_id, objective_id, phase, version, checkpoint, created_at, updated_at) VALUES
		(1, 'e1', 1, 'obj_1', 'IN_REVIEW', 7,
		 '{"view":{},"request":{"description":"Do it","acceptanceCriteria":"It works"},"contextSnapshots":{"ASSIGNEE":{"agentId":"a1"}},"assignee":{"checkouts":[{"dir":"/w"}]},"submittedRevision":2}',
		 '2026-11-01T00:00:00Z', '2026-11-01T01:00:00Z'),
		(2, 'e2', 2, 'obj_2', 'ACCEPTED', 3, '{"view":{}}', '2026-11-01T00:00:00Z', '2026-11-01T02:00:00Z')`,
	`INSERT INTO execution_attempts(id, execution_id, number, status, started_at, updated_at) VALUES
		(1, 1, 1, 'IN_REVIEW', '2026-11-01T00:00:00Z', '2026-11-01T01:00:00Z'),
		(2, 2, 1, 'ACCEPTED', '2026-11-01T00:00:00Z', '2026-11-01T02:00:00Z')`,
	`INSERT INTO participants(id, objective_id, username, agent, role, workdir, created_at, duty) VALUES
		('par_1', 'obj_1', 'dev', 'CLAUDE', 'Developer', '/w', '2026-11-01T00:00:00Z', 'ASSIGNEE'),
		('par_2', 'obj_2', 'dev', 'CLAUDE', 'Developer', '/w', '2026-11-01T00:00:00Z', 'ASSIGNEE')`,
	`INSERT INTO sessions(id, participant_id, native_session_id, workdir, state, created_at) VALUES
		('ses_1', 'par_1', 'native-1', '/w', 'ACTIVE', '2026-11-01T00:00:00Z'),
		('ses_2', 'par_2', 'native-2', '/w', 'ACTIVE', '2026-11-01T00:00:00Z')`,
	`INSERT INTO turns(id, session_id, seq, trigger, prompt, state, started_at) VALUES
		('trn_1', 'ses_1', 1, 'START', 'p', 'SUCCEEDED', '2026-11-01T00:00:00Z'),
		('trn_2', 'ses_2', 1, 'START', 'p', 'SUCCEEDED', '2026-11-01T00:00:00Z')`,
	`INSERT INTO execution_runs(id, attempt_id, turn_id, launch) VALUES (1, 1, 'trn_1', '{"purpose":"implement"}'), (2, 2, 'trn_2', '{}')`,
	`INSERT INTO tasks(id, objective_id, title, status, summary, created_at, updated_at) VALUES
		('tsk_1', 'obj_1', 'one', 'SUBMITTED', 'the work is ready', '2026-11-01T00:00:00Z', '2026-11-01T01:00:00Z'),
		('tsk_2', 'obj_2', 'two', 'ACCEPTED', 'shipped', '2026-11-01T00:00:00Z', '2026-11-01T02:00:00Z')`,
	`INSERT INTO issue_conversations(issue_id, uid, created_at) VALUES (1, 'i1', '2026-11-01T00:00:00Z')`,
	`INSERT INTO issue_conversation_objectives(issue_id, objective_id) VALUES (1, 'obj_1')`,
	`INSERT INTO messages(seq, id, objective_id, from_username, from_turn_id, to_username, body, body_sha256, idempotency_key, created_at, issue_id, execution_attempt_id) VALUES
		(1, 'msg_1', 'obj_1', 'human', NULL, 'dev', 'go', 'h1', 'start-1', '2026-11-01T00:00:00Z', 1, 1),
		(2, 'msg_2', 'obj_1', 'dev', 'trn_1', '', 'ready', 'h2', 'note-1', '2026-11-01T01:00:00Z', 1, 1)`,
	`INSERT INTO usage_records(turn_id, provider, model, uncached_input, output, cost_usd_estimate, normalization_version, raw, created_at)
		VALUES ('trn_1', 'Claude', 'sonnet', 100, 20, 0.5, 1, '{}', '2026-11-01T01:00:00Z')`,
	`INSERT INTO chat_conversations(id, agent_id, project_id, created_at, updated_at) VALUES (1, 1, 'p1', '2026-11-02T00:00:00Z', '2026-11-02T00:00:00Z')`,
	`INSERT INTO chat_messages(id, conversation_id, seq, role, author, body, created_at) VALUES
		(1, 1, 1, 'DIRECTOR', 'Director', 'hi', '2026-11-02T00:00:01Z')`,
}

func TestUpgradeFromV37KeepsWorkAndItsHistory(t *testing.T) {
	db := upgradeFrom(t, 37, seedReleasedV37...)
	for query, want := range map[string]string{
		`SELECT description FROM issues WHERE uid = 'i1'`:                                                                             "Do it\n\n## Acceptance criteria\n\nIt works",
		`SELECT generation || ' ' || phase || ' ' || (accepted_at IS NULL) FROM executions WHERE uid = 'e1'`:                          "obj_1 IN_REVIEW 1",
		`SELECT generation || ' ' || phase || ' ' || (accepted_at IS NULL) FROM executions WHERE uid = 'e2'`:                          "obj_2 ACCEPTED 0",
		`SELECT json_extract(context_snapshots, '$.ASSIGNEE.agentId') FROM executions WHERE uid = 'e1'`:                               "a1",
		`SELECT json_extract(checkpoint, '$.view.submission') FROM executions WHERE uid = 'e1'`:                                       "the work is ready",
		`SELECT json_extract(checkpoint, '$.checkouts[0].dir') FROM executions WHERE uid = 'e1'`:                                      "/w",
		`SELECT state FROM execution_sessions WHERE id = 'ses_1'`:                                                                     "ACTIVE",
		`SELECT state FROM execution_sessions WHERE id = 'ses_2'`:                                                                     "CLOSED",
		`SELECT native_session_id FROM execution_sessions WHERE id = 'ses_1'`:                                                         "native-1",
		`SELECT count(*) FROM execution_turns WHERE attempt_id IS NOT NULL`:                                                           "2",
		`SELECT group_concat(body, ',') FROM (SELECT body FROM messages ORDER BY seq)`:                                                "go,ready,hi",
		`SELECT type || ':' || body FROM messages WHERE conversation_id IN (SELECT id FROM conversations WHERE ref_source = 'AGENT')`: "DIRECTOR:hi",
		`SELECT count(DISTINCT ref_id) || ' ' || count(*) FROM conversations WHERE ref_source = 'ISSUE'`:                              "2 2",
		`SELECT turn_id || ' ' || uncached_input || ' ' || output || ' ' || cost_usd_estimate FROM usage`:                             "trn_1 100 20 0.5",
		`SELECT issue_prefix FROM projects WHERE uid = 'p1'`:                                                                          "P",
		`SELECT integrity_check FROM pragma_integrity_check`:                                                                          "ok",
		`SELECT count(*) FROM pragma_foreign_key_check`:                                                                               "0",
		`SELECT count(*) FROM sqlite_master WHERE name IN ('tasks', 'objectives', 'turns', 'working_projects')`:                       "0",
	} {
		var got string
		if err := db.QueryRow(query).Scan(&got); err != nil || got != want {
			t.Errorf("%s = %q, want %q (%v)", query, got, want, err)
		}
	}
}

// Migration 047 removes only what it can identify as history from before
// executions existed. Anything else no execution owns, or evidence that would
// be dropped, stops the upgrade and leaves the database as it was.
func TestRuntimeConsolidationRefusesToLoseData(t *testing.T) {
	participant := `INSERT INTO participants(id, objective_id, username, agent, role, workdir, created_at, duty)
		VALUES ('par_lost', 'obj_lost', 'dev', 'CLAUDE', 'Developer', '/w', '2026-12-01T03:00:00Z', 'ASSIGNEE')`
	objective := func(created string) string {
		return `INSERT INTO objectives(id, project_id, title, status, wake_budget, created_at, updated_at)
			VALUES ('obj_lost', 'p1', 'lost', 'ACTIVE', 5, '` + created + `', '` + created + `')`
	}
	cases := map[string]struct {
		breakage []string
		refusal  string
	}{
		"a generation with turns and no execution": {
			breakage: []string{
				objective("2026-12-01T03:00:00Z"),
				participant,
				`INSERT INTO sessions(id, participant_id, workdir, state, created_at)
					VALUES ('ses_lost', 'par_lost', '/w', 'CLOSED', '2026-12-01T03:00:00Z')`,
				`INSERT INTO turns(id, session_id, seq, trigger, prompt, state, started_at)
					VALUES ('trn_lost', 'ses_lost', 1, 'START', 'p', 'SUCCEEDED', '2026-12-01T03:00:00Z')`,
			},
			refusal: "generations_no_execution_owns",
		},
		"an empty generation and no execution": {
			breakage: []string{objective("2026-12-01T03:00:00Z"), participant},
			refusal:  "generations_no_execution_owns",
		},
		"a message in a generation with no execution": {
			breakage: []string{
				objective("2026-12-01T03:00:00Z"),
				`INSERT INTO messages(id, objective_id, from_username, body, body_sha256, idempotency_key, created_at)
					VALUES ('msg_lost', 'obj_lost', 'human', 'hello', 'h', 'lost-1', '2026-12-01T03:00:00Z')`,
			},
			refusal: "generations_no_execution_owns",
		},
		"old history that belongs to an issue": {
			breakage: []string{
				objective("2026-11-10T00:00:00Z"),
				`INSERT INTO messages(id, objective_id, from_username, body, body_sha256, idempotency_key, created_at, issue_id)
					VALUES ('msg_lost', 'obj_lost', 'human', 'hello', 'h', 'lost-1', '2026-11-10T00:00:00Z', 1)`,
			},
			refusal: "generations_no_execution_owns",
		},
		"a generation two executions claim": {
			breakage: []string{
				`INSERT INTO executions(id, uid, issue_id, objective_id, phase, version, checkpoint, created_at, updated_at)
					VALUES (2, 'e2', 2, NULL, 'STOPPED', 1, '{"history":["obj_old"]}', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`,
			},
			refusal: "generations_claimed_twice",
		},
		// The notice message of the seeded review is re-keyed, so the review no
		// longer has one.
		"a review without its message": {
			breakage: []string{`UPDATE messages SET idempotency_key = 'unrelated' WHERE id = 'msg_review'`},
			refusal:  "reviews_without_a_message",
		},
		"a row that references a missing one": {
			breakage: []string{`PRAGMA foreign_keys = OFF;
				INSERT INTO message_deliveries(message_seq, recipient_username, status, created_at, updated_at)
					VALUES (999, 'rev', 'QUEUED', '2026-12-01T03:00:00Z', '2026-12-01T03:00:00Z');
				PRAGMA foreign_keys = ON`},
			refusal: "foreign key violations: 1 in message_deliveries",
		},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			path := filepath.Join(t.TempDir(), "refused.sqlite")
			old, err := openThrough(ctx, path, 43)
			if err != nil {
				t.Fatal(err)
			}
			for _, statement := range append(append([]string{}, seedRuntimeV43...), test.breakage...) {
				if _, err := old.ExecContext(ctx, statement); err != nil {
					t.Fatalf("seed %.60q: %v", statement, err)
				}
			}
			before := databaseState(t, old)
			if err := old.Close(); err != nil {
				t.Fatal(err)
			}

			db, err := Open(ctx, path)
			if err == nil {
				_ = db.Close()
				t.Fatal("the migration ran over data it would have dropped")
			}
			if !strings.Contains(err.Error(), test.refusal) {
				t.Fatalf("refused with %v, want %q", err, test.refusal)
			}

			after, err := sql.Open("sqlite", "file:"+path)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := after.Close(); err != nil {
					t.Error(err)
				}
			}()
			if got := databaseState(t, after); !maps.Equal(got, before) {
				t.Fatalf("the refused upgrade changed the database:\n%v\nwant\n%v", got, before)
			}
		})
	}
}

// databaseState is every schema object and the number of rows of every table.
func databaseState(t *testing.T, db *sql.DB) map[string]string {
	t.Helper()
	sizes, err := tableSizes(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	state := map[string]string{"version": strconv.Itoa(count(t, db, `SELECT MAX(version) FROM schema_migrations`))}
	for table, rows := range sizes {
		state["rows "+table] = strconv.Itoa(rows)
	}
	rows, err := db.Query(`SELECT type || ' ' || name, sql FROM sqlite_master WHERE sql IS NOT NULL`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var object, definition string
		if err := rows.Scan(&object, &definition); err != nil {
			t.Fatal(err)
		}
		state[object] = definition
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return state
}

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
		upgraded, err := openThrough(context.Background(), path, 45)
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

// businessTables is the whole business schema, by owning module.
var businessTables = []string{
	"projects", "repositories", "project_repositories", // project
	"agents", "roles", // team
	"knowledge",                                    // knowledge
	"issues", "issue_comments", "issue_activities", // work
	"conversations", "messages", // collaboration
	"executions", "execution_attempts", "execution_events", // execution/workflow
	"execution_participants", "execution_sessions", "execution_turns", // execution/runtime
	"deliveries", "delivery_repositories", "delivery_events", // delivery
	"usage",    // observability
	"settings", // configuration
}

func tablesIn(t *testing.T, db *sql.DB) []string {
	t.Helper()
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name <> 'schema_migrations' ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	var violations int
	if err := db.QueryRow(`SELECT count(*) FROM pragma_foreign_key_check`).Scan(&violations); err != nil || violations != 0 {
		t.Fatalf("foreign key violations = %d, err = %v", violations, err)
	}
	return names
}

func TestCleanInstallHasExactlyTheBusinessTables(t *testing.T) {
	db, err := Open(context.Background(), filepath.Join(t.TempDir(), "clean.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	got := tablesIn(t, db)
	want := slices.Sorted(slices.Values(businessTables))
	if !slices.Equal(got, want) {
		t.Fatalf("tables = %v\nwant     %v", got, want)
	}
}

func TestUpgradeFromV43HasExactlyTheBusinessTables(t *testing.T) {
	got := tablesIn(t, upgradeFrom(t, 43))
	want := slices.Sorted(slices.Values(businessTables))
	if !slices.Equal(got, want) {
		t.Fatalf("tables = %v\nwant     %v", got, want)
	}
}

// The harness is CLAUDE or CODEX wherever it is stored. Migration 049 converts
// the spelling the UI shows, in the agent's profile and in the copies of it that
// an execution keeps, and the Chat history still reaches its messages.
func TestUpgradeStoresTheHarnessAsAnEnum(t *testing.T) {
	db := upgradeFrom(t, 48,
		`INSERT INTO agents(id, uid, username, name, role, harness, configuration, updated_at) VALUES
			(1, 'a1', 'dev', 'Dev', 'Developer', 'Claude', '{"harness":"Claude","username":"dev"}', '2026-12-01T00:00:00Z'),
			(2, 'a2', 'rev', 'Rev', 'Reviewer', 'Codex', '{"harness":"Codex","username":"rev"}', '2026-12-01T00:00:00Z')`,
		`INSERT INTO harness_settings(harness, executable_path) VALUES ('Codex', '/opt/codex')`,
		`INSERT INTO projects(id, name, created_at) VALUES ('p1', 'P', '2026-12-01T00:00:00Z')`,
		`INSERT INTO chat_conversations(id, agent_id, harness, project_id, created_at, updated_at) VALUES
			(1, 1, NULL, NULL, '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z'),
			(2, NULL, 'Claude', 'p1', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`,
		`INSERT INTO chat_messages(id, conversation_id, seq, role, author, body, created_at) VALUES
			(1, 2, 1, 'DIRECTOR', 'Director', 'hi', '2026-12-01T00:00:01Z'), (2, 2, 2, 'AGENT', 'Claude', 'hello', '2026-12-01T00:00:02Z')`,
		`INSERT INTO chat_usage(message_id, provider, source, input_tokens, created_at) VALUES (2, 'Claude', 'ACP', 10, '2026-12-01T00:00:02Z')`)
	for query, want := range map[string]string{
		`SELECT group_concat(harness, ',') FROM (SELECT harness FROM agents ORDER BY id)`: "CLAUDE,CODEX",
		`SELECT value FROM settings WHERE key = 'harness_paths'`:                          `{"CODEX":"/opt/codex"}`,
		`SELECT ref_id FROM conversations WHERE ref_source = 'HARNESS'`:                   "CLAUDE",
		`SELECT provider FROM usage WHERE message_seq IS NOT NULL`:                        "CLAUDE",
		`SELECT count(*) FROM messages WHERE type IN ('DIRECTOR', 'AGENT')`:               "2",
		`SELECT from_username FROM messages WHERE type = 'AGENT'`:                         "Claude",
		`SELECT count(*) FROM pragma_foreign_key_check`:                                   "0",
	} {
		var got string
		if err := db.QueryRow(query).Scan(&got); err != nil || got != want {
			t.Errorf("%s = %q, want %q (%v)", query, got, want, err)
		}
	}
}

func TestUpgradeGivesProjectsAndRepositoriesAnInternalKey(t *testing.T) {
	const sources = `{"docs":["https://example.com/spec"]}`
	const dependencies = `[{"upstream":"r1","downstream":"r2","kinds":["UPSTREAM_MERGE"],"module":"","version":""}]`
	const at = `'2026-12-01T00:00:00Z'`
	db := upgradeFrom(t, 49,
		`INSERT INTO repositories(id, canonical_id, name, local_path, created_at) VALUES
			('r1', 'github.com/acme/api', 'api', '/work/api', `+at+`), ('r2', '/work/web', 'web', '/work/web', `+at+`)`,
		`INSERT INTO projects(id, name, description, created_at, default_repository_id, sources, delivery_dependencies) VALUES
			('p1', 'One', 'first', `+at+`, 'r2', '`+sources+`', '`+dependencies+`'), ('p2', 'Two', '', `+at+`, NULL, '{}', '[]')`,
		`INSERT INTO project_repositories(project_id, repository_id, created_at) VALUES ('p1', 'r1', `+at+`), ('p1', 'r2', `+at+`)`,
		`INSERT INTO issues(id, uid, issue_key, project_id, repository_id, title, created_at, updated_at, record)
			VALUES (1, 'i1', 'ONE-1', 'p1', 'r1', 'Work', `+at+`, `+at+`, '{}'), (2, 'i2', '', NULL, NULL, 'Loose', `+at+`, `+at+`, '{}')`,
		`INSERT INTO executions(id, uid, issue_id, phase, version, checkpoint, created_at, updated_at)
			VALUES (1, 'e1', 1, 'ACCEPTED', 1, '{}', `+at+`, `+at+`)`,
		`INSERT INTO execution_attempts(id, execution_id, number, status, started_at, updated_at) VALUES (1, 1, 1, 'ACCEPTED', `+at+`, `+at+`)`,
		`INSERT INTO delivery_groups(id, uid, attempt_id, issue_id, policy, status, plan_revision, plan, created_at, updated_at)
			VALUES (1, 'g1', 1, 1, 'EXPORT_PATCHES', 'COMPLETED', 'abc', '{}', `+at+`, `+at+`)`,
		`INSERT INTO repository_deliveries(id, uid, group_id, repository_id, path, stage, base_commit, snapshot_commit, patch_sha256, target_branch, delivery_branch, status, created_at, updated_at)
			VALUES (1, 'd1', 1, 'r2', '/work/web', 0, 'a', 'b', 'c', 'main', 'delivery/one', 'COMPLETED', `+at+`, `+at+`)`,
		`INSERT INTO chat_conversations(id, agent_id, harness, project_id, created_at, updated_at) VALUES
			(1, NULL, 'CODEX', 'p1', `+at+`, `+at+`), (2, NULL, 'CLAUDE', NULL, `+at+`, `+at+`)`,
		`UPDATE desktop_settings SET selected_project_id = 'p2' WHERE id = 1`)
	for query, want := range map[string]string{
		`SELECT group_concat(uid || ':' || id, ',') FROM (SELECT uid, id FROM projects ORDER BY id)`:     "p1:1,p2:2",
		`SELECT group_concat(uid || ':' || id, ',') FROM (SELECT uid, id FROM repositories ORDER BY id)`: "r1:1,r2:2",
		`SELECT typeof(project_id) || typeof(repository_id) FROM issues WHERE id = 1`:                    "integerinteger",
		`SELECT p.uid || '/' || r.uid FROM issues i JOIN projects p ON p.id = i.project_id
			JOIN repositories r ON r.id = i.repository_id WHERE i.uid = 'i1'`: "p1/r1",
		`SELECT count(*) FROM issues WHERE project_id IS NULL AND repository_id IS NULL`:                        "1",
		`SELECT r.uid FROM projects p JOIN repositories r ON r.id = p.default_repository_id WHERE p.uid = 'p1'`: "r2",
		`SELECT sources FROM projects WHERE uid = 'p1'`:                                                         sources,
		`SELECT count(*) FROM pragma_table_info('projects') WHERE name = 'delivery_dependencies'`:               "0",
		`SELECT count(*) FROM project_repositories`:                                                             "2",
		`SELECT r.uid FROM delivery_repositories d JOIN repositories r ON r.id = d.repository_id`:               "r2",
		`SELECT p.uid FROM conversations c JOIN projects p ON p.id = c.project_id WHERE c.ref_id = 'CODEX'`:     "p1",
		`SELECT json_extract(value, '$') FROM settings WHERE key = 'selected_project'`:                          "p2",
		`SELECT count(*) FROM pragma_foreign_key_check`:                                                         "0",
	} {
		var got string
		if err := db.QueryRow(query).Scan(&got); err != nil || got != want {
			t.Errorf("%s = %q, want %q (%v)", query, got, want, err)
		}
	}
	for _, statement := range []string{
		`INSERT INTO projects(uid, name, created_at) VALUES ('p1', 'Again', ` + at + `)`,
		`INSERT INTO repositories(uid, canonical_id, name, created_at) VALUES ('r3', '/work/web', 'copy', ` + at + `)`,
		`INSERT INTO chat_conversations(harness, project_id, created_at, updated_at) VALUES ('CODEX', 1, ` + at + `, ` + at + `)`,
		`UPDATE issues SET project_id = 99 WHERE id = 1`,
	} {
		if _, err := db.Exec(statement); err == nil {
			t.Errorf("the database accepted: %s", statement)
		}
	}
}

func TestUpgradeMovesTheAgentEffortOutOfItsProfileCopy(t *testing.T) {
	const at = `'2026-12-01T00:00:00Z'`
	db := upgradeFrom(t, 50,
		`INSERT INTO agents(id, uid, username, name, role, harness, configuration, updated_at) VALUES
			(1, 'a1', 'one', 'One', 'Developer', 'CLAUDE', '{"effort":"high"}', `+at+`),
			(2, 'a2', 'two', 'Two', 'Developer', 'CODEX', '{"id":"x"}', `+at+`),
			(3, 'a3', 'three', 'Three', 'Developer', 'CODEX', '{"effort":3}', `+at+`),
			(4, 'a4', 'four', 'Four', 'Reviewer', 'CODEX', '[]', `+at+`)`,
		`INSERT INTO projects(uid, name, created_at) VALUES ('p', 'P', `+at+`)`,
		`INSERT INTO issues(id, uid, project_id, title, assignee_id, created_at, updated_at, record) VALUES (1, 'i1', 1, 'T', 1, `+at+`, `+at+`, '{}')`)
	for query, want := range map[string]string{
		`SELECT group_concat(effort, ',') FROM (SELECT effort FROM agents ORDER BY id)`: "high,,,",
		`SELECT count(*) FROM pragma_table_info('agents') WHERE name = 'configuration'`: "0",
		`SELECT a.username FROM issues i JOIN agents a ON a.id = i.assignee_id`:         "one",
		`SELECT count(*) FROM pragma_foreign_key_check`:                                 "0",
	} {
		var got string
		if err := db.QueryRow(query).Scan(&got); err != nil || got != want {
			t.Errorf("%s = %q, want %q (%v)", query, got, want, err)
		}
	}
	if _, err := db.Exec(`INSERT INTO agents(uid, username, name, role, harness, updated_at) VALUES ('a5', 'five', 'Five', 'Developer', 'Claude', ` + at + `)`); err == nil {
		t.Error("the database accepted a harness that is not an enum value")
	}
}

// The schema, not the code, keeps a conversation's references real and a
// message of the kind its conversation holds: a reference names an entity that
// exists, one conversation serves a scope, a review carries its verdict and a
// chat message carries nothing of the issue mail.
func TestConversationsAndMessagesRefuseWhatTheirTypesDoNotAllow(t *testing.T) {
	const at = `'2026-12-01T00:00:00Z'`
	db := upgradeFrom(t, LatestVersion(),
		`INSERT INTO issues(id, uid, title, created_at, updated_at, record) VALUES (1, 'i1', 'T', `+at+`, `+at+`, '{}')`,
		`INSERT INTO conversations(ref_source, ref_id, created_at, updated_at) VALUES ('ISSUE', 'i1', `+at+`, `+at+`)`,
		`INSERT INTO conversations(ref_source, ref_id, created_at, updated_at) VALUES ('HARNESS', 'CODEX', `+at+`, `+at+`)`)
	for name, statement := range map[string]string{
		"a reference to an issue that does not exist":  `INSERT INTO conversations(ref_source, ref_id, created_at, updated_at) VALUES ('ISSUE', 'gone', ` + at + `, ` + at + `)`,
		"a second conversation of the same scope":      `INSERT INTO conversations(ref_source, ref_id, created_at, updated_at) VALUES ('ISSUE', 'i1', ` + at + `, ` + at + `)`,
		"a harness that is not an enum value":          `INSERT INTO conversations(ref_source, ref_id, created_at, updated_at) VALUES ('HARNESS', 'Codex', ` + at + `, ` + at + `)`,
		"a review without a verdict":                   `INSERT INTO messages(id, conversation_id, type, generation, from_username, body, body_sha256, idempotency_key, created_at) VALUES ('m1', 1, 'REVIEW', 'g', 'rev', 'b', 'x', 'k1', ` + at + `)`,
		"mail with a verdict":                          `INSERT INTO messages(id, conversation_id, type, generation, from_username, body, body_sha256, idempotency_key, verdict, summary, verification, created_at) VALUES ('m2', 1, 'MAIL', 'g', 'dev', 'b', 'x', 'k2', 'APPROVED', 's', 'v', ` + at + `)`,
		"mail without an idempotency key":              `INSERT INTO messages(id, conversation_id, type, generation, from_username, body, body_sha256, created_at) VALUES ('m3', 1, 'MAIL', 'g', 'dev', 'b', 'x', ` + at + `)`,
		"a chat message in an issue conversation":      `INSERT INTO messages(conversation_id, type, from_username, body, created_at) VALUES (1, 'AGENT', 'Emma', 'b', ` + at + `)`,
		"issue mail in a chat":                         `INSERT INTO messages(id, conversation_id, type, generation, from_username, body, body_sha256, idempotency_key, created_at) VALUES ('m4', 2, 'MAIL', 'g', 'dev', 'b', 'x', 'k4', ` + at + `)`,
		"a usage record of neither a turn nor a reply": `INSERT INTO usage(provider, created_at) VALUES ('CLAUDE', ` + at + `)`,
		"deleting an issue that has a conversation":    `DELETE FROM issues WHERE id = 1`,
	} {
		if _, err := db.Exec(statement); err == nil {
			t.Errorf("the database accepted %s", name)
		}
	}
	if _, err := db.Exec(`INSERT INTO messages(id, conversation_id, type, generation, from_username, body, body_sha256, idempotency_key, verdict, summary, verification, created_at)
		VALUES ('m5', 1, 'REVIEW', 'g', 'rev', 'b', 'x', 'review-r1', 'APPROVED', 's', 'v', ` + at + `)`); err != nil {
		t.Errorf("a review with its verdict was refused: %v", err)
	}
}

func TestUpgradeKeepsTheOperationLedgerOnTheRepositoryDelivery(t *testing.T) {
	const at = `'2026-12-01T00:00:00Z'`
	db := upgradeFrom(t, 54,
		`INSERT INTO repositories(id, uid, canonical_id, name, local_path, created_at) VALUES
			(1, 'r1', 'github.com/acme/lib', 'lib', '/work/lib', `+at+`), (2, 'r2', 'github.com/acme/api', 'api', '/work/api', `+at+`)`,
		`INSERT INTO issues(id, uid, issue_key, title, created_at, updated_at, record) VALUES (1, 'i1', 'ONE-1', 'Work', `+at+`, `+at+`, '{}')`,
		`INSERT INTO executions(id, uid, issue_id, phase, version, checkpoint, created_at, updated_at)
			VALUES (1, 'e1', 1, 'ACCEPTED', 1, '{}', `+at+`, `+at+`)`,
		`INSERT INTO execution_attempts(id, execution_id, number, status, started_at, updated_at) VALUES (1, 1, 1, 'ACCEPTED', `+at+`, `+at+`)`,
		`INSERT INTO delivery_groups(id, uid, attempt_id, issue_id, policy, status, plan_revision, plan, created_at, updated_at)
			VALUES (1, 'g1', 1, 1, 'PULL_REQUESTS', 'PLANNED', 'abc', '{}', `+at+`, `+at+`)`,
		`INSERT INTO repository_deliveries(id, uid, group_id, repository_id, path, stage, base_commit, snapshot_commit, patch_sha256, target_branch, delivery_branch, status, created_at, updated_at) VALUES
			(1, 'd1', 1, 1, '/work/lib', 0, 'a', 'b', 'c', 'main', 'delivery/lib', 'PENDING', `+at+`, `+at+`),
			(2, 'd2', 1, 2, '/work/api', 1, 'a', 'b', 'c', 'main', 'delivery/api', 'PENDING', `+at+`, `+at+`)`,
		`INSERT INTO delivery_gates(downstream_id, upstream_id, kind, status, module, version, detail, checked_at) VALUES
			(2, 1, 'UPSTREAM_MERGE', 'PENDING', '', '', 'Waiting.', NULL)`,
		`INSERT INTO delivery_operations(delivery_id, kind, idempotency_key, status, intent, result, error, attempts, created_at, updated_at) VALUES
			(1, 'PUSH', 'd1:PUSH', 'SUCCEEDED', '{"branch":"delivery/lib"}', '{}', '', 1, `+at+`, `+at+`),
			(1, 'CREATE_PR', 'd1:CREATE_PR', 'PENDING', '{"head":"delivery/lib"}', '{}', '', 2, `+at+`, `+at+`)`)
	for query, want := range map[string]string{
		`SELECT count(*) FROM sqlite_master WHERE name IN ('delivery_gates','delivery_operations','delivery_groups','repository_deliveries')`:                   "0",
		`SELECT count(*) FROM pragma_table_info('delivery_repositories') WHERE name IN ('gates','stage')`:                                                       "0",
		`SELECT operations FROM delivery_repositories WHERE uid = 'd2'`:                                                                                         "{}",
		`SELECT json_extract(operations, '$.PUSH.status') || json_extract(operations, '$.PUSH.intent.branch') FROM delivery_repositories WHERE uid = 'd1'`:      "SUCCEEDEDdelivery/lib",
		`SELECT json_extract(operations, '$.CREATE_PR.status') || json_extract(operations, '$.CREATE_PR.attempts') FROM delivery_repositories WHERE uid = 'd1'`: "PENDING2",
		`SELECT count(*) FROM deliveries`:               "1",
		`SELECT count(*) FROM pragma_foreign_key_check`: "0",
	} {
		var got string
		if err := db.QueryRow(query).Scan(&got); err != nil || got != want {
			t.Errorf("%s = %q, want %q (%v)", query, got, want, err)
		}
	}
	pending, err := NewStore(db).PendingOperations(context.Background())
	if err != nil || len(pending) != 1 || pending[0].Kind != delivery.CreatePullRequest {
		t.Fatalf("an operation without an outcome must survive the upgrade: %+v, %v", pending, err)
	}
}

func TestUpgradeEndsDeliveryAtTheDraftPullRequest(t *testing.T) {
	const at = `'2026-12-01T00:00:00Z'`
	const ledger = `'{"PUSH":{"status":"SUCCEEDED","intent":{},"result":{},"error":"","attempts":1,"createdAt":"2026-12-01T00:00:00Z","updatedAt":"2026-12-01T00:00:00Z"},` +
		`"MERGE":{"status":"PENDING","intent":{},"result":{},"error":"","attempts":1,"createdAt":"2026-12-01T00:00:00Z","updatedAt":"2026-12-01T00:00:00Z"}}'`
	db := upgradeFrom(t, 55,
		`INSERT INTO repositories(id, uid, canonical_id, name, local_path, created_at) VALUES
			(1, 'r1', 'github.com/acme/lib', 'lib', '/work/lib', `+at+`), (2, 'r2', 'github.com/acme/api', 'api', '/work/api', `+at+`)`,
		`INSERT INTO issues(id, uid, issue_key, title, status, created_at, updated_at, record) VALUES
			(1, 'i1', 'ONE-1', 'Waiting', 'IN_REVIEW', `+at+`, `+at+`, '{"status":"IN_REVIEW"}'),
			(2, 'i2', 'ONE-2', 'Open', 'IN_REVIEW', `+at+`, `+at+`, '{"status":"IN_REVIEW"}')`,
		`INSERT INTO executions(id, uid, issue_id, phase, version, checkpoint, created_at, updated_at) VALUES
			(1, 'e1', 1, 'ACCEPTED', 1, '{}', `+at+`, `+at+`), (2, 'e2', 2, 'ACCEPTED', 1, '{}', `+at+`, `+at+`)`,
		`INSERT INTO execution_attempts(id, execution_id, number, status, started_at, updated_at) VALUES
			(1, 1, 1, 'ACCEPTED', `+at+`, `+at+`), (2, 2, 1, 'ACCEPTED', `+at+`, `+at+`)`,
		`INSERT INTO deliveries(id, uid, attempt_id, issue_id, policy, status, plan_revision, plan, created_at, updated_at) VALUES
			(1, 'g1', 1, 1, 'PULL_REQUESTS', 'RUNNING', 'abc', '{"subject":"ONE-1","dependencies":[],"stages":[["a"]]}', `+at+`, `+at+`),
			(2, 'g2', 2, 2, 'PULL_REQUESTS', 'RUNNING', 'def', '{}', `+at+`, `+at+`)`,
		`INSERT INTO delivery_repositories(id, uid, group_id, repository_id, path, stage, base_commit, snapshot_commit, patch_sha256, target_branch,
				delivery_branch, status, recovery_class, failure_reason, pr_number, pr_url, pr_head, merge_authorized_head, operations, created_at, updated_at) VALUES
			(1, 'd1', 1, 1, '/work/lib', 0, 'a', 'b', 'c', 'main', 'delivery/lib', 'MERGING', 'NONE', '', 7, 'https://github.com/acme/lib/pull/7', 'h1', 'h1',
				`+ledger+`, `+at+`, `+at+`),
			(2, 'd2', 1, 2, '/work/api', 1, 'a', 'b', 'c', 'main', 'delivery/api', 'BLOCKED', 'WAITING', 'Upstream failed.', 0, '', '', '', '{}', `+at+`, `+at+`),
			(3, 'd3', 2, 1, '/work/lib', 0, 'a', 'b', 'c', 'main', 'delivery/lib2', 'READY_TO_MERGE', 'NONE', '', 8, 'https://github.com/acme/lib/pull/8', 'h2', '', '{}', `+at+`, `+at+`)`,
		`INSERT INTO delivery_events(group_id, delivery_id, seq, kind, status, actor, summary, created_at) VALUES
			(1, 1, 1, 'CI_PASSED', 'READY_TO_MERGE', 'PROVIDER', 'Checks passed.', `+at+`)`)
	for query, want := range map[string]string{
		`SELECT status || ':' || recovery_class || ':' || coalesce(completed_at, '') FROM delivery_repositories WHERE uid = 'd1'`:                                                                           "COMPLETED:NONE:2026-12-01T00:00:00Z",
		`SELECT status || ':' || recovery_class || ':' || failure_reason FROM delivery_repositories WHERE uid = 'd2'`:                                                                                       "PENDING:NONE:",
		`SELECT pr_url FROM delivery_repositories WHERE uid = 'd1'`:                                                                                                                                         "https://github.com/acme/lib/pull/7",
		`SELECT group_concat(key) FROM delivery_repositories, json_each(operations) WHERE uid = 'd1'`:                                                                                                       "PUSH",
		`SELECT status FROM deliveries WHERE uid = 'g1'`:                                                                                                                                                    "RUNNING",
		`SELECT status || ':' || coalesce(completed_at, '') FROM deliveries WHERE uid = 'g2'`:                                                                                                               "COMPLETED:2026-12-01T00:00:00Z",
		`SELECT status FROM issues WHERE uid = 'i1'`:                                                                                                                                                        "IN_REVIEW",
		`SELECT status || ':' || json_extract(record, '$.status') FROM issues WHERE uid = 'i2'`:                                                                                                             "DONE:DONE",
		`SELECT count(*) FROM issue_activities WHERE issue_id = 2 AND summary = 'IN_REVIEW -> DONE'`:                                                                                                        "1",
		`SELECT actor FROM delivery_events WHERE kind = 'CI_PASSED'`:                                                                                                                                        "RUNTIME",
		`SELECT count(*) FROM delivery_events WHERE kind = 'DELIVERY_SIMPLIFIED'`:                                                                                                                           "3",
		`SELECT count(*) FROM delivery_events WHERE group_id = 2 AND kind = 'GROUP_COMPLETED'`:                                                                                                              "1",
		`SELECT json_extract(plan, '$.subject') || ifnull(json_extract(plan, '$.stages'), '-') FROM deliveries WHERE uid = 'g1'`:                                                                            "ONE-1-",
		`SELECT count(*) FROM pragma_table_info('delivery_repositories') WHERE name IN ('stage','ci_status','approval_status','protection_status','merge_authorized_head','merged_commit','next_check_at')`: "0",
		`SELECT count(*) FROM pragma_table_info('deliveries') WHERE name = 'dependency_confirmed_at'`:                                                                                                       "0",
		`SELECT count(*) FROM pragma_foreign_key_check`:                                                                                                                                                     "0",
	} {
		var got string
		if err := db.QueryRow(query).Scan(&got); err != nil || got != want {
			t.Errorf("%s = %q, want %q (%v)", query, got, want, err)
		}
	}
	for _, statement := range []string{
		`UPDATE delivery_repositories SET status = 'MERGING' WHERE uid = 'd1'`,
		`UPDATE delivery_repositories SET recovery_class = 'WAITING' WHERE uid = 'd2'`,
		`INSERT INTO delivery_events(group_id, seq, kind, actor, summary, created_at) VALUES (1, 99, 'X', 'PROVIDER', 'x', ` + at + `)`,
	} {
		if _, err := db.Exec(statement); err == nil {
			t.Errorf("the database accepted: %s", statement)
		}
	}
}
