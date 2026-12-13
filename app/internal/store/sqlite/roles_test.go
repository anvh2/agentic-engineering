package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	team "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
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
	records, err := NewStore(upgraded).RoleRecords(ctx)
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

	upgraded, err := openThrough(ctx, path, 45)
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
	for _, name := range []string{"uq_sessions_participant_id_active", "uq_turns_session_id_running", "idx_messages_objective_id_seq", "idx_reviews_objective_id"} {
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

	upgraded, err := openThrough(ctx, path, 45)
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

// Roles that differ only in letter case are one role. The upgrade keeps the one
// whose text says something, appends other custom text that differs, moves the
// agents and skill preferences to it, and never drops what a Director wrote.
func TestUpgradeMergesRolesThatDifferOnlyInCase(t *testing.T) {
	db := upgradeFrom(t, 47,
		`INSERT INTO roles(name, instructions) VALUES ('Developer', 'Write tests first'), ('developer', 'Review before merge'), ('Auditor', 'Check secrets'), ('auditor', 'Check secrets')`,
		`INSERT INTO roles(name, instructions, origin, source_id, stable_id) VALUES ('Reviewer', 'Pack text', 'IMPORTED', 'pack', 'roles.reviewer')`,
		`INSERT INTO roles(name, instructions) VALUES ('reviewer', 'Pack text')`,
		`INSERT INTO agents(uid, username, name, role, harness, configuration, updated_at) VALUES
			('u1', 'ann', 'Ann', 'Developer', 'CLAUDE', '{"role":"Developer","username":"ann"}', '2026-12-01T00:00:00Z'),
			('u2', 'bob', 'Bob', 'developer', 'CODEX', '{"role":"developer","username":"bob"}', '2026-12-01T00:00:00Z'),
			('u3', 'cat', 'Cat', 'developer', 'CLAUDE', '{"role":"developer","username":"cat"}', '2026-12-01T00:00:00Z'),
			('u4', 'dan', 'Dan', 'reviewer', 'CLAUDE', '{"role":"reviewer","username":"dan"}', '2026-12-01T00:00:00Z')`,
		`INSERT INTO role_skill_preferences(role_name, harness, skill_name) VALUES
			('Developer', 'CLAUDE', 'lint'), ('developer', 'CLAUDE', 'lint'), ('developer', 'CODEX', 'format')`)
	values := func(query string) string {
		t.Helper()
		var got string
		if err := db.QueryRow(query).Scan(&got); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return got
	}
	for query, want := range map[string]string{
		`SELECT group_concat(name, ',') FROM (SELECT name FROM roles ORDER BY name)`:                                          "Auditor,Reviewer,developer",
		`SELECT instructions FROM roles WHERE name = 'developer'`:                                                             "Review before merge\n\nWrite tests first",
		`SELECT origin FROM roles WHERE name = 'Reviewer'`:                                                                    "IMPORTED",
		`SELECT group_concat(role, ',') FROM (SELECT role FROM agents ORDER BY username)`:                                     "developer,developer,developer,Reviewer",
		`SELECT json_extract(configuration, '$.role') FROM agents WHERE username = 'ann'`:                                     "developer",
		`SELECT json_extract(configuration, '$.username') FROM agents WHERE username = 'ann'`:                                 "ann",
		`SELECT group_concat(harness || ':' || skill_name, ',') FROM (SELECT * FROM role_skill_preferences ORDER BY harness)`: "CLAUDE:lint,CODEX:format",
		`SELECT count(*) FROM pragma_foreign_key_check`:                                                                       "0",
	} {
		if got := values(query); got != want {
			t.Errorf("%s = %q, want %q", query, got, want)
		}
	}
	if _, err := db.Exec(`INSERT INTO roles(name, instructions) VALUES ('DEVELOPER', 'again')`); err == nil {
		t.Error("the database accepted a role that differs from another only in letter case")
	}
}

// A role cannot be created under a spelling another role already has, in the
// store or in one batch, and saving the exact name still edits it.
func TestSaveRolesRefusesNamesThatDifferOnlyInCase(t *testing.T) {
	ctx := context.Background()
	s := NewStore(upgradeFrom(t, len(mustMigrations(t))))
	if err := s.SaveRoles(ctx, map[string]string{"Developer": "first"}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveRoles(ctx, map[string]string{"developer": "second"}); !errors.Is(err, team.ErrRoleNameTaken) {
		t.Fatalf("saving another spelling = %v, want ErrRoleNameTaken", err)
	}
	if err := s.SaveRoles(ctx, map[string]string{"Tester": "a", "TESTER": "b"}); !errors.Is(err, team.ErrRoleNameTaken) {
		t.Fatalf("one batch with two spellings = %v, want ErrRoleNameTaken", err)
	}
	if err := s.SaveRoles(ctx, map[string]string{"Developer": "edited"}); err != nil {
		t.Fatal(err)
	}
	roles, err := s.Roles(ctx)
	if err != nil || len(roles) != 1 || roles["Developer"] != "edited" {
		t.Fatalf("roles = %v, %v", roles, err)
	}
}

func mustMigrations(t *testing.T) []migration {
	t.Helper()
	ms, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	return ms
}
