package sqlite

import (
	"testing"
)

// seedRuntimeV43 builds one execution with two generations (the first
// abandoned), a review, mail, a handoff, a chat conversation, both usage kinds
// and an empty objective from before the database had executions.
var seedRuntimeV43 = []string{
	`UPDATE schema_migrations SET applied_at = '2026-11-15T00:00:00Z' WHERE version = 8`,
	`INSERT INTO projects(id, name, created_at) VALUES ('p1', 'P', '2026-12-01T00:00:00Z')`,
	`INSERT INTO agents(id, uid, username, name, role, harness, configuration, updated_at)
		VALUES (1, 'a1', 'dev', 'Dev', 'Developer', 'Claude', '{}', '2026-12-01T00:00:00Z'),
		       (2, 'a2', 'rev', 'Rev', 'Reviewer', 'Codex', '{}', '2026-12-01T00:00:00Z')`,
	`INSERT INTO issues(id, uid, issue_key, project_id, title, created_at, updated_at, record)
		VALUES (1, 'i1', 'P-1', 'p1', 'One', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z', '{}'),
		       (2, 'i2', 'P-2', 'p1', 'Two', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z', '{}')`,
	`INSERT INTO issue_conversations(issue_id, uid, created_at) VALUES (1, 'c1', '2026-12-01T00:00:00Z')`,
	`INSERT INTO objectives(id, project_id, title, status, wake_budget, created_at, updated_at) VALUES
		('obj_old', 'p1', 'old', 'CANCELLED', 5, '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z'),
		('obj_new', 'p1', 'new', 'ACTIVE', 5, '2026-12-01T01:00:00Z', '2026-12-01T01:00:00Z'),
		('obj_orphan', 'p1', 'orphan', 'ACTIVE', 5, '2026-11-10T00:00:00Z', '2026-11-10T00:00:00Z')`,
	`INSERT INTO executions(id, uid, issue_id, objective_id, phase, version, checkpoint, created_at, updated_at)
		VALUES (1, 'e1', 1, 'obj_new', 'IMPLEMENTING', 3, '{"history":["obj_old"]}', '2026-12-01T00:00:00Z', '2026-12-01T01:00:00Z')`,
	`INSERT INTO execution_attempts(id, execution_id, number, status, started_at, updated_at)
		VALUES (1, 1, 1, 'IN_PROGRESS', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`,
	`INSERT INTO participants(id, objective_id, username, agent, role, workdir, read_seq, notified_seq, created_at, duty) VALUES
		('par_old', 'obj_old', 'dev', 'CLAUDE', 'Developer', '/w', 0, 0, '2026-12-01T00:00:00Z', 'ASSIGNEE'),
		('par_dev', 'obj_new', 'dev', 'CLAUDE', 'Developer', '/w', 2, 3, '2026-12-01T01:00:00Z', 'ASSIGNEE'),
		('par_rev', 'obj_new', 'rev', 'CODEX', 'Reviewer', '/w', 0, 0, '2026-12-01T01:00:00Z', 'REVIEWER'),
		('par_orphan', 'obj_orphan', 'dev', 'CLAUDE', 'Developer', '/w', 0, 0, '2026-12-01T02:00:00Z', 'ASSIGNEE')`,
	`INSERT INTO sessions(id, participant_id, workdir, state, created_at) VALUES
		('ses_old', 'par_old', '/w', 'CLOSED', '2026-12-01T00:00:00Z'),
		('ses_dev', 'par_dev', '/w', 'ACTIVE', '2026-12-01T01:00:00Z'),
		('ses_rev', 'par_rev', '/w', 'ACTIVE', '2026-12-01T01:00:00Z'),
		('ses_orphan', 'par_orphan', '/w', 'CLOSED', '2026-12-01T02:00:00Z')`,
	`INSERT INTO turns(id, session_id, seq, trigger, prompt, state, started_at) VALUES
		('trn_old', 'ses_old', 1, 'START', 'p', 'SUCCEEDED', '2026-12-01T00:00:00Z'),
		('trn_dev', 'ses_dev', 1, 'START', 'p', 'SUCCEEDED', '2026-12-01T01:00:00Z'),
		('trn_rev', 'ses_rev', 1, 'START', 'p', 'SUCCEEDED', '2026-12-01T01:30:00Z')`,
	`INSERT INTO execution_runs(id, attempt_id, turn_id, launch) VALUES (1, 1, 'trn_old', '{}'), (2, 1, 'trn_dev', '{"purpose":"dev"}'), (3, 1, 'trn_rev', '{}')`,
	`INSERT INTO messages(seq, id, objective_id, from_username, from_turn_id, to_username, body, body_sha256, idempotency_key, created_at, issue_id, execution_attempt_id)
		VALUES (1, 'msg_start', 'obj_new', 'human', NULL, 'dev', 'go', 'h1', 'start-1', '2026-12-01T01:00:00Z', 1, 1),
		       (2, 'msg_handoff', 'obj_new', 'dev', 'trn_dev', 'rev', 'done', 'h2', 'handoff-trn_dev', '2026-12-01T01:10:00Z', 1, 1),
		       (3, 'msg_review', 'obj_new', 'rev', 'trn_rev', 'dev', 'Review verdict: CHANGES_REQUESTED', 'h3', 'review-rvw_1', '2026-12-01T01:40:00Z', 1, 1),
		       (4, 'msg_old', 'obj_old', 'human', NULL, 'dev', 'first try', 'h4', 'start-0', '2026-12-01T00:00:00Z', 1, NULL)`,
	`INSERT INTO message_deliveries(message_seq, recipient_username, status, created_at, updated_at)
		VALUES (2, 'rev', 'DELIVERED', '2026-12-01T01:10:00Z', '2026-12-01T01:11:00Z')`,
	`INSERT INTO reviews(id, objective_id, participant_id, turn_id, verdict, summary, verification, created_at)
		VALUES ('rvw_1', 'obj_new', 'par_rev', 'trn_rev', 'CHANGES_REQUESTED', 'fix it', '[{"id":"AC-1","status":"FAILED"}]', '2026-12-01T01:40:00Z')`,
	`INSERT INTO usage_records(turn_id, provider, model, uncached_input, output, cost_usd_estimate, normalization_version, raw, created_at)
		VALUES ('trn_dev', 'Claude', 'sonnet', 100, 20, 0.5, 1, '{}', '2026-12-01T01:20:00Z')`,
	`INSERT INTO chat_conversations(id, agent_id, project_id, created_at, updated_at) VALUES (1, 1, 'p1', '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z')`,
	`INSERT INTO chat_conversations(id, harness, created_at, updated_at) VALUES (2, 'Codex', '2026-12-02T00:00:00Z', '2026-12-02T00:00:00Z')`,
	`INSERT INTO chat_messages(id, conversation_id, seq, role, author, body, created_at) VALUES
		(1, 1, 1, 'DIRECTOR', 'Director', 'hi', '2026-12-02T00:00:01Z'),
		(2, 1, 2, 'AGENT', 'Dev', 'hello', '2026-12-02T00:00:02Z'),
		(3, 2, 1, 'DIRECTOR', 'Director', 'yo', '2026-12-02T00:00:03Z')`,
	`INSERT INTO chat_usage(message_id, provider, source, input_tokens, output_tokens, cost_cumulative, cost_usd_estimate, created_at)
		VALUES (2, 'Claude', 'ACP', 50, 5, 0.02, 0.01, '2026-12-02T00:00:02Z')`,
}

func TestRuntimeMigrationKeepsGenerationsConversationsAndUsage(t *testing.T) {
	db := upgradeFrom(t, 43, seedRuntimeV43...)
	count := func(query string, args ...any) (n int) {
		t.Helper()
		if err := db.QueryRow(query, args...).Scan(&n); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return n
	}
	if got := count(`SELECT count(*) FROM executions WHERE generation = 'obj_new'`); got != 1 {
		t.Fatalf("execution generation = %d", got)
	}
	if got := count(`SELECT count(*) FROM execution_participants WHERE execution_id = 1`); got != 3 {
		t.Fatalf("participants kept = %d, want 3 (the generation from before executions is dropped)", got)
	}
	if got := count(`SELECT count(*) FROM execution_participants WHERE generation = 'obj_orphan'`); got != 0 {
		t.Fatalf("orphan participants = %d", got)
	}
	if got := count(`SELECT count(*) FROM conversations WHERE kind = 'ISSUE'`); got != 1 {
		t.Fatalf("issue conversations = %d, want the one conversation of issue 1", got)
	}
	if got := count(`SELECT count(*) FROM conversations WHERE kind = 'AGENT' AND agent_id = 1 AND project_id = 'p1'`); got != 1 {
		t.Fatalf("agent conversations = %d", got)
	}
	if got := count(`SELECT count(*) FROM conversations WHERE kind = 'HARNESS' AND harness = 'Codex'`); got != 1 {
		t.Fatalf("harness conversations = %d", got)
	}
	for kind, want := range map[string]int{"MAIL": 2, "HANDOFF": 1, "REVIEW": 1, "CHAT": 3} {
		if got := count(`SELECT count(*) FROM messages WHERE kind = ?`, kind); got != want {
			t.Errorf("%s messages = %d, want %d", kind, got, want)
		}
	}
	var verdict, summary, verification string
	if err := db.QueryRow(`SELECT verdict, summary, verification FROM messages WHERE kind = 'REVIEW'`).Scan(&verdict, &summary, &verification); err != nil ||
		verdict != "CHANGES_REQUESTED" || summary != "fix it" || verification != `[{"id":"AC-1","status":"FAILED"}]` {
		t.Fatalf("review evidence = %q %q %q, %v", verdict, summary, verification, err)
	}
	if got := count(`SELECT count(*) FROM messages WHERE seq IN (1,2,3,4) AND conversation_id = (SELECT id FROM conversations WHERE issue_id = 1)`); got != 4 {
		t.Fatalf("issue conversation messages = %d, want 4 across both generations", got)
	}
	if got := count(`SELECT count(*) FROM message_deliveries WHERE message_seq = 2 AND status = 'DELIVERED'`); got != 1 {
		t.Fatalf("deliveries = %d", got)
	}
	if got := count(`SELECT count(*) FROM usage WHERE turn_id = 'trn_dev' AND cost_usd_estimate = 0.5`); got != 1 {
		t.Fatalf("turn usage = %d", got)
	}
	if got := count(`SELECT count(*) FROM usage u JOIN messages m ON m.seq = u.message_id WHERE m.body = 'hello' AND u.session_cost = 0.02 AND u.uncached_input = 50`); got != 1 {
		t.Fatalf("chat usage = %d", got)
	}
	if got := count(`SELECT count(*) FROM execution_sessions WHERE state = 'ACTIVE'`); got != 2 {
		t.Fatalf("active sessions = %d, want the two of the current generation", got)
	}
	if got := count(`SELECT count(*) FROM execution_sessions WHERE id = 'ses_old' AND state = 'CLOSED'`); got != 1 {
		t.Fatal("the abandoned generation kept an active session")
	}
	if got := count(`SELECT count(*) FROM executions WHERE accepted_at IS NOT NULL`); got != 0 {
		t.Fatalf("accepted executions = %d, want none", got)
	}
	for _, gone := range []string{"objectives", "reviews", "chat_conversations", "chat_messages", "chat_usage", "issue_conversations", "usage_records"} {
		if got := count(`SELECT count(*) FROM sqlite_master WHERE name = ?`, gone); got != 0 {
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
