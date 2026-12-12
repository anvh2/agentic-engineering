package sqlite

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

// upgradeFrom builds a database at the given schema version with the embedded
// migrations, runs seeds against it as the previous build would have left
// it, and opens it with the current migrations.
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
	if err := applyMigrations(ctx, db, migrations[:version], 0); err != nil {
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
	upgraded, err := Open(ctx, path)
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
