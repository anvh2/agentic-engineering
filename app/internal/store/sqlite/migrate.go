// Package sqlite opens the V2 SQLite database and applies embedded,
// forward-only migrations. It owns the application's SQL and SQLite connection lifecycle.
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"

	_ "modernc.org/sqlite" // pure-Go driver: no extra cgo or system library in the DMG

	schema "github.com/anvh2/agentic-engineering/app/db"
)

// ErrNewerSchema means the database was written by a newer app version.
// Opening it would risk silent data loss, so it is refused.
type migration struct {
	version      int
	name         string
	sql          string
	legacyImport bool
	repair       bool
}

func loadMigrations() ([]migration, error) {
	entries, err := fs.ReadDir(schema.Migrations, "migrations")
	if err != nil {
		return nil, err
	}
	var out []migration
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		n := e.Name()
		v, err := strconv.Atoi(strings.SplitN(n, "_", 2)[0])
		if err != nil {
			return nil, fmt.Errorf("migration %q: name must start with a number", n)
		}
		b, err := schema.Migrations.ReadFile("migrations/" + n)
		if err != nil {
			return nil, err
		}
		loaded := migration{
			version:      v,
			name:         n,
			sql:          string(b),
			legacyImport: n == "005_import_legacy_desktop_records.sql",
			repair:       n == repairMigration,
		}
		out = append(out, loaded)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].version < out[j].version })
	for i, m := range out {
		if m.version != i+1 {
			return nil, fmt.Errorf("migrations must be numbered contiguously from 1; got %s", m.name)
		}
	}
	return out, nil
}

// LatestVersion is the schema version this build migrates to.
func LatestVersion() int {
	ms, err := loadMigrations()
	if err != nil {
		return 0
	}
	return len(ms)
}

// migrate brings the database to the latest version and verifies it. A newer
// schema, a changed applied migration or a schema missing part of its history
// is refused. Checksums of migrations applied before they were recorded are
// stored only once the schema has been verified.
func migrate(ctx context.Context, db *sql.DB, path string) error {
	ms, err := loadMigrations()
	if err != nil {
		return err
	}
	if err := ensureMigrationTable(ctx, db); err != nil {
		return err
	}
	var first, current, count int
	if err := db.QueryRowContext(ctx, `SELECT COALESCE(MIN(version), 1), COALESCE(MAX(version), 0), COUNT(*) FROM schema_migrations`).Scan(&first, &current, &count); err != nil {
		return err
	}
	if current > len(ms) {
		return fmt.Errorf("%w: database at version %d, application knows %d", ErrNewerSchema, current, len(ms))
	}
	// Versions are unique integer keys, so these bounds and the row count prove
	// the ledger contains exactly 1 through current, including an empty ledger.
	if first != 1 || count != current {
		return fmt.Errorf("%w: migration history must contain every version from 1 to %d (first %d, %d records)", ErrSchemaDrift, current, first, count)
	}
	if err := verifyChecksums(ctx, db, ms); err != nil {
		return err
	}
	if current < len(ms) {
		if err := upgradeDatabase(ctx, db, path, ms, current); err != nil {
			return err
		}
	}
	if err := verifySchema(ctx, db, path); err != nil {
		return err
	}
	return recordChecksums(ctx, db, ms)
}

func hasLegacyDesktopRecords(ctx context.Context, tx *sql.Tx) (bool, error) {
	var count int
	err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master
		WHERE type = 'table' AND name IN ('desktop_agents', 'desktop_issues', 'desktop_agent_snapshots')`).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("inspect legacy desktop schema: %w", err)
	}
	if count == 0 {
		return false, nil
	}
	if count != 3 {
		return false, errors.New("legacy desktop schema is incomplete; expected all three desktop tables")
	}
	return true, nil
}
