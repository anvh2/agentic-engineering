package sqlite

import (
	"context"
	"database/sql"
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
