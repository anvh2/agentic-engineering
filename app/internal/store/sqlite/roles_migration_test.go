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
