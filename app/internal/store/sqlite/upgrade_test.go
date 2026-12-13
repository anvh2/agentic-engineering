package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"os"
	osexec "os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// preExecutionHistoryV43 is history from before the database had executions, in
// the shape found on a real installation: turns, mail, a review and usage in an
// objective no execution owns. It also holds a Director message that a fresh
// start replayed into the earlier generation of an execution.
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

// seededAtV43 writes a version 43 database holding the given history, in WAL
// mode as the application keeps it, and returns its path and state.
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
		`SELECT count(*) FROM execution_turns`:                                        3,
		`SELECT count(*) FROM execution_turns WHERE id LIKE 'trn_pre%'`:               0,
		`SELECT count(*) FROM execution_participants`:                                 3,
		`SELECT count(*) FROM execution_sessions`:                                     3,
		`SELECT count(*) FROM messages`:                                               7,
		`SELECT count(*) FROM messages WHERE type IN ('DIRECTOR', 'AGENT', 'SYSTEM')`: 3,
		`SELECT count(*) FROM messages WHERE generation = 'obj_pre'`:                  0,
		`SELECT count(*) FROM messages WHERE id = 'msg_replay'`:                       0,
		`SELECT count(*) FROM messages WHERE type = 'REVIEW'`:                         1,
		`SELECT coalesce(sum(json_array_length(deliveries)), 0) FROM messages`:        1,
		`SELECT count(*) FROM usage WHERE turn_id IS NOT NULL`:                        1,
		`SELECT count(*) FROM messages WHERE verdict IS NOT NULL`:                     1,
		`SELECT count(*) FROM executions WHERE generation = 'obj_new'`:                1,
		`SELECT count(*) FROM pragma_foreign_key_check`:                               0,
		`SELECT count(*) FROM sqlite_temp_master WHERE type = 'table'`:                0,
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
	if !maps.Equal(report.Removed, want) {
		t.Fatalf("removed = %v\nwant     %v", report.Removed, want)
	}

	// The backup holds what was removed, and restoring it gives a database that
	// upgrades again.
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
	// The last step fails after every real migration has run.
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
			os.Exit(3) // every migration ran and nothing is committed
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

// A process that dies while the delivery simplification (migration 056) has
// run, before its transaction commits, leaves the version 55 database as it
// was, and the next start upgrades it.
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
			os.Exit(3) // migration 056 ran and nothing is committed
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
	var status, issue string
	if err := upgraded.QueryRowContext(ctx, `SELECT r.status, i.status FROM delivery_repositories r JOIN deliveries d ON d.id = r.group_id JOIN issues i ON i.id = d.issue_id`).Scan(&status, &issue); err != nil {
		t.Fatal(err)
	}
	if status != "COMPLETED" || issue != "DONE" {
		t.Fatalf("after the restart: repository %s, issue %s", status, issue)
	}
}
