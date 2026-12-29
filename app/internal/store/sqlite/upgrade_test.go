package sqlite

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	osexec "os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/anvh2/agentic-engineering/app/internal/models"
)

var preExecutionHistoryV43 = []string{
	`INSERT INTO objectives(id, project_id, title, status, wake_budget, created_at, updated_at)
		VALUES ('obj_pre', 'p1', 'before executions', 'ACTIVE', 5, '2026-11-10T01:00:00Z', '2026-11-10T01:00:00Z')`,
	`INSERT INTO participants(id, objective_id, username, agent, role, workdir, created_at, duty)
		VALUES ('par_pre', 'obj_pre', 'dev', 'CLAUDE', 'Developer', '/w', '2026-11-10T01:00:00Z', 'ASSIGNEE')`,
	`INSERT INTO sessions(id, participant_id, workdir, state, created_at)
		VALUES ('ses_pre', 'par_pre', '/w', 'CLOSED', '2026-11-10T01:00:00Z')`,
	`INSERT INTO turns(id, session_id, seq, trigger, prompt, state, started_at) VALUES
		('trn_pre1', 'ses_pre', 1, 'START', 'p', 'SUCCEEDED', '2026-11-10T01:00:00Z'),
		('trn_pre2', 'ses_pre', 2, 'WAKE', 'p', 'FAILED', '2026-11-10T02:00:00Z')`,
	`INSERT INTO messages(seq, id, objective_id, from_username, from_turn_id, to_username, body, body_sha256, idempotency_key, created_at) VALUES
		(8, 'msg_pre', 'obj_pre', 'human', NULL, 'dev', 'early work', 'h8', 'pre-1', '2026-11-10T01:00:00Z'),
		(9, 'msg_pre_review', 'obj_pre', 'dev', 'trn_pre1', '', 'Review verdict: APPROVED', 'h9', 'review-rvw_pre', '2026-11-10T01:30:00Z')`,
	`INSERT INTO message_deliveries(message_seq, recipient_username, status, created_at, updated_at)
		VALUES (8, 'dev', 'DELIVERED', '2026-11-10T01:00:00Z', '2026-11-10T01:00:00Z')`,
	`INSERT INTO reviews(id, objective_id, participant_id, turn_id, verdict, summary, verification, created_at)
		VALUES ('rvw_pre', 'obj_pre', 'par_pre', 'trn_pre1', 'APPROVED', 'fine', '[]', '2026-11-10T01:30:00Z')`,
	`INSERT INTO usage_records(turn_id, provider, model, uncached_input, output, cost_usd_estimate, normalization_version, raw, created_at) VALUES
		('trn_pre1', 'Claude', 'sonnet', 100, 10, 1.25, 1, '{}', '2026-11-10T01:00:00Z'),
		('trn_pre2', 'Claude', 'sonnet', 7, NULL, NULL, 1, '{}', '2026-11-10T02:00:00Z')`,
	`INSERT INTO messages(seq, id, objective_id, from_username, to_username, body, body_sha256, idempotency_key, created_at)
		VALUES (10, 'msg_replay', 'obj_old', 'human', 'dev', 'go', 'h1', 'start-1', '2026-12-01T00:30:00Z')`,
}

func seededAtV43(t *testing.T, seeds ...[]string) (string, map[string]string) {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "upgrade.sqlite")
	db, err := openThrough(ctx, path, 43)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, db, `PRAGMA journal_mode = WAL`)
	for _, seed := range seeds {
		for _, statement := range seed {
			exec(t, db, statement)
		}
	}
	state := databaseState(t, db)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	return path, state
}

func filesMatching(t *testing.T, pattern string) []string {
	t.Helper()
	files, err := filepath.Glob(pattern)
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func openRaw(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return db
}

func openUpgraded(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return db
}

func TestUpgradeRemovesPreExecutionHistoryAndReportsIt(t *testing.T) {
	path, _ := seededAtV43(t, seedRuntimeV43, preExecutionHistoryV43)
	db := openUpgraded(t, path)

	for query, want := range map[string]int{
		`SELECT count(*) FROM execution_turns`:                         0,
		`SELECT count(*) FROM execution_participants`:                  0,
		`SELECT count(*) FROM messages`:                                0,
		`SELECT count(*) FROM executions`:                              0,
		`SELECT count(*) FROM pragma_foreign_key_check`:                0,
		`SELECT count(*) FROM sqlite_temp_master WHERE type = 'table'`: 0,
	} {
		if got := count(t, db, query); got != want {
			t.Errorf("%s = %d, want %d", query, got, want)
		}
	}

	reports := filesMatching(t, path+".v43-*.report.json")
	backups := filesMatching(t, path+".v43-*.bak")
	if len(reports) != 1 || len(backups) != 1 {
		t.Fatalf("reports = %v, backups = %v", reports, backups)
	}
	data, err := os.ReadFile(reports[0])
	if err != nil {
		t.Fatal(err)
	}
	var report upgradeReport
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	if report.FromVersion != 43 || report.ToVersion != LatestVersion() || report.Backup != backups[0] {
		t.Fatalf("report = %+v", report)
	}
	want := map[string]float64{
		"preExecutionGenerations":             2,
		"preExecutionParticipants":            2,
		"preExecutionSessions":                2,
		"preExecutionTurns":                   2,
		"preExecutionMessages":                2,
		"preExecutionReviews":                 1,
		"preExecutionMessageDeliveries":       1,
		"preExecutionUsageRecords":            2,
		"preExecutionUsageRecordsWithoutCost": 1,
		"preExecutionCostUsdEstimate":         1.25,
		"preExecutionUncachedInputTokens":     107,
		"preExecutionCacheReadTokens":         0,
		"preExecutionCacheWriteTokens":        0,
		"preExecutionOutputTokens":            10,
		"replayedDirectorMessages":            1,
	}
	for item, amount := range want {
		if report.Removed[item] != amount {
			t.Errorf("removed[%s] = %v, want %v", item, report.Removed[item], amount)
		}
	}
	for item, amount := range map[string]float64{"discarded_execution_turns": 3, "discarded_execution_participants": 3, "discarded_messages": 7, "discarded_executions": 1} {
		if report.Removed[item] != amount {
			t.Errorf("removed[%s] = %v, want %v", item, report.Removed[item], amount)
		}
	}

	backup := openRaw(t, backups[0])
	if got := count(t, backup, `SELECT count(*) FROM turns WHERE id LIKE 'trn_pre%'`); got != 2 {
		t.Fatalf("turns in the backup = %d", got)
	}
	snapshot, err := os.ReadFile(backups[0])
	if err != nil {
		t.Fatal(err)
	}
	restored := filepath.Join(t.TempDir(), "restored.sqlite")
	if err := os.WriteFile(restored, snapshot, 0o600); err != nil {
		t.Fatal(err)
	}
	openUpgraded(t, restored)
}

func TestUpgradeIsAllOrNothing(t *testing.T) {
	ctx := context.Background()
	path, before := seededAtV43(t, seedRuntimeV43, preExecutionHistoryV43)
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	failing := migration{
		version: len(migrations) + 1,
		name:    "fails.sql",
		sql:     "SELECT * FROM no_such_table",
	}
	db, err := openThrough(ctx, path, 43)
	if err != nil {
		t.Fatal(err)
	}
	err = upgradeDatabase(ctx, db, path, append(migrations, failing), 43)
	if err == nil || !strings.Contains(err.Error(), "unchanged at version 43") {
		t.Fatalf("upgrade = %v", err)
	}
	if got := databaseState(t, db); !maps.Equal(got, before) {
		t.Fatalf("a failed upgrade changed the database:\n%v\nwant\n%v", got, before)
	}
	if reports := filesMatching(t, path+"*.report.json"); len(reports) != 0 {
		t.Fatalf("a failed upgrade left reports %v", reports)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	openUpgraded(t, path)
}

func TestUpgradeSurvivesAProcessThatDiesBeforeCommit(t *testing.T) {
	const env = "AE_TEST_DIE_BEFORE_COMMIT"
	ctx := context.Background()
	if path := os.Getenv(env); path != "" {
		db, err := openThrough(ctx, path, 43)
		if err != nil {
			t.Fatal(err)
		}
		migrations, err := loadMigrations()
		if err != nil {
			t.Fatal(err)
		}
		err = applyMigrations(ctx, db, migrations, func(*sql.Tx, map[string]float64) error {
			os.Exit(3)
			return nil
		})
		t.Fatalf("the upgrade returned: %v", err)
	}
	path, before := seededAtV43(t, seedRuntimeV43, preExecutionHistoryV43)
	child := osexec.Command(os.Args[0], "-test.run=^TestUpgradeSurvivesAProcessThatDiesBeforeCommit$")
	child.Env = append(os.Environ(), env+"="+path)
	output, err := child.CombinedOutput()
	var exit *osexec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 3 {
		t.Fatalf("the child did not die before commit: %v\n%s", err, output)
	}
	if got := databaseState(t, openRaw(t, path)); !maps.Equal(got, before) {
		t.Fatalf("the killed upgrade changed the database:\n%v\nwant\n%v", got, before)
	}
	openUpgraded(t, path)
}

func TestVerifyBackupRefusesASnapshotWithOtherRows(t *testing.T) {
	ctx := context.Background()
	path, _ := seededAtV43(t, seedRuntimeV43)
	db := openRaw(t, path)
	backup, err := backupSchema(ctx, db, path, 43)
	if err != nil {
		t.Fatal(err)
	}
	if err := verifyBackup(ctx, db, backup); err != nil {
		t.Fatal(err)
	}
	exec(t, db, `DELETE FROM chat_usage`)
	if err := verifyBackup(ctx, db, backup); err == nil || !strings.Contains(err.Error(), "other rows") {
		t.Fatalf("verifyBackup = %v", err)
	}
}

func TestNewDatabaseHasNoBackupOrReport(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new.sqlite")
	openUpgraded(t, path)
	if files := append(filesMatching(t, path+"*.bak"), filesMatching(t, path+"*.report.json")...); len(files) != 0 {
		t.Fatalf("a new database has %v", files)
	}
}

func TestDeliveryUpgradeSurvivesAProcessThatDiesBeforeCommit(t *testing.T) {
	const env = "AE_TEST_DIE_BEFORE_COMMIT_056"
	ctx := context.Background()
	if path := os.Getenv(env); path != "" {
		db, err := openThrough(ctx, path, 55)
		if err != nil {
			t.Fatal(err)
		}
		migrations, err := loadMigrations()
		if err != nil {
			t.Fatal(err)
		}
		err = applyMigrations(ctx, db, migrations, func(*sql.Tx, map[string]float64) error {
			os.Exit(3)
			return nil
		})
		t.Fatalf("the upgrade returned: %v", err)
	}
	const at = `'2026-12-01T00:00:00Z'`
	path := filepath.Join(t.TempDir(), "delivery.sqlite")
	db, err := openThrough(ctx, path, 55)
	if err != nil {
		t.Fatal(err)
	}
	for _, seed := range []string{
		`INSERT INTO repositories(id, uid, canonical_id, name, local_path, created_at) VALUES (1, 'r1', 'github.com/acme/lib', 'lib', '/work/lib', ` + at + `)`,
		`INSERT INTO issues(id, uid, issue_key, title, status, created_at, updated_at, record) VALUES (1, 'i1', 'ONE-1', 'Open', 'IN_REVIEW', ` + at + `, ` + at + `, '{"status":"IN_REVIEW"}')`,
		`INSERT INTO executions(id, uid, issue_id, phase, version, checkpoint, created_at, updated_at) VALUES (1, 'e1', 1, 'ACCEPTED', 1, '{}', ` + at + `, ` + at + `)`,
		`INSERT INTO execution_attempts(id, execution_id, number, status, started_at, updated_at) VALUES (1, 1, 1, 'ACCEPTED', ` + at + `, ` + at + `)`,
		`INSERT INTO deliveries(id, uid, attempt_id, issue_id, policy, status, plan_revision, plan, created_at, updated_at) VALUES (1, 'g1', 1, 1, 'PULL_REQUESTS', 'RUNNING', 'abc', '{}', ` + at + `, ` + at + `)`,
		`INSERT INTO delivery_repositories(id, uid, group_id, repository_id, path, stage, base_commit, snapshot_commit, patch_sha256, target_branch, delivery_branch,
				status, recovery_class, failure_reason, pr_number, pr_url, pr_head, merge_authorized_head, operations, created_at, updated_at)
			VALUES (1, 'd1', 1, 1, '/work/lib', 0, 'a', 'b', 'c', 'main', 'delivery/lib', 'READY_TO_MERGE', 'NONE', '', 8, 'https://github.com/acme/lib/pull/8', 'h', '', '{}', ` + at + `, ` + at + `)`,
	} {
		if _, err := db.ExecContext(ctx, seed); err != nil {
			t.Fatalf("seed %.60q: %v", seed, err)
		}
	}
	before := databaseState(t, db)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	child := osexec.Command(os.Args[0], "-test.run=^TestDeliveryUpgradeSurvivesAProcessThatDiesBeforeCommit$")
	child.Env = append(os.Environ(), env+"="+path)
	output, err := child.CombinedOutput()
	var exit *osexec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 3 {
		t.Fatalf("the child did not die before commit: %v\n%s", err, output)
	}
	if got := databaseState(t, openRaw(t, path)); !maps.Equal(got, before) {
		t.Fatalf("the killed upgrade changed the database:\n%v\nwant\n%v", got, before)
	}
	upgraded := openUpgraded(t, path)
	var version int
	if err := upgraded.QueryRowContext(ctx, `SELECT max(version) FROM schema_migrations`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != LatestVersion() || count(t, upgraded, `SELECT count(*) FROM pragma_foreign_key_check`) != 0 {
		t.Fatalf("after the restart: version %d, want %d with no foreign-key violations", version, LatestVersion())
	}
}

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
	if got := count(`SELECT count(*) FROM conversations WHERE ref_source = 'ISSUE'`); got != 1 {
		t.Fatalf("issue conversations = %d, want the one conversation of issue 1", got)
	}
	if got := count(`SELECT count(*) FROM conversations WHERE ref_source = 'AGENT' AND project_id = (SELECT id FROM projects WHERE uid = 'p1')`); got != 1 {
		t.Fatalf("agent conversations = %d", got)
	}
	if got := count(`SELECT count(*) FROM conversations WHERE ref_source = 'HARNESS' AND ref_id = 'CODEX'`); got != 1 {
		t.Fatalf("harness conversations = %d", got)
	}
	for kind, want := range map[string]int{"MAIL": 2, "HANDOFF": 1, "REVIEW": 1} {
		if got := count(`SELECT count(*) FROM messages WHERE type = ?`, kind); got != want {
			t.Errorf("%s messages = %d, want %d", kind, got, want)
		}
	}
	var verdict, summary, verification string
	if err := db.QueryRow(`SELECT verdict, summary, verification FROM messages WHERE type = 'REVIEW'`).Scan(&verdict, &summary, &verification); err != nil ||
		verdict != "CHANGES_REQUESTED" || summary != "fix it" || verification != `[{"id":"AC-1","status":"FAILED"}]` {
		t.Fatalf("review evidence = %q %q %q, %v", verdict, summary, verification, err)
	}
	if got := count(`SELECT count(*) FROM messages WHERE seq IN (1,2,3,4) AND conversation_id = (SELECT id FROM conversations WHERE ref_source = 'ISSUE')`); got != 4 {
		t.Fatalf("issue conversation messages = %d, want 4 across both generations", got)
	}
	if got := count(`SELECT count(*) FROM messages WHERE seq = 2 AND json_extract(deliveries, '$[0].status') = 'DELIVERED'`); got != 1 {
		t.Fatalf("deliveries = %d", got)
	}
	if got := count(`SELECT count(*) FROM usage WHERE turn_id = 'trn_dev' AND cost_usd_estimate = 0.5`); got != 1 {
		t.Fatalf("turn usage = %d", got)
	}
	if got := count(`SELECT count(*) FROM usage u JOIN messages m ON m.seq = u.message_seq WHERE m.body = 'hello' AND json_extract(u.cumulative, '$.costUsd') = 0.02 AND u.uncached_input = 50`); got != 1 {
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
	for _, gone := range []string{"objectives"} {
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

// guardTrippingV43 is a pre-057 database whose legacy rows trip the 047
// migration_guard (an empty generation that no execution owns), one of the
// seven cases TestRuntimeConsolidationRefusesToLoseData proves are refused.
func guardTrippingV43(t *testing.T) (string, map[string]string) {
	t.Helper()
	return seededAtV43(t, seedRuntimeV43, []string{
		`INSERT INTO objectives(id, project_id, title, status, wake_budget, created_at, updated_at)
			VALUES ('obj_lost', 'p1', 'lost', 'ACTIVE', 5, '2026-12-01T03:00:00Z', '2026-12-01T03:00:00Z')`,
		`INSERT INTO participants(id, objective_id, username, agent, role, workdir, created_at, duty)
			VALUES ('par_lost', 'obj_lost', 'dev', 'CLAUDE', 'Developer', '/w', '2026-12-01T03:00:00Z', 'ASSIGNEE')`,
	})
}

// G4 / P-12: the owner accepts discarding pre-057 data, so a legacy database
// that trips a guard must not keep the application from starting. Desired:
// Open succeeds with a fresh target schema, the old file is kept intact
// (set aside, not deleted) and a report names where it is.
func TestLegacyDatabaseThatFailsAGuardStartsFresh(t *testing.T) {
	path, before := guardTrippingV43(t)
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	db, err := Open(context.Background(), path)
	if err != nil {
		t.Fatalf("a legacy database that trips a pre-057 guard keeps the app from starting: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if got := count(t, db, `SELECT MAX(version) FROM schema_migrations`); got != len(migrations) {
		t.Fatalf("schema version = %d, want %d", got, len(migrations))
	}
	if got := count(t, db, `SELECT count(*) FROM pragma_foreign_key_check`); got != 0 {
		t.Fatalf("foreign key violations = %d", got)
	}

	var kept, reported string
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		name := filepath.Join(filepath.Dir(path), entry.Name())
		switch {
		case name == path || strings.HasSuffix(name, "-wal") || strings.HasSuffix(name, "-shm"):
		case strings.HasSuffix(name, ".json"):
			raw, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			reported += string(raw)
		default:
			if maps.Equal(databaseState(t, openRaw(t, name)), before) {
				kept = name
			}
		}
	}
	if kept == "" {
		t.Fatal("the legacy database was not kept anywhere beside the new one")
	}
	if !strings.Contains(reported, filepath.Base(kept)) {
		t.Fatalf("no report names the kept legacy database %s; reports: %q", kept, reported)
	}
}

// G4 / P-13: each refused launch must not leave one more full-size backup.
func TestRefusedUpgradeDoesNotAccumulateBackups(t *testing.T) {
	path, _ := guardTrippingV43(t)
	backups := make([]int, 0, 3)
	for launch := 1; launch <= 3; launch++ {
		if db, err := Open(context.Background(), path); err == nil {
			_ = db.Close()
		} else {
			t.Logf("launch %d refused: %v", launch, err)
		}
		backups = append(backups, len(filesMatching(t, path+"*.bak")))
	}
	if backups[2] > 1 || backups[2] != backups[0] {
		t.Fatalf("backups after launches 1, 2, 3 = %v: every launch keeps another backup", backups)
	}
}

type targetRow interface{ Create(*gorm.DB) error }

// seedEveryTargetTable writes at least one row in each of the 22 business
// tables of the target schema (057), as the alpha will have after real use.
func seedEveryTargetTable(t *testing.T, db *sql.DB) {
	t.Helper()
	orm := bind(db)
	at := time.Date(2026, 12, 13, 9, 30, 0, 0, time.UTC)
	put := func(rows ...targetRow) {
		t.Helper()
		for _, row := range rows {
			if err := row.Create(orm); err != nil {
				t.Fatalf("insert %T: %v", row, err)
			}
		}
	}
	repository := models.Repository{Name: "api", LocalPath: "/work/api", CreatedAt: at, UpdatedAt: at}
	project := models.Project{
		Name:           "Antra",
		Key:            "AEP",
		DeliveryPolicy: models.DeliveryPolicyPullRequests,
		CreatedAt:      at,
		UpdatedAt:      at,
	}
	role := models.Role{
		Name:         "Developer",
		Instructions: "Verify",
		Status:       models.RoleStatusActive,
		CreatedAt:    at,
		UpdatedAt:    at,
	}
	put(&repository, &project, &role)
	link := models.ProjectRepository{ProjectID: project.ID, RepositoryID: repository.ID, CreatedAt: at}
	dev := models.Agent{
		Username:  "emma",
		Name:      "Emma",
		RoleID:    role.ID,
		Status:    models.AgentStatusActive,
		Harness:   models.HarnessClaude,
		CreatedAt: at,
		UpdatedAt: at,
	}
	rev := models.Agent{
		Username:  "rita",
		Name:      "Rita",
		RoleID:    role.ID,
		Status:    models.AgentStatusActive,
		Harness:   models.HarnessCodex,
		CreatedAt: at,
		UpdatedAt: at,
	}
	doc := models.Knowledge{
		Name:      "Checklist",
		Status:    models.KnowledgeStatusDraft,
		Content:   "# Release",
		CreatedAt: at,
		UpdatedAt: at,
	}
	settings := models.Settings{ID: 1, ProjectID: &project.ID, CreatedAt: at, UpdatedAt: at}
	put(&link, &dev, &rev, &doc, &settings)
	issue := models.Issue{
		Key:             "AEP-1",
		ProjectID:       project.ID,
		AssigneeID:      &dev.ID,
		ReviewerID:      &rev.ID,
		Title:           "Retry",
		Priority:        models.IssuePriorityHigh,
		Status:          models.IssueStatusTodo,
		WorkspacePolicy: models.WorkspacePolicyIsolated,
		CommitPolicy:    models.CommitPolicyAllowCommits,
		DependsOn:       []int64{},
		Version:         1,
		CreatedAt:       at,
		UpdatedAt:       at,
	}
	put(&issue)
	commentKey := "req-1"
	comment := models.IssueComment{
		IssueID:   issue.ID,
		Key:       &commentKey,
		Actor:     models.ActorHuman,
		Content:   "Verify retry safety",
		CreatedAt: at,
	}
	activity := models.IssueActivity{
		IssueID:   issue.ID,
		Kind:      models.IssueActivityKindStatusChanged,
		Actor:     models.ActorHuman,
		Metadata:  models.IssueActivityMetadata{From: models.IssueStatusTodo, To: models.IssueStatusDone, Override: true, Reason: "x"},
		CreatedAt: at,
	}
	execution := models.Execution{
		IssueID:   issue.ID,
		Phase:     models.ExecutionPhaseRunning,
		Version:   1,
		CreatedAt: at,
		UpdatedAt: at,
		Metadata: models.ExecutionMetadata{Request: models.ExecutionRequest{
			Title:           "Retry",
			AssigneeID:      dev.ID,
			ReviewerID:      rev.ID,
			WorkspacePolicy: models.WorkspacePolicyIsolated,
			CommitPolicy:    models.CommitPolicyAllowCommits,
		}},
	}
	put(&comment, &activity, &execution)
	attemptKey := "start-1"
	attempt := models.ExecutionAttempt{
		ExecutionID: execution.ID,
		Number:      1,
		Key:         &attemptKey,
		Status:      models.AttemptStatusInProgress,
		CreatedAt:   at,
		UpdatedAt:   at,
	}
	participant := models.ExecutionParticipant{
		ExecutionID: execution.ID,
		AgentID:     dev.ID,
		Username:    "emma",
		Harness:     models.HarnessClaude,
		Duty:        models.DutyAssignee,
		Workdir:     "/work/api",
		CreatedAt:   at,
		UpdatedAt:   at,
	}
	put(&attempt, &participant)
	session := models.ExecutionSession{
		ParticipantID:   participant.ID,
		NativeSessionID: "b2c1",
		Status:          models.SessionStatusActive,
		Workdir:         "/work/api",
		CreatedAt:       at,
		UpdatedAt:       at,
	}
	put(&session)
	exit, later := 0, at.Add(time.Minute)
	turn := models.ExecutionTurn{
		SessionID: session.ID,
		AttemptID: attempt.ID,
		Trigger:   models.TurnTriggerStart,
		Status:    models.TurnStatusSucceeded,
		Prompt:    "Implement",
		FinalText: "Done",
		Metadata:  models.TurnMetadata{ExitCode: &exit},
		CreatedAt: at,
		UpdatedAt: later,
		EndedAt:   &later,
	}
	put(&turn)
	event := models.ExecutionEvent{
		TurnID:     turn.ID,
		Sequence:   1,
		Kind:       "item.completed",
		Payload:    []models.ExecutionObservation{{Kind: models.ObservationKindCommand, Command: "go test ./...", ExitCode: &exit, Succeeded: true}},
		OccurredAt: at,
	}
	conversation := models.Conversation{RefID: fmt.Sprint(issue.ID), Type: models.ConversationTypeIssue, CreatedAt: at, UpdatedAt: at}
	put(&event, &conversation)
	messageKey, checksum := "review-1", "sum"
	message := models.Message{
		ConversationID: conversation.ID,
		ExecutionID:    &execution.ID,
		AttemptID:      &attempt.ID,
		TurnID:         &turn.ID,
		Key:            &messageKey,
		Checksum:       &checksum,
		Type:           models.MessageTypeReview,
		Verdict:        models.ReviewVerdictChangesRequested,
		SenderType:     models.SenderTypeAgent,
		Sender:         "rita",
		Recipient:      "emma",
		Content:        "Two defects",
		Metadata:       models.MessageMetadata{Review: &models.MessageReview{Summary: "Two defects", Verification: "go test ./..."}},
		CreatedAt:      at,
		UpdatedAt:      at,
	}
	put(&message)
	cost, tokens := int64(3100), int64(1200)
	usage := models.Usage{
		TurnID:               &turn.ID,
		Harness:              models.HarnessClaude,
		Model:                "sonnet",
		UncachedInput:        &tokens,
		Output:               &tokens,
		CostMicroUSD:         &cost,
		CostKind:             models.UsageCostKindEstimated,
		Coverage:             models.UsageCoveragePartial,
		NormalizationVersion: 2,
		CreatedAt:            at,
	}
	delivery := models.Delivery{
		AttemptID:        attempt.ID,
		Policy:           models.DeliveryPolicyPullRequests,
		Status:           models.DeliveryStatusRunning,
		RemoteAuthorized: true,
		PlanRevision:     "9f2c",
		Version:          1,
		Subject:          "AEP-1: Retry",
		CreatedAt:        at,
		UpdatedAt:        at,
	}
	put(&usage, &delivery)
	deliveryRepo := models.DeliveryRepository{
		DeliveryID:     delivery.ID,
		RepositoryID:   repository.ID,
		Status:         models.DeliveryRepositoryStatusRunning,
		Path:           "/work/api",
		BaseCommit:     "8a1b",
		SnapshotCommit: "3f1a",
		PatchChecksum:  "ab12",
		TargetBranch:   "main",
		DeliveryBranch: "delivery/aep-1-a1-api",
		Version:        1,
		CreatedAt:      at,
		UpdatedAt:      at,
	}
	put(&deliveryRepo)
	put(&models.DeliveryEvent{
		DeliveryID:           delivery.ID,
		DeliveryRepositoryID: &deliveryRepo.ID,
		Kind:                 models.DeliveryEventKindPROpened,
		Actor:                models.ActorRuntime,
		Summary:              "Opened draft pull request #1.",
		CreatedAt:            at,
	})
	objective := models.Objective{
		UID:           "0b5e7d1c-3f4a-4c2b-9e8d-7a6f5e4d3c2b",
		Key:           "AEP-OBJ-1",
		ProjectID:     project.ID,
		Title:         "Retry",
		Orchestration: models.OrchestrationRunning,
		FollowUps:     models.FollowUpsOff,
		Author:        "lead",
		Version:       1,
		CreatedAt:     at,
		UpdatedAt:     at,
	}
	put(&objective)
	put(&models.ObjectiveEvent{
		ObjectiveID: objective.ID,
		Kind:        models.ObjectiveEventKindCreated,
		Actor:       models.ActorRuntime,
		Author:      "lead",
		CreatedAt:   at,
	})
	plan := models.Document{
		UID:              "3e8b0a4f-6c7d-4f5e-8b1a-0d9c8b7a6f5e",
		Key:              "AEP-PLAN-1",
		ProjectID:        project.ID,
		ObjectiveID:      &objective.ID,
		Type:             models.DocumentTypePlan,
		Title:            "Retry",
		Revision:         1,
		ApprovedRevision: 1,
		Author:           "lead",
		Version:          1,
		CreatedAt:        at,
		UpdatedAt:        at,
	}
	put(&plan)
	put(&models.DocumentRevision{
		UID:           "1c6f8e2d-4a5b-4d3c-8f9e-8b7a6f5e4d3c",
		DocumentID:    plan.ID,
		Number:        1,
		Title:         "Retry",
		Content:       "# Retry",
		ContentSHA256: "ab",
		Author:        "lead",
		Actor:         models.ActorRuntime,
		ApprovedAt:    &at,
		ApprovedBy:    "Owner",
		CreatedAt:     at,
	}, &models.DocumentLink{
		DocumentID: plan.ID,
		Revision:   1,
		Kind:       models.DocumentLinkIssue,
		TargetID:   issue.ID,
		CreatedAt:  at,
	})
	put(&models.Evidence{
		UID:          "2d7a9f3e-5b6c-4e4d-9a0f-9c8b7a6f5e4d",
		ProjectID:    project.ID,
		DocumentID:   plan.ID,
		Number:       1,
		Kind:         models.EvidenceCheck,
		Provenance:   models.ProvenanceAgent,
		RecordedBy:   "emma",
		Role:         "Developer",
		RepositoryID: &repository.ID,
		CommitSHA:    strings.Repeat("a", 40),
		Summary:      "go test ./...",
		Detail:       models.EvidenceDetail{ExitCode: &exit},
		Output:       "ok",
		CreatedAt:    at,
	})
	if err := rebuildMemory(context.Background(), db); err != nil {
		t.Fatal(err)
	}
}

// tableDigests returns, per table, the row count and a SHA-256 of every row's
// content over the columns the table has now, so a later added column does
// not change the digest but any changed, lost or extra row does.
func tableDigests(t *testing.T, db *sql.DB, columns map[string][]string) map[string]string {
	t.Helper()
	if columns == nil {
		columns = targetColumns(t, db)
	}
	out := map[string]string{}
	for table, cols := range columns {
		quoted := make([]string, len(cols))
		for i, col := range cols {
			quoted[i] = `quote("` + col + `")`
		}
		rows, err := db.Query(`SELECT ` + strings.Join(quoted, ` || '|' || `) + ` FROM "` + table + `" ORDER BY rowid`)
		if err != nil {
			t.Fatalf("digest %s: %v", table, err)
		}
		h, n := sha256.New(), 0
		for rows.Next() {
			var line string
			if err := rows.Scan(&line); err != nil {
				t.Fatal(err)
			}
			_, _ = io.WriteString(h, line+"\n")
			n++
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			t.Fatal(err)
		}
		out[table] = fmt.Sprintf("%d rows %s", n, hex.EncodeToString(h.Sum(nil))[:16])
	}
	return out
}

func targetColumns(t *testing.T, db *sql.DB) map[string][]string {
	t.Helper()
	sizes, err := tableSizes(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	columns := map[string][]string{}
	for table := range sizes {
		// FTS5 keeps its index in tables of its own.
		if strings.HasPrefix(table, "memory_text_") {
			continue
		}
		rows, err := db.Query(`SELECT name FROM pragma_table_info(?) ORDER BY cid`, table)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				t.Fatal(err)
			}
			columns[table] = append(columns[table], name)
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			t.Fatal(err)
		}
	}
	return columns
}

// G5 / P-15, P-16, P-48: the first patch release upgrades the alpha's target
// (v57) databases. Every post-057 row must survive a future migration, a
// failing one must change nothing, and the backup taken must restore every row.
func TestUpgradeFromTheTargetSchemaKeepsEveryRow(t *testing.T) {
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	target := len(migrations)
	seeded := func(t *testing.T) (string, *sql.DB, map[string][]string, map[string]string) {
		t.Helper()
		path := filepath.Join(t.TempDir(), "runtime.sqlite")
		db := openUpgraded(t, path)
		seedEveryTargetTable(t, db)
		for table, rows := range func() map[string]int { s, _ := tableSizes(context.Background(), db); return s }() {
			if table != "schema_migrations" && rows == 0 {
				t.Fatalf("seed left %s empty", table)
			}
		}
		columns := targetColumns(t, db)
		return path, db, columns, tableDigests(t, db, columns)
	}

	t.Run("a future migration keeps every row", func(t *testing.T) {
		ctx := context.Background()
		path, db, columns, before := seeded(t)
		next := migration{version: target + 1, name: "058_future.sql",
			sql: `ALTER TABLE executions ADD COLUMN qa_future TEXT NOT NULL DEFAULT ''; CREATE INDEX qa_future_idx ON usage(model)`}
		if err := upgradeDatabase(ctx, db, path, append(append([]migration{}, migrations...), next), target); err != nil {
			t.Fatalf("upgrade from %d: %v", target, err)
		}
		if got := count(t, db, `SELECT MAX(version) FROM schema_migrations`); got != target+1 {
			t.Fatalf("version = %d, want %d", got, target+1)
		}
		delete(before, "schema_migrations")
		after := tableDigests(t, db, columns)
		delete(after, "schema_migrations")
		if !maps.Equal(after, before) {
			t.Fatalf("rows changed across the upgrade:\n%v\nwant\n%v", after, before)
		}
		if got := count(t, db, `SELECT count(*) FROM pragma_foreign_key_check`); got != 0 {
			t.Fatalf("foreign key violations = %d", got)
		}
		backups := filesMatching(t, path+"*.bak")
		if len(backups) != 1 {
			t.Fatalf("backups = %v, want one", backups)
		}
		if reports := filesMatching(t, path+"*.report.json"); len(reports) != 0 {
			t.Fatalf("an upgrade that removes nothing left reports %v", reports)
		}
		// Documented restore (docs/v2/sqlite-architecture.md): the backup replaces
		// the file and opens with the same (v57) build, keeping every row.
		restored := filepath.Join(t.TempDir(), "restored.sqlite")
		raw, err := os.ReadFile(backups[0])
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(restored, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		back := openUpgraded(t, restored)
		got := tableDigests(t, back, columns)
		delete(got, "schema_migrations")
		if !maps.Equal(got, before) {
			t.Fatalf("the restored backup lost rows:\n%v\nwant\n%v", got, before)
		}
	})

	t.Run("a failing future migration changes nothing", func(t *testing.T) {
		ctx := context.Background()
		path, db, columns, before := seeded(t)
		failing := migration{version: target + 1, name: "058_fails.sql",
			sql: `ALTER TABLE executions ADD COLUMN qa_future TEXT; SELECT * FROM no_such_table`}
		err := upgradeDatabase(ctx, db, path, append(append([]migration{}, migrations...), failing), target)
		if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("unchanged at version %d", target)) {
			t.Fatalf("upgrade = %v", err)
		}
		if got := tableDigests(t, db, columns); !maps.Equal(got, before) {
			t.Fatalf("a failed upgrade changed rows:\n%v\nwant\n%v", got, before)
		}
		if got := count(t, db, `SELECT count(*) FROM pragma_table_info('executions') WHERE name = 'qa_future'`); got != 0 {
			t.Fatal("a failed upgrade left a schema change")
		}
		// 4bdbbd59: the database is unchanged, so the backup taken for the
		// refused upgrade is removed instead of piling up per launch. (Whether a
		// v57+ database is set aside is decided in migrate, which this direct
		// call does not reach; no 058 exists to drive it through Open.)
		if backups := filesMatching(t, path+"*.bak"); len(backups) != 0 {
			t.Fatalf("a refused upgrade left backups %v", backups)
		}
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("the database file is gone after a refused upgrade: %v", err)
		}
	})
}

// G4 verification: a legacy database left by a crash, with committed rows only
// in its WAL, is set aside whole: the rows in the WAL reach the kept file and
// the new database starts at the target schema.
func TestLegacyDatabaseWithAHotWALIsSetAsideWhole(t *testing.T) {
	path, _ := guardTrippingV43(t)
	live := openRaw(t, path)
	live.SetMaxOpenConns(1)
	exec(t, live, `PRAGMA wal_autocheckpoint = 0`)
	exec(t, live, `CREATE TABLE qa_wal_only(note TEXT)`)
	exec(t, live, `INSERT INTO qa_wal_only VALUES ('committed only in the WAL')`)
	want := databaseState(t, live)
	crashed := filepath.Join(t.TempDir(), "runtime.sqlite")
	for _, suffix := range []string{"", "-wal", "-shm"} {
		raw, err := os.ReadFile(path + suffix)
		if err != nil {
			t.Fatal(err)
		}
		if suffix == "-wal" && len(raw) == 0 {
			t.Fatal("the WAL is empty: the fixture left no rows in it")
		}
		if err := os.WriteFile(crashed+suffix, raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	db, err := Open(context.Background(), crashed)
	if err != nil {
		t.Fatalf("a crashed legacy database keeps the app from starting: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if got := count(t, db, `SELECT MAX(version) FROM schema_migrations`); got != len(migrations) {
		t.Fatalf("schema version = %d, want %d", got, len(migrations))
	}
	var kept []string
	for _, name := range filesMatching(t, crashed+".legacy-v43-*") {
		if !strings.HasSuffix(name, ".report.json") && !strings.HasSuffix(name, "-wal") && !strings.HasSuffix(name, "-shm") {
			kept = append(kept, name)
		}
	}
	if len(kept) != 1 {
		t.Fatalf("kept legacy files = %v, want one", kept)
	}
	if got := databaseState(t, openRaw(t, kept[0])); !maps.Equal(got, want) {
		t.Fatalf("the kept legacy database lost what its WAL held:\n%v\nwant\n%v", got, want)
	}
}

// R2-1: a legacy database that applied an earlier edit of a pre-057 migration
// fails the checksum check before any upgrade runs. Its data is discarded by
// 057 anyway, so it is set aside like a failed upgrade and the app starts.
func TestLegacyDatabaseWithAChangedMigrationStartsFresh(t *testing.T) {
	path, _ := seededAtV43(t, seedRuntimeV43, nil)
	raw := openRaw(t, path)
	if _, err := raw.Exec(`UPDATE schema_migrations SET checksum = 'edited-since' WHERE version = 21`); err != nil {
		t.Fatal(err)
	}
	before := databaseState(t, raw)
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	db, err := Open(context.Background(), path)
	if err != nil {
		t.Fatalf("a legacy database with a changed migration keeps the app from starting: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if got := count(t, db, `SELECT MAX(version) FROM schema_migrations`); got != len(migrations) {
		t.Fatalf("schema version = %d, want %d", got, len(migrations))
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	kept := false
	for _, entry := range entries {
		name := filepath.Join(filepath.Dir(path), entry.Name())
		if strings.Contains(entry.Name(), ".legacy-v43-") && !strings.HasSuffix(name, ".json") &&
			!strings.HasSuffix(name, "-wal") && !strings.HasSuffix(name, "-shm") {
			kept = maps.Equal(databaseState(t, openRaw(t, name)), before)
		}
	}
	if !kept {
		t.Fatal("the legacy database was not kept unchanged beside the new one")
	}
}

// QA-011: a database set aside is listed until the Owner has been told.
func TestSetAsideDatabasesAreListedUntilTheOwnerIsTold(t *testing.T) {
	path := filepath.Join(t.TempDir(), "collaboration.sqlite")
	if err := os.WriteFile(path, []byte("legacy"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := setLegacyAside(path, &legacyUpgradeError{from: 43, cause: errors.New("orphan rows")}); err != nil {
		t.Fatal(err)
	}
	found, err := SetAsideDatabases(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || found[0].FromVersion != 43 || found[0].Notified || !strings.HasPrefix(found[0].File, path+".legacy-v43-") {
		t.Fatalf("set aside = %+v", found)
	}
	if raw, err := os.ReadFile(found[0].File); err != nil || string(raw) != "legacy" {
		t.Fatalf("the set-aside file = %q, %v", raw, err)
	}
	if err := MarkNotified(found[0]); err != nil {
		t.Fatal(err)
	}
	if again, err := SetAsideDatabases(path); err != nil || len(again) != 1 || !again[0].Notified {
		t.Fatalf("after notice = %+v, %v", again, err)
	}
}
