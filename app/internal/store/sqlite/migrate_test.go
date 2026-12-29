package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	objectiveapi "github.com/anvh2/agentic-engineering/app/api/objective"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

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
	upgraded, err := openThrough(ctx, path, lastLegacyVersion)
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

const lastLegacyVersion = 56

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

			// The guard refuses the upgrade, so the legacy rows are never
			// migrated. The Owner accepted resetting legacy data before
			// release: the refused database is set aside unchanged, a report
			// names it with the refusal, and the application starts fresh.
			db, err := Open(ctx, path)
			if err != nil {
				t.Fatalf("a refused legacy upgrade keeps the application from starting: %v", err)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			reports := filesMatching(t, path+".legacy-v43-*.report.json")
			if len(reports) != 1 {
				t.Fatalf("legacy reports = %v, want one", reports)
			}
			raw, err := os.ReadFile(reports[0])
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(raw), test.refusal) {
				t.Fatalf("report %s does not name the refusal %q", raw, test.refusal)
			}
			aside := strings.TrimSuffix(reports[0], ".report.json")
			after, err := sql.Open("sqlite", "file:"+aside)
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

var businessTables = []string{
	"projects", "repositories", "project_repositories",
	"agents", "roles",
	"knowledge",
	"issues", "issue_comments", "issue_activities",
	"conversations", "messages",
	"executions", "execution_attempts", "execution_events",
	"execution_participants", "execution_sessions", "execution_turns",
	"deliveries", "delivery_repositories", "delivery_events",
	"usage",
	"settings",
}

// laterTables were added after the last legacy version, so an upgrade that
// stops there does not have them.
var laterTables = []string{"documents", "document_revisions", "document_links", "evidence", "objectives", "objective_events", "memory_sections", "memory_text"}

func tablesIn(t *testing.T, db *sql.DB) []string {
	t.Helper()
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name <> 'schema_migrations' AND name NOT GLOB 'memory_text_*' ORDER BY name`)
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
	want := slices.Sorted(slices.Values(slices.Concat(businessTables, laterTables)))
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

// upgradeFrom061 builds a v061 database holding a plan with two revisions, an
// issue link and a conversation link, then applies migration 062.
func upgradeFrom061(t *testing.T) *sql.DB {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v061.sqlite")
	db, err := openThrough(ctx, path, 61)
	if err != nil {
		t.Fatal(err)
	}
	const at = `'2026-12-25T08:00:00Z'`
	for _, seed := range []string{
		`INSERT INTO projects(id, name, description, key, delivery_policy, metadata, created_at, updated_at) VALUES (1, 'Antra', '', 'AEP', 'KEEP_ISOLATED', '{}', ` + at + `, ` + at + `)`,
		`INSERT INTO documents(id, uid, key, project_id, type, title, revision, approved_revision, orchestration, follow_ups, conversation_id, author, version, created_at, updated_at)
			VALUES (1, 'u1', 'AEP-PLAN-1', 1, 'PLAN', 'Retry', 2, 1, 'RUNNING', 'ON', NULL, 'lead', 3, ` + at + `, ` + at + `),
			       (2, 'u2', 'AEP-DOC-1', 1, 'GENERAL', 'Notes', 1, 0, 'IDLE', 'HELD', NULL, 'Owner', 1, ` + at + `, ` + at + `)`,
		`INSERT INTO document_revisions(id, uid, document_id, number, base, title, content, content_sha256, author, actor, note, approved_at, approved_by, created_at)
			VALUES (1, 'r1', 1, 1, 0, 'Retry', '# One', 'a1', 'lead', 'RUNTIME', '', ` + at + `, 'Owner', ` + at + `),
			       (2, 'r2', 1, 2, 1, 'Retry', '# Two', 'a2', 'lead', 'RUNTIME', 'edit', NULL, '', ` + at + `),
			       (3, 'r3', 2, 1, 0, 'Notes', 'n', 'a3', 'Owner', 'HUMAN', '', NULL, '', ` + at + `)`,
		`INSERT INTO document_links(id, document_id, revision, kind, target_id, depends_on, created_at) VALUES (1, 1, 1, 'ISSUE', 7, '[3]', ` + at + `), (2, 1, 2, 'CONVERSATION', 1, '[]', ` + at + `)`,
	} {
		if _, err := db.ExecContext(ctx, seed); err != nil {
			t.Fatalf("seed %.60q: %v", seed, err)
		}
	}
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	if err := applyMigrations(ctx, db, migrations[:62], nil); err != nil {
		t.Fatalf("upgrade from 61: %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return db
}

func TestUpgradeFrom061KeepsEveryDocumentRevisionAndLink(t *testing.T) {
	db := upgradeFrom061(t)
	for query, want := range map[string]string{
		`SELECT count(*) FROM documents`:          "2",
		`SELECT count(*) FROM document_revisions`: "3",
		`SELECT count(*) FROM document_links`:     "2",
		`SELECT key || '|' || type || '|' || revision || '|' || approved_revision || '|' || orchestration || '|' || follow_ups || '|' || version || '|' || coalesce(conversation_id, 'none') || '|' || coalesce(plan_id, 'none')
			FROM documents WHERE id = 1`: "AEP-PLAN-1|PLAN|2|1|RUNNING|ON|3|none|none",
		`SELECT follow_ups FROM documents WHERE id = 2`:                                                                                "HELD",
		`SELECT group_concat(subject, ',') FROM (SELECT subject FROM document_revisions ORDER BY id)`:                                  "{},{},{}",
		`SELECT approved_by FROM document_revisions WHERE id = 1`:                                                                      "Owner",
		`SELECT depends_on FROM document_links WHERE kind = 'ISSUE'`:                                                                   "[3]",
		`SELECT count(*) FROM pragma_foreign_key_check`:                                                                                "0",
		`SELECT group_concat("table" || '>' || "from", ',') FROM (SELECT * FROM pragma_foreign_key_list('documents') ORDER BY "from")`: "conversations>conversation_id,documents>plan_id,projects>project_id",
		`SELECT count(*) FROM sqlite_master WHERE name IN ('ix_documents_project_id', 'trg_document_revisions_approved', 'trg_document_revisions_kept', 'trg_evidence_immutable', 'trg_evidence_kept')`: "5",
	} {
		var got string
		if err := db.QueryRow(query).Scan(&got); err != nil || got != want {
			t.Errorf("%s = %q, want %q (%v)", query, got, want, err)
		}
	}
	// The references to documents still point at the rebuilt table.
	var next int64
	if err := db.QueryRow(`INSERT INTO documents(uid, key, project_id, type, title, author, created_at, updated_at) VALUES ('u3', 'AEP-PLAN-2', 1, 'PLAN', 'Next', 'lead', '2026-12-25T09:00:00Z', '2026-12-25T09:00:00Z') RETURNING id`).Scan(&next); err != nil || next != 3 {
		t.Fatalf("the next document id = %d, %v, want 3", next, err)
	}
	if _, err := db.Exec(`DELETE FROM documents WHERE id = 1`); err == nil {
		t.Error("a document with revisions was deleted: the references were lost in the rebuild")
	}
}

func TestMigration062RefusesWhatItGuards(t *testing.T) {
	db := upgradeFrom061(t)
	const at = `'2026-12-26T08:00:00Z'`
	const evidence = `INSERT INTO evidence(uid, project_id, document_id, number, kind, provenance, recorded_by, role, summary, created_at) VALUES `
	sha := strings.Repeat("a", 40)
	for name, statement := range map[string]string{
		"a report without a plan":                  `INSERT INTO documents(uid, key, project_id, type, title, author, created_at, updated_at) VALUES ('x1', 'AEP-REPORT-1', 1, 'REPORT', 'R', 'lead', ` + at + `, ` + at + `)`,
		"a plan reference on a plan":               `INSERT INTO documents(uid, key, project_id, type, title, plan_id, author, created_at, updated_at) VALUES ('x2', 'AEP-PLAN-9', 1, 'PLAN', 'P', 1, 'lead', ` + at + `, ` + at + `)`,
		"a report of a document that is no plan":   `INSERT INTO documents(uid, key, project_id, type, title, plan_id, author, created_at, updated_at) VALUES ('x3', 'AEP-REPORT-2', 1, 'REPORT', 'R', 2, 'lead', ` + at + `, ` + at + `)`,
		"a revision subject that is not an object": `INSERT INTO document_revisions(uid, document_id, number, base, title, content, content_sha256, author, actor, subject, created_at) VALUES ('s1', 2, 2, 1, 'Notes', 'n', 'a', 'Owner', 'HUMAN', '[]', ` + at + `)`,
		"evidence of an unknown kind":              evidence + `('e1', 1, 1, 1, 'VIDEO', 'AGENT', 'dev', 'Developer', 's', ` + at + `)`,
		"a check without a repository":             evidence + `('e2', 1, 1, 1, 'CHECK', 'AGENT', 'dev', 'Developer', 's', ` + at + `)`,
		"evidence of a document that is no plan":   evidence + `('e3', 1, 2, 1, 'NOTE', 'AGENT', 'dev', 'Developer', 's', ` + at + `)`,
		"a commit without a repository":            `INSERT INTO evidence(uid, project_id, document_id, number, kind, provenance, recorded_by, role, commit_sha, summary, created_at) VALUES ('e4', 1, 1, 1, 'NOTE', 'AGENT', 'dev', 'Developer', '` + sha + `', 's', ` + at + `)`,
		"a screenshot without an image":            evidence + `('e5', 1, 1, 1, 'SCREENSHOT', 'AGENT', 'dev', 'Developer', 's', ` + at + `)`,
		"output above 16 KB":                       `INSERT INTO evidence(uid, project_id, document_id, number, kind, provenance, recorded_by, role, summary, output, created_at) VALUES ('e6', 1, 1, 1, 'NOTE', 'AGENT', 'dev', 'Developer', 's', hex(zeroblob(9000)), ` + at + `)`,
	} {
		if _, err := db.Exec(statement); err == nil {
			t.Errorf("the database accepted %s", name)
		}
	}
	if _, err := db.Exec(evidence + `('ok', 1, 1, 1, 'NOTE', 'AGENT', 'dev', 'Developer', 'fine', ` + at + `)`); err != nil {
		t.Fatalf("a note was refused: %v", err)
	}
	if _, err := db.Exec(evidence + `('dup', 1, 1, 1, 'NOTE', 'AGENT', 'dev', 'Developer', 'again', ` + at + `)`); err == nil {
		t.Error("two records took the same EV number of a plan")
	}
	for _, statement := range []string{`UPDATE evidence SET summary = 'changed'`, `DELETE FROM evidence`, `UPDATE document_revisions SET subject = '{"verdict":"READY"}' WHERE id = 3`} {
		if _, err := db.Exec(statement); err == nil {
			t.Errorf("the database accepted: %s", statement)
		}
	}
}

// seedPlansV62 holds what the objective migration must carry over: two plans
// in one conversation, one running with a pending revision and one stopped; a
// draft plan in another; a report and a standalone document; a running
// execution; a dependency across the plans; and a plan issue that is in
// another project now.
const seedPlansV62 = `
INSERT INTO projects(id, name, description, key, delivery_policy, metadata, created_at, updated_at) VALUES
	(1, 'Antra', '', 'AEP', 'KEEP_ISOLATED', '{}', '2026-12-25T08:00:00Z', '2026-12-25T08:00:00Z'),
	(2, 'Web', '', 'WEB', 'KEEP_ISOLATED', '{}', '2026-12-25T08:00:00Z', '2026-12-25T08:00:00Z');
INSERT INTO roles(id, name, created_at, updated_at) VALUES (1, 'Lead', '2026-12-25T08:00:00Z', '2026-12-25T08:00:00Z');
INSERT INTO agents(id, username, name, role_id, harness, created_at, updated_at)
	VALUES (1, 'lead', 'Lead', 1, 'CLAUDE', '2026-12-25T08:00:00Z', '2026-12-25T08:00:00Z');
INSERT INTO conversations(id, project_id, ref_id, type, created_at, updated_at) VALUES
	(6, 1, '1', 'AGENT', '2026-12-25T08:00:00Z', '2026-12-25T08:00:00Z'), (7, 1, '1', 'AGENT', '2026-12-25T08:00:00Z', '2026-12-25T08:00:00Z');
INSERT INTO messages(id, conversation_id, type, sender_type, sender, content, metadata, created_at, updated_at)
	VALUES (1, 6, 'TEXT', 'SYSTEM', 'system', 'AEP-1 was reviewed', '{"plan_event":{"key":"u1:1:reviewed"}}', '2026-12-25T09:00:00Z', '2026-12-25T09:00:00Z');
INSERT INTO issues(id, key, project_id, title, status, version, created_at, updated_at) VALUES
	(1, 'AEP-1', 1, 'First', 'IN_PROGRESS', 4, '2026-12-25T08:00:00Z', '2026-12-25T09:00:00Z'),
	(2, 'AEP-2', 1, 'Second', 'TODO', 1, '2026-12-25T08:00:00Z', '2026-12-25T08:00:00Z'),
	(3, 'AEP-3', 1, 'Third', 'TODO', 1, '2026-12-25T08:00:00Z', '2026-12-25T08:00:00Z'),
	(4, 'WEB-1', 2, 'Moved', 'TODO', 1, '2026-12-25T08:00:00Z', '2026-12-25T08:00:00Z'),
	(5, 'AEP-5', 1, 'Standalone', 'TODO', 1, '2026-12-25T08:00:00Z', '2026-12-25T08:00:00Z');
INSERT INTO executions(id, issue_id, phase, version, metadata, created_at, updated_at)
	VALUES (1, 1, 'RUNNING', 3, '{"request":{},"review_rounds":2}', '2026-12-25T08:30:00Z', '2026-12-25T09:00:00Z');
INSERT INTO documents(id, uid, key, project_id, type, title, revision, approved_revision, orchestration, follow_ups, conversation_id, plan_id, author, version, created_at, updated_at) VALUES
	(1, 'u1', 'AEP-PLAN-1', 1, 'PLAN', 'Retry', 2, 1, 'RUNNING', 'ON', 6, NULL, 'lead', 3, '2026-12-25T08:00:00Z', '2026-12-25T10:00:00Z'),
	(2, 'u2', 'AEP-DOC-1', 1, 'GENERAL', 'Notes', 1, 0, 'IDLE', 'OFF', 6, NULL, 'Owner', 1, '2026-12-25T08:00:00Z', '2026-12-25T08:00:00Z'),
	(3, 'u3', 'AEP-PLAN-2', 1, 'PLAN', 'Usage', 1, 1, 'STOPPED', 'OFF', 6, NULL, 'lead', 2, '2026-12-25T08:00:00Z', '2026-12-25T08:00:00Z'),
	(4, 'u4', 'AEP-PLAN-3', 1, 'PLAN', 'Draft', 1, 0, 'IDLE', 'OFF', 7, NULL, 'lead', 1, '2026-12-25T08:00:00Z', '2026-12-25T08:00:00Z'),
	(5, 'u5', 'AEP-REPORT-1', 1, 'REPORT', 'Delivery', 1, 0, 'IDLE', 'OFF', NULL, 1, 'lead', 1, '2026-12-25T08:00:00Z', '2026-12-25T08:00:00Z');
INSERT INTO document_revisions(id, uid, document_id, number, base, title, content, content_sha256, author, actor, note, approved_at, approved_by, created_at) VALUES
	(1, 'r1', 1, 1, 0, 'Retry v1', '# One', 'a1', 'lead', 'RUNTIME', '', '2026-12-25T08:10:00Z', 'Owner', '2026-12-25T08:00:00Z'),
	(2, 'r2', 1, 2, 1, 'Retry', '# Two', 'a2', 'lead', 'RUNTIME', '', NULL, '', '2026-12-25T10:00:00Z'),
	(3, 'r3', 2, 1, 0, 'Notes', 'n', 'a3', 'Owner', 'HUMAN', '', NULL, '', '2026-12-25T08:00:00Z'),
	(4, 'r4', 3, 1, 0, 'Usage', '# Usage', 'a4', 'lead', 'RUNTIME', '', '2026-12-25T08:20:00Z', 'Owner', '2026-12-25T08:00:00Z'),
	(5, 'r5', 4, 1, 0, 'Draft', '# Draft', 'a5', 'lead', 'RUNTIME', '', NULL, '', '2026-12-25T08:00:00Z'),
	(6, 'r6', 5, 1, 0, 'Delivery', '# R', 'a6', 'lead', 'RUNTIME', '', NULL, '', '2026-12-25T08:00:00Z');
INSERT INTO document_links(id, document_id, revision, kind, target_id, depends_on, created_at) VALUES
	(1, 1, 1, 'ISSUE', 1, '[]', '2026-12-25T08:15:00Z'), (2, 1, 1, 'ISSUE', 2, '[1]', '2026-12-25T08:15:00Z'),
	(3, 3, 1, 'ISSUE', 3, '[1,2]', '2026-12-25T08:25:00Z'), (4, 1, 1, 'ISSUE', 4, '[]', '2026-12-25T08:15:00Z'),
	(5, 1, 2, 'CONVERSATION', 6, '[]', '2026-12-25T10:00:00Z');
INSERT INTO evidence(uid, project_id, document_id, number, kind, provenance, recorded_by, role, summary, created_at)
	VALUES ('e1', 1, 1, 1, 'NOTE', 'AGENT', 'dev', 'Developer', 'fine', '2026-12-25T09:00:00Z');`

func TestUpgradeFrom062GivesEachPlanItsObjectiveAndKeepsEveryRow(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v062.sqlite")
	old, err := openThrough(ctx, path, 62)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.ExecContext(ctx, seedPlansV62); err != nil {
		t.Fatal(err)
	}
	// Every column of schema 62 keeps its value, except the ones that moved.
	columns := targetColumns(t, old)
	delete(columns, "schema_migrations")
	columns["documents"] = slices.DeleteFunc(columns["documents"], func(name string) bool { return name == "orchestration" || name == "follow_ups" })
	columns["document_links"] = slices.DeleteFunc(columns["document_links"], func(name string) bool { return name == "depends_on" })
	before := tableDigests(t, old, columns)
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}

	upgraded, err := OpenStore(ctx, path, DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	if after := tableDigests(t, upgraded.db, columns); !maps.Equal(after, before) {
		t.Fatalf("rows changed across the upgrade:\n%v\nwant\n%v", after, before)
	}
	for query, want := range map[string]string{
		`SELECT group_concat(row, ' ') FROM (SELECT key || '|' || uid || '|' || title || '|' || orchestration || '|' || follow_ups || '|' || conversation_id AS row
			FROM objectives ORDER BY id)`: "AEP-OBJ-1|u1|Retry|RUNNING|ON|6 AEP-OBJ-2|u3|Usage|STOPPED|OFF|6 AEP-OBJ-3|u4|Draft|IDLE|OFF|7",
		`SELECT group_concat(row, ' ') FROM (SELECT d.key || '>' || coalesce(o.key, 'none') AS row FROM documents d LEFT JOIN objectives o ON o.id = d.objective_id
			ORDER BY d.id)`: "AEP-PLAN-1>AEP-OBJ-1 AEP-DOC-1>none AEP-PLAN-2>AEP-OBJ-2 AEP-PLAN-3>AEP-OBJ-3 AEP-REPORT-1>AEP-OBJ-1",
		`SELECT group_concat(row, ' ') FROM (SELECT i.key || '>' || coalesce(o.key, 'none') || i.depends_on || (i.approval_id IS NOT NULL) AS row
			FROM issues i LEFT JOIN objectives o ON o.id = i.objective_id ORDER BY i.id)`: "AEP-1>AEP-OBJ-1[]1 AEP-2>AEP-OBJ-1[1]1 AEP-3>AEP-OBJ-2[1,2]1 WEB-1>none[]0 AEP-5>none[]0",
		`SELECT group_concat(row, ' ') FROM (SELECT objective_id || '|' || actor || '|' || author || '|' || created_at || '|' ||
				json_extract(metadata, '$.documents[0].revision') || '|' || json_extract(metadata, '$.documents[0].content_sha256') AS row
			FROM objective_events WHERE kind = 'APPROVED' ORDER BY id)`: "1|HUMAN|Owner|2026-12-25T08:10:00Z|1|a1 2|HUMAN|Owner|2026-12-25T08:20:00Z|1|a4",
		`SELECT json_extract(metadata, '$.import.plan_key') || json_extract(metadata, '$.import.shares_conversation_with') || json_extract(metadata, '$.import.excluded_issues')
			FROM objective_events WHERE objective_id = 1 AND kind = 'IMPORTED'`: `AEP-PLAN-1["AEP-OBJ-2"]["WEB-1"]`,
		`SELECT count(*) FROM objective_events WHERE kind = 'ACCEPTED'`: "0",
		`SELECT count(*) FROM pragma_foreign_key_check`:                 "0",
		`SELECT integrity_check FROM pragma_integrity_check`:            "ok",
	} {
		var got string
		if err := upgraded.db.QueryRow(query).Scan(&got); err != nil || got != want {
			t.Errorf("%s = %q, want %q (%v)", query, got, want, err)
		}
	}
	running, draft := storedObjective(t, upgraded, 1), storedObjective(t, upgraded, 3)
	if running.Stage != objectiveapi.StageInProgress || !running.ChangePending || !slices.Equal(running.SharedWith, []string{"AEP-OBJ-2"}) ||
		running.Issues[0].ExecutionID != 1 || draft.Stage != objectiveapi.StageDraft {
		t.Fatalf("running = %+v, draft = %+v", running.Summary, draft.Summary)
	}
	// A note of the plan is still known by its key, so it is not repeated.
	note := models.Message{Content: "again", Metadata: models.MessageMetadata{ObjectiveEvent: &models.MessageObjectiveEvent{Key: "u1:1:reviewed"}}}
	if written, err := upgraded.RecordNote(ctx, 1, note); err != nil || written {
		t.Fatalf("a note from before the upgrade was repeated: %v, %v", written, err)
	}
	if err := upgraded.Close(); err != nil {
		t.Fatal(err)
	}

	// Opening again migrates nothing and leaves the one backup.
	again := openUpgraded(t, path)
	if after := tableDigests(t, again, columns); !maps.Equal(after, before) || count(t, again, `SELECT count(*) FROM objectives`) != 3 {
		t.Fatalf("a second start changed rows:\n%v\nwant\n%v", after, before)
	}
	if backups := filesMatching(t, path+".v62-*.bak"); len(backups) != 1 {
		t.Fatalf("backups = %v, want one of version 62", backups)
	}
}
