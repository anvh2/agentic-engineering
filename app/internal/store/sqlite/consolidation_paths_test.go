package sqlite

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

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
		`SELECT description FROM issues WHERE uid = 'i1'`:                                                       "Do it\n\n## Acceptance criteria\n\nIt works",
		`SELECT generation || ' ' || phase || ' ' || (accepted_at IS NULL) FROM executions WHERE uid = 'e1'`:    "obj_1 IN_REVIEW 1",
		`SELECT generation || ' ' || phase || ' ' || (accepted_at IS NULL) FROM executions WHERE uid = 'e2'`:    "obj_2 ACCEPTED 0",
		`SELECT json_extract(context_snapshots, '$.ASSIGNEE.agentId') FROM executions WHERE uid = 'e1'`:         "a1",
		`SELECT json_extract(checkpoint, '$.view.submission') FROM executions WHERE uid = 'e1'`:                 "the work is ready",
		`SELECT json_extract(checkpoint, '$.checkouts[0].dir') FROM executions WHERE uid = 'e1'`:                "/w",
		`SELECT state FROM execution_sessions WHERE id = 'ses_1'`:                                               "ACTIVE",
		`SELECT state FROM execution_sessions WHERE id = 'ses_2'`:                                               "CLOSED",
		`SELECT native_session_id FROM execution_sessions WHERE id = 'ses_1'`:                                   "native-1",
		`SELECT count(*) FROM execution_turns WHERE attempt_id IS NOT NULL`:                                     "2",
		`SELECT group_concat(body, ',') FROM (SELECT body FROM messages WHERE kind <> 'CHAT' ORDER BY seq)`:     "go,ready",
		`SELECT body FROM messages WHERE kind = 'CHAT'`:                                                         "hi",
		`SELECT count(DISTINCT issue_id) || ' ' || count(*) FROM conversations WHERE kind = 'ISSUE'`:            "2 2",
		`SELECT turn_id || ' ' || uncached_input || ' ' || output || ' ' || cost_usd_estimate FROM usage`:       "trn_1 100 20 0.5",
		`SELECT issue_prefix FROM projects WHERE id = 'p1'`:                                                     "P",
		`SELECT integrity_check FROM pragma_integrity_check`:                                                    "ok",
		`SELECT count(*) FROM pragma_foreign_key_check`:                                                         "0",
		`SELECT count(*) FROM sqlite_master WHERE name IN ('tasks', 'objectives', 'turns', 'working_projects')`: "0",
	} {
		var got string
		if err := db.QueryRow(query).Scan(&got); err != nil || got != want {
			t.Errorf("%s = %q, want %q (%v)", query, got, want, err)
		}
	}
}

// Migration 049 refuses to run rather than drop run history or review evidence,
// and a refused migration leaves every row where it was.
func TestRuntimeConsolidationRefusesToLoseData(t *testing.T) {
	cases := map[string][]string{
		"a generation with turns and no execution": {
			`INSERT INTO objectives(id, project_id, title, status, wake_budget, created_at, updated_at)
				VALUES ('obj_lost', 'p1', 'lost', 'ACTIVE', 5, '2026-12-01T03:00:00Z', '2026-12-01T03:00:00Z')`,
			`INSERT INTO participants(id, objective_id, username, agent, role, workdir, created_at, duty)
				VALUES ('par_lost', 'obj_lost', 'dev', 'CLAUDE', 'Developer', '/w', '2026-12-01T03:00:00Z', 'ASSIGNEE')`,
			`INSERT INTO sessions(id, participant_id, workdir, state, created_at)
				VALUES ('ses_lost', 'par_lost', '/w', 'CLOSED', '2026-12-01T03:00:00Z')`,
			`INSERT INTO turns(id, session_id, seq, trigger, prompt, state, started_at)
				VALUES ('trn_lost', 'ses_lost', 1, 'START', 'p', 'SUCCEEDED', '2026-12-01T03:00:00Z')`,
		},
		// The notice message of the seeded review is re-keyed, so the review no
		// longer has one.
		"a review without its message": {
			`UPDATE messages SET idempotency_key = 'unrelated' WHERE id = 'msg_review'`,
		},
	}
	for name, breakage := range cases {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			path := filepath.Join(t.TempDir(), "refused.sqlite")
			old, err := openThrough(ctx, path, 43)
			if err != nil {
				t.Fatal(err)
			}
			for _, statement := range append(append([]string{}, seedRuntimeV43...), breakage...) {
				if _, err := old.ExecContext(ctx, statement); err != nil {
					t.Fatalf("seed %.60q: %v", statement, err)
				}
			}
			before := rewrittenCounts(t, old)
			if err := old.Close(); err != nil {
				t.Fatal(err)
			}

			if db, err := Open(ctx, path); err == nil {
				_ = db.Close()
				t.Fatal("the migration ran over data it would have dropped")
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
			var version int
			if err := after.QueryRow(`SELECT max(version) FROM schema_migrations`).Scan(&version); err != nil || version != 48 {
				t.Fatalf("schema version = %d, want 48: every earlier migration is kept and 049 is not (%v)", version, err)
			}
			for table, rows := range rewrittenCounts(t, after) {
				if rows != before[table] {
					t.Errorf("%s has %d rows, had %d", table, rows, before[table])
				}
			}
			var objectives, orphans int
			if err := after.QueryRow(`SELECT (SELECT count(*) FROM objectives), (SELECT count(*) FROM execution_participants WHERE objective_id = 'obj_orphan')`).Scan(&objectives, &orphans); err != nil || objectives < 3 || orphans != 1 {
				t.Fatalf("objectives = %d, leftover participants = %d: the refused migration was not rolled back (%v)", objectives, orphans, err)
			}
			// The database itself and the snapshot taken before migrating it.
			files, err := filepath.Glob(path + "*")
			if err != nil || len(files) < 2 {
				t.Fatalf("no snapshot was kept from before the migration: %v %v", files, err)
			}
		})
	}
}

// rewrittenCounts counts the rows of the tables that 049 reads and rewrites.
func rewrittenCounts(t *testing.T, db *sql.DB) map[string]int {
	t.Helper()
	counts := map[string]int{}
	for _, table := range []string{"objectives", "executions", "messages", "reviews", "message_deliveries", "usage_records", "chat_messages", "chat_usage", "issue_conversations"} {
		counts[table] = count(t, db, "SELECT COUNT(*) FROM "+table)
	}
	return counts
}
