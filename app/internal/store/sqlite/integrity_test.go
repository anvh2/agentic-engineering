package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// firstIssueConversationMessages is the first version of migration 031, as the
// databases that applied it on 2026-12-06 recorded it. It was rewritten in
// place afterwards; migration 034 repairs those databases.
const firstIssueConversationMessages = `CREATE TABLE issue_conversation_messages (
  message_seq INTEGER NOT NULL,
  issue_id    INTEGER NOT NULL,
  attempt     INTEGER NOT NULL,
  request_id  TEXT NOT NULL,
  created_at  TEXT NOT NULL,
  CONSTRAINT pk_issue_conversation_messages PRIMARY KEY (message_seq),
  CONSTRAINT uq_issue_conversation_messages_issue_id_request_id UNIQUE (issue_id, request_id),
  CONSTRAINT fk_issue_conversation_messages_message_seq FOREIGN KEY (message_seq) REFERENCES messages(seq) ON DELETE CASCADE,
  CONSTRAINT fk_issue_conversation_messages_issue_id FOREIGN KEY (issue_id) REFERENCES issue_conversations(issue_id) ON DELETE CASCADE,
  CONSTRAINT chk_issue_conversation_messages_attempt CHECK (attempt >= 1)
)`

// buildAt writes a database the way an older binary left it: the migration
// ledger has no checksum column, migrations up to version are applied, and
// replace substitutes the text applied for some versions.
func buildAt(t *testing.T, path string, version int, replace map[int]string) *sql.DB {
	t.Helper()
	ctx := context.Background()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	exec(t, db, "PRAGMA foreign_keys = 0")
	exec(t, db, `CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at TEXT NOT NULL)`)
	ms, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range ms[:version] {
		text, replaced := replace[m.version]
		if !replaced {
			text = m.sql
		}
		if m.version != 5 { // 005 only imports legacy JSON-era desktop tables.
			if _, err := db.ExecContext(ctx, text); err != nil {
				t.Fatalf("apply %s: %v", m.name, err)
			}
		}
		exec(t, db, "INSERT INTO schema_migrations(version, name, applied_at) VALUES (?, ?, '2026-12-06T09:25:15Z')", m.version, m.name)
	}
	return db
}

func exec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.ExecContext(context.Background(), query, args...); err != nil {
		t.Fatalf("%s: %v", strings.Fields(query)[0], err)
	}
}

func count(t *testing.T, db *sql.DB, query string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

// seedConversation writes one issue with two attempts, a Director message per
// attempt, a Director request replayed into a fresh objective, and an agent
// message written by a run of attempt 2. Values are synthetic.
func seedConversation(t *testing.T, db *sql.DB, firstVersion bool) {
	t.Helper()
	exec(t, db, `INSERT INTO projects(id, name, created_at) VALUES ('p1', 'Synthetic', '2026-12-06T08:00:00Z')`)
	exec(t, db, `INSERT INTO issues(id, uid, project_id, title, created_at, updated_at, record)
		VALUES (1, 'issue-1', 'p1', 'Synthetic issue', '2026-12-06T08:00:00Z', '2026-12-06T08:00:00Z', '{}')`)
	for _, objective := range []string{"obj_1", "obj_2"} {
		exec(t, db, `INSERT INTO objectives(id, project_id, title, status, wake_budget, created_at, updated_at)
			VALUES (?, 'p1', 'Synthetic', 'ACTIVE', 0, '2026-12-06T08:00:00Z', '2026-12-06T08:00:00Z')`, objective)
	}
	exec(t, db, `INSERT INTO issue_conversations(issue_id, uid, created_at) VALUES (1, 'conv-1', '2026-12-06T08:00:00Z')`)
	exec(t, db, `INSERT INTO issue_conversation_objectives(issue_id, objective_id) VALUES (1, 'obj_1'), (1, 'obj_2')`)
	exec(t, db, `INSERT INTO executions(id, uid, issue_id, objective_id, phase, version, checkpoint, created_at, updated_at)
		VALUES (1, 'exec-1', 1, 'obj_2', 'IN_REVIEW', 3, '{}', '2026-12-06T08:00:00Z', '2026-12-06T08:00:00Z')`)
	exec(t, db, `INSERT INTO execution_attempts(id, execution_id, number, status, started_at, updated_at)
		VALUES (10, 1, 1, 'FAILED', '2026-12-06T08:00:00Z', '2026-12-06T08:00:00Z'),
		       (11, 1, 2, 'IN_REVIEW', '2026-12-06T08:10:00Z', '2026-12-06T08:10:00Z')`)
	exec(t, db, `INSERT INTO participants(id, objective_id, username, agent, role, workdir, created_at)
		VALUES ('par_dev', 'obj_2', 'dev', 'CLAUDE', 'Developer', '/w', '2026-12-06T08:00:00Z')`)
	exec(t, db, `INSERT INTO sessions(id, participant_id, workdir, state, created_at)
		VALUES ('ses_dev', 'par_dev', '/w', 'CLOSED', '2026-12-06T08:00:00Z')`)
	exec(t, db, `INSERT INTO turns(id, session_id, seq, trigger, prompt, state, started_at)
		VALUES ('trn_dev', 'ses_dev', 1, 'START', 'p', 'SUCCEEDED', '2026-12-06T08:00:00Z')`)
	exec(t, db, `INSERT INTO execution_runs(attempt_id, turn_id, launch) VALUES (11, 'trn_dev', '{}')`)
	message := func(seq int, objective, from, turn, key, body string) {
		var fromTurn any
		if turn != "" {
			fromTurn = turn
		}
		exec(t, db, `INSERT INTO messages(seq, id, objective_id, from_username, from_turn_id, body, body_sha256, idempotency_key, created_at)
			VALUES (?, ?, ?, ?, ?, ?, 'sha', ?, '2026-12-06T08:00:00Z')`, seq, "msg_"+key+objective, objective, from, fromTurn, body, key)
	}
	message(1, "obj_1", "human", "", "req-a", "first attempt note")
	message(2, "obj_2", "human", "", "req-b", "second attempt note")
	message(3, "obj_2", "human", "", "req-a", "first attempt note") // replayed into the fresh objective
	message(4, "obj_2", "dev", "trn_dev", "k1", "done")
	if firstVersion {
		exec(t, db, `INSERT INTO issue_conversation_messages(message_seq, issue_id, attempt, request_id, created_at)
			VALUES (1, 1, 1, 'req-a', '2026-12-06T08:00:00Z'), (2, 1, 2, 'req-b', '2026-12-06T08:10:00Z')`)
	}
	exec(t, db, `INSERT INTO message_deliveries(message_seq, recipient_username, status, created_at, updated_at)
		VALUES (2, 'dev', 'DELIVERED', '2026-12-06T08:10:00Z', '2026-12-06T08:11:00Z')`)
}

var preservedTables = []string{"projects", "issues", "objectives", "executions", "execution_attempts", "execution_runs", "messages", "message_deliveries", "issue_conversations"}

func rowCounts(t *testing.T, db *sql.DB) map[string]int {
	t.Helper()
	counts := map[string]int{}
	for _, table := range preservedTables {
		counts[table] = count(t, db, "SELECT COUNT(*) FROM "+table)
	}
	return counts
}

type attribution struct {
	issue, attempt sql.NullInt64
	body           string
}

func attributions(t *testing.T, db *sql.DB) map[int]attribution {
	t.Helper()
	rows, err := db.Query(`SELECT seq, issue_id, execution_attempt_id, body FROM messages ORDER BY seq`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[int]attribution{}
	for rows.Next() {
		var seq int
		var a attribution
		if err := rows.Scan(&seq, &a.issue, &a.attempt, &a.body); err != nil {
			t.Fatal(err)
		}
		out[seq] = a
	}
	return out
}

// D-02: a database that applied the first version of 031 is repaired by 034
// without losing a row, and keeps each message's attribution.
func TestRepairOfTheFirstIssueConversationMigrationKeepsDataAndAttribution(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "affected.sqlite")
	old := buildAt(t, path, 33, map[int]string{issueConversationMessages: firstIssueConversationMessages})
	seedConversation(t, old, true)
	before := rowCounts(t, old)
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}

	db, err := openThrough(ctx, path, 45)
	if err != nil {
		t.Fatalf("open affected database: %v", err)
	}
	if after := rowCounts(t, db); !equalCounts(before, after) {
		t.Fatalf("row counts changed: before %v after %v", before, after)
	}
	got := attributions(t, db)
	want := map[int]attribution{
		1: {issue: valid(1), attempt: valid(10), body: "first attempt note"},  // Director, attempt 1 from the first version
		2: {issue: valid(1), attempt: valid(11), body: "second attempt note"}, // Director, attempt 2 from the first version
		3: {body: "first attempt note"},                                       // replayed copy: coordination history only
		4: {issue: valid(1), attempt: valid(11), body: "done"},                // agent, from its run
	}
	for seq, w := range want {
		if got[seq] != w {
			t.Errorf("message %d = %+v, want %+v", seq, got[seq], w)
		}
	}
	if n := count(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE name = 'issue_conversation_messages'`); n != 0 {
		t.Error("the first version's table was kept although every row was carried")
	}
	// The repaired database accepts what executions write: a Director
	// message attributed to the issue.
	exec(t, db, `INSERT INTO messages(id, objective_id, from_username, body, body_sha256, idempotency_key, created_at, issue_id, execution_attempt_id)
		VALUES ('msg_new', 'obj_2', 'human', 'after repair', 'sha', 'req-c', '2026-12-06T09:00:00Z', 1, 11)`)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	// A second start repairs nothing and takes no new snapshot.
	again, err := openThrough(ctx, path, 45)
	if err != nil {
		t.Fatalf("reopen repaired database: %v", err)
	}
	defer again.Close()
	if n := count(t, again, `SELECT COUNT(*) FROM schema_migrations`); n != 45 {
		t.Fatalf("ledger has %d versions, want 45", n)
	}
}

// A first-version row whose attempt cannot be resolved is the only record of
// that attribution, so its table is kept.
func TestRepairKeepsTheFirstVersionTableWhenARowCannotBeCarried(t *testing.T) {
	path := filepath.Join(t.TempDir(), "partial.sqlite")
	old := buildAt(t, path, 33, map[int]string{issueConversationMessages: firstIssueConversationMessages})
	seedConversation(t, old, true)
	exec(t, old, `UPDATE issue_conversation_messages SET attempt = 9 WHERE message_seq = 2`)
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := openThrough(context.Background(), path, 45)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if n := count(t, db, `SELECT COUNT(*) FROM issue_conversation_messages`); n != 2 {
		t.Fatalf("first-version rows kept = %d, want 2", n)
	}
}

// A database that only applied the current 031 is unchanged by 034.
func TestRepairLeavesAHealthyDatabaseUnchanged(t *testing.T) {
	path := filepath.Join(t.TempDir(), "healthy.sqlite")
	old := buildAt(t, path, 33, nil)
	seedConversation(t, old, false)
	exec(t, old, `UPDATE messages SET issue_id = 1, execution_attempt_id = 10 WHERE seq = 1`)
	before := rowCounts(t, old)
	beforeAttribution := attributions(t, old)
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := openThrough(context.Background(), path, 45)
	if err != nil {
		t.Fatalf("open healthy database: %v", err)
	}
	defer db.Close()
	if after := rowCounts(t, db); !equalCounts(before, after) {
		t.Fatalf("row counts changed: before %v after %v", before, after)
	}
	after := attributions(t, db)
	for seq, a := range beforeAttribution {
		if after[seq] != a {
			t.Errorf("message %d changed: %+v -> %+v", seq, a, after[seq])
		}
	}
}

func TestChangedAppliedMigrationIsRefused(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "tampered.sqlite")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, db, `UPDATE schema_migrations SET checksum = 'edited' WHERE version = 31`)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	_, err = Open(ctx, path)
	if !errors.Is(err, ErrSchemaDrift) || !strings.Contains(err.Error(), "031_issue_conversation_messages.sql") {
		t.Fatalf("want ErrSchemaDrift naming 031, got %v", err)
	}
}

func TestOpenRefusesMissingMigrationLedgerEntry(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "missing-migration.sqlite")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, db, "DELETE FROM schema_migrations WHERE version = 31")
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, path)
	if reopened != nil {
		defer reopened.Close()
	}
	if !errors.Is(err, ErrSchemaDrift) {
		t.Fatalf("Open with a missing migration record returned %v, want ErrSchemaDrift", err)
	}
}

// Drift no forward migration repairs is reported with what is missing.
func TestSchemaMissingPartOfItsHistoryIsRefused(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "drifted.sqlite")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, db, `DROP INDEX idx_messages_conversation_id_seq`)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	_, err = Open(ctx, path)
	if !errors.Is(err, ErrSchemaDrift) || !strings.Contains(err.Error(), "index idx_messages_conversation_id_seq") {
		t.Fatalf("want ErrSchemaDrift naming the index, got %v", err)
	}
}

func equalCounts(a, b map[string]int) bool {
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return len(a) == len(b)
}

func valid(n int64) sql.NullInt64 { return sql.NullInt64{Int64: n, Valid: true} }
