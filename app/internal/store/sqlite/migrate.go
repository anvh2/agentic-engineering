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

	_ "modernc.org/sqlite"

	schema "github.com/anvh2/agentic-engineering/app/db"
)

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

func LatestVersion() int {
	ms, err := loadMigrations()
	if err != nil {
		return 0
	}
	return len(ms)
}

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
	// A legacy database (older than the 057 reset) holds only data the Owner
	// accepted to discard, so a history or checksum mismatch sets it aside
	// like a failed upgrade instead of keeping the app from starting.
	legacy := current > 0 && current < legacyResetVersion
	if first != 1 || count != current {
		err := fmt.Errorf("%w: migration history must contain every version from 1 to %d (first %d, %d records)", ErrSchemaDrift, current, first, count)
		if legacy {
			return &legacyUpgradeError{from: current, cause: err}
		}
		return err
	}
	if err := verifyChecksums(ctx, db, ms); err != nil {
		if legacy {
			return &legacyUpgradeError{from: current, cause: err}
		}
		return err
	}
	if current < len(ms) {
		if err := upgradeDatabase(ctx, db, path, ms, current); err != nil {
			if legacy {
				return &legacyUpgradeError{from: current, cause: err}
			}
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
