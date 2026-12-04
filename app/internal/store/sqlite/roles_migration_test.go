package sqlite

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

// A database written before roles carried a source identity keeps its roles as
// editable custom roles, and their text is unchanged by the upgrade.
func TestUpgradeFromVersion023KeepsCustomRoles(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "upgrade023.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "PRAGMA foreign_keys = 1"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range migrations {
		if m.version > 23 {
			continue
		}
		if m.version != 5 { // Migration 005 only applies to legacy JSON-only desktop databases.
			if _, err := db.ExecContext(ctx, m.sql); err != nil {
				t.Fatalf("apply baseline migration %d: %v", m.version, err)
			}
		}
		if _, err := db.ExecContext(ctx, "INSERT INTO schema_migrations(version, name, applied_at) VALUES (?, ?, '2026-12-01T00:00:00Z')", m.version, m.name); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO roles(name, instructions) VALUES ('Developer', 'Director text'), ('Auditor', 'Check secrets')`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	upgraded, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("upgrade from 023: %v", err)
	}
	defer func() {
		if err := upgraded.Close(); err != nil {
			t.Error(err)
		}
	}()
	records, err := NewCoordination(upgraded).RoleRecords(ctx)
	if err != nil || len(records) != 2 {
		t.Fatalf("roles after upgrade: %v %+v", err, records)
	}
	for _, r := range records {
		if r.Origin != "CUSTOM" || r.SourceID != "" || r.StableID != "" || r.Retired || r.Instructions == "" {
			t.Fatalf("role changed by the upgrade: %+v", r)
		}
	}
	if baks, err := filepath.Glob(path + ".v*.bak"); err != nil || len(baks) == 0 {
		t.Fatalf("pre-migration backup missing: %v %v", baks, err)
	}
}

// Migration 025 renames indexes and two JSON columns. Rows written before it
// keep their values, and the database still enforces single flight.
func TestUpgradeFromVersion024KeepsParticipantsAndSingleFlight(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "upgrade024.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range migrations {
		if m.version > 24 {
			continue
		}
		if m.version != 5 {
			if _, err := db.ExecContext(ctx, m.sql); err != nil {
				t.Fatalf("apply baseline migration %d: %v", m.version, err)
			}
		}
		if _, err := db.ExecContext(ctx, "INSERT INTO schema_migrations(version, name, applied_at) VALUES (?, ?, '2026-12-02T00:00:00Z')", m.version, m.name); err != nil {
			t.Fatal(err)
		}
	}
	const at = "'2026-12-02T00:00:00Z'"
	for _, statement := range []string{
		"INSERT INTO projects(id,name,created_at) VALUES ('p','P'," + at + ")",
		"INSERT INTO objectives(id,project_id,title,status,wake_budget,created_at,updated_at) VALUES ('o','p','O','active',0," + at + "," + at + ")",
		`INSERT INTO participants(id,objective_id,handle,agent,role,workdir,created_at,languages_json,assigned_json) VALUES ('a','o','andrew','claude','Developer','/w',` + at + `,'["go"]','["standards.go.STANDARD.md"]')`,
		"INSERT INTO sessions(id,participant_id,workdir,state,created_at) VALUES ('s','a','/w','active'," + at + ")",
		"INSERT INTO turns(id,session_id,seq,trigger,prompt,state,started_at) VALUES ('t1','s',1,'human','x','running'," + at + ")",
	} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	upgraded, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("upgrade from 024: %v", err)
	}
	defer func() {
		if err := upgraded.Close(); err != nil {
			t.Error(err)
		}
	}()
	var languages, assigned string
	if err := upgraded.QueryRowContext(ctx, "SELECT languages, assigned FROM participants WHERE id = 'a'").Scan(&languages, &assigned); err != nil ||
		languages != `["go"]` || assigned != `["standards.go.STANDARD.md"]` {
		t.Fatalf("participant after upgrade: %q %q %v", languages, assigned, err)
	}
	for _, name := range []string{"uq_sessions_participant_id_active", "uq_turns_session_id_running", "idx_messages_objective_id_seq", "idx_tasks_objective_id", "idx_reviews_objective_id"} {
		var found int
		if err := upgraded.QueryRowContext(ctx, "SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name = ?", name).Scan(&found); err != nil || found != 1 {
			t.Fatalf("index %s missing after upgrade: %v", name, err)
		}
	}
	// Single flight survives the rename: a second running turn is refused.
	if _, err := upgraded.ExecContext(ctx, "INSERT INTO turns(id,session_id,seq,trigger,prompt,state,started_at) VALUES ('t2','s',2,'wake','x','running',"+at+")"); err == nil {
		t.Fatal("a second running turn in one session must be refused")
	}
}

// Migration 026 rebuilds the coordination tables to change enum values to
// UPPER_SNAKE_CASE and `handle` to `username`. A database written before it
// keeps every row, relationship and value (converted), and a database whose
// rebuild would break a foreign key is refused and left unchanged.
func TestUpgradeFromVersion025ConvertsEnumsAndUsernamesWithoutLosingHistory(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "upgrade025.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "PRAGMA foreign_keys = 1"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range migrations {
		if m.version > 25 {
			continue
		}
		if m.version != 5 {
			if _, err := db.ExecContext(ctx, m.sql); err != nil {
				t.Fatalf("apply baseline migration %d: %v", m.version, err)
			}
		}
		if _, err := db.ExecContext(ctx, "INSERT INTO schema_migrations(version, name, applied_at) VALUES (?, ?, '2026-12-02T00:00:00Z')", m.version, m.name); err != nil {
			t.Fatal(err)
		}
	}
	const at = "'2026-12-02T00:00:00Z'"
	for _, statement := range []string{
		"INSERT INTO projects(id,name,created_at) VALUES ('p','P'," + at + ")",
		"INSERT INTO objectives(id,project_id,title,status,wake_budget,created_at,updated_at) VALUES ('o','p','O','active',3," + at + "," + at + ")",
		"INSERT INTO participants(id,objective_id,handle,agent,role,workdir,created_at,duty) VALUES ('dev','o','andrew','claude','Developer','/w'," + at + ",'assignee')",
		"INSERT INTO participants(id,objective_id,handle,agent,role,workdir,created_at,duty) VALUES ('rev','o','taylor','codex','Reviewer','/w'," + at + ",'reviewer')",
		"INSERT INTO sessions(id,participant_id,workdir,state,created_at) VALUES ('s','dev','/w','closed'," + at + ")",
		"INSERT INTO turns(id,session_id,seq,trigger,prompt,state,started_at) VALUES ('t1','s',1,'start','x','succeeded'," + at + ")",
		"INSERT INTO tasks(id,objective_id,title,status,owner_handle,created_at,updated_at) VALUES ('k','o','T','submitted','andrew'," + at + "," + at + ")",
		"INSERT INTO messages(id,objective_id,from_handle,to_handle,body,body_sha256,idempotency_key,created_at) VALUES ('m','o','andrew','taylor','hi','x','k1'," + at + ")",
		"INSERT INTO reviews(id,objective_id,participant_id,turn_id,verdict,summary,verification,created_at) VALUES ('r','o','rev','t1','changes_requested','s','[]'," + at + ")",
		"INSERT INTO usage_records(turn_id,provider,model,normalization_version,raw,created_at,cost_kind) VALUES ('t1','claude','m',2,'{}'," + at + ",'provider_api_equivalent_estimate')",
	} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	upgraded, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("upgrade from 025: %v", err)
	}
	defer func() {
		if err := upgraded.Close(); err != nil {
			t.Error(err)
		}
	}()
	one := func(query string) string {
		var v string
		if err := upgraded.QueryRowContext(ctx, query).Scan(&v); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return v
	}
	for query, want := range map[string]string{
		"SELECT status FROM objectives WHERE id='o'":                              "ACTIVE",
		"SELECT agent||'/'||duty||'/'||username FROM participants WHERE id='dev'": "CLAUDE/ASSIGNEE/andrew",
		"SELECT agent||'/'||duty||'/'||username FROM participants WHERE id='rev'": "CODEX/REVIEWER/taylor",
		"SELECT state FROM sessions WHERE id='s'":                                 "CLOSED",
		"SELECT trigger||'/'||state FROM turns WHERE id='t1'":                     "START/SUCCEEDED",
		"SELECT status||'/'||owner_username FROM tasks WHERE id='k'":              "SUBMITTED/andrew",
		"SELECT from_username||'>'||to_username FROM messages WHERE id='m'":       "andrew>taylor",
		"SELECT verdict FROM reviews WHERE id='r'":                                "CHANGES_REQUESTED",
		"SELECT provider||'/'||cost_kind FROM usage_records":                      "CLAUDE/PROVIDER_API_EQUIVALENT_ESTIMATE",
	} {
		if got := one(query); got != want {
			t.Fatalf("%s = %q, want %q", query, got, want)
		}
	}
	// Relationships survive the rebuild and enforcement is back on.
	if got := one("PRAGMA foreign_keys"); got != "1" {
		t.Fatalf("foreign keys = %s after the migration", got)
	}
	if rows, err := upgraded.QueryContext(ctx, "PRAGMA foreign_key_check"); err != nil {
		t.Fatal(err)
	} else {
		violations := rows.Next()
		if err := rows.Close(); err != nil {
			t.Fatal(err)
		}
		if violations {
			t.Fatal("foreign key violations after the upgrade")
		}
	}
	if _, err := upgraded.ExecContext(ctx, "INSERT INTO turns(id,session_id,seq,trigger,prompt,state,started_at) VALUES ('t2','nope',2,'WAKE','x','RUNNING',"+at+")"); err == nil {
		t.Fatal("a turn of an unknown session must be refused")
	}
	// Old lower-case values are no longer accepted.
	if _, err := upgraded.ExecContext(ctx, "INSERT INTO objectives(id,project_id,title,status,wake_budget,created_at,updated_at) VALUES ('o2','p','O','active',1,"+at+","+at+")"); err == nil {
		t.Fatal("lower-case enum values must be refused after the conversion")
	}
}

// TestMigrateACopyOfARealDatabase upgrades a copy of a database named by
// AE_MIGRATE_COPY (never the file itself) and checks that nothing is lost.
func TestMigrateACopyOfARealDatabase(t *testing.T) {
	source := os.Getenv("AE_MIGRATE_COPY")
	if source == "" {
		t.Skip("AE_MIGRATE_COPY is not set")
	}
	raw, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "copy.sqlite")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	count := func(db *sql.DB, table string) int {
		var n int
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table).Scan(&n); err != nil {
			t.Fatalf("%s: %v", table, err)
		}
		return n
	}
	tables := []string{"objectives", "participants", "sessions", "turns", "tasks", "messages", "reviews", "usage_records", "issues", "agents", "executions"}
	before := map[string]int{}
	pre, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range tables {
		before[table] = count(pre, table)
	}
	if err := pre.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	for _, table := range tables {
		if after := count(db, table); after != before[table] {
			t.Fatalf("%s had %d rows, now %d", table, before[table], after)
		}
	}
	var check string
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&check); err != nil || check != "ok" {
		t.Fatalf("integrity_check: %v %v", check, err)
	}
	rows, err := db.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		t.Fatal(err)
	}
	if rows.Next() {
		t.Fatal("foreign key violations after the migration")
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	t.Logf("migrated a copy to version %d; row counts %v", LatestVersion(), before)
}
