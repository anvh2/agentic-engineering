// Package sqlite opens the V2 SQLite database and applies embedded,
// forward-only migrations. It owns the application's SQL and SQLite connection lifecycle.
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	_ "modernc.org/sqlite" // pure-Go driver: no extra cgo or system library in the DMG

	schema "github.com/anvh2/agentic-engineering/app/db"
)

// ErrNewerSchema means the database was written by a newer app version.
// Opening it would risk silent data loss, so it is refused.
var ErrNewerSchema = errors.New("database schema is newer than this application")

const maxOpenConns = 64

// Config bounds the SQLite connection pool and lock wait used by the app.
type Config struct {
	MaxOpenConns    int
	MaxIdleConns    int
	BusyTimeout     time.Duration
	MaxConnLifetime time.Duration
}

// DefaultConfig returns desktop defaults for a local WAL database.
func DefaultConfig() Config {
	return Config{MaxOpenConns: 8, MaxIdleConns: 2, BusyTimeout: 10 * time.Second}
}

func (c Config) validate() error {
	if c.MaxOpenConns < 1 || c.MaxOpenConns > maxOpenConns || c.MaxIdleConns < 0 || c.MaxIdleConns > c.MaxOpenConns || c.BusyTimeout < time.Millisecond || c.MaxConnLifetime < 0 {
		return errors.New("invalid SQLite pool or busy timeout configuration")
	}
	return nil
}

// Open opens (creating if needed) the database at path, applies pending
// migrations and returns a pool. Before migrating an existing database it
// writes a consistent snapshot next to it (VACUUM INTO, which includes WAL
// content) and keeps it.
func Open(ctx context.Context, path string) (*sql.DB, error) {
	return OpenWithConfig(ctx, path, DefaultConfig())
}

// OpenWithConfig opens the database using explicit pool and lock-wait limits.
func OpenWithConfig(ctx context.Context, path string, config Config) (*sql.DB, error) {
	if err := config.validate(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create data directory: %w", err)
	}
	q := url.Values{}
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", config.BusyTimeout.Milliseconds()))
	q.Add("_pragma", "synchronous(FULL)") // acknowledged critical writes survive a power loss
	// Without a limit the WAL keeps its largest size forever (15.7 MiB beside a
	// 15 MiB database on the owner's machine); this truncates it after a
	// checkpoint.
	q.Add("_pragma", "journal_size_limit(4194304)")
	q.Set("_txlock", "immediate") // writers take the lock at BEGIN, so CAS reads cannot go stale
	dsn := url.URL{Scheme: "file", Path: path, RawQuery: q.Encode()}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(config.MaxOpenConns)
	db.SetMaxIdleConns(config.MaxIdleConns)
	db.SetConnMaxLifetime(config.MaxConnLifetime)
	if err := db.PingContext(ctx); err != nil {
		return nil, closeAfterOpenFailure(db, fmt.Errorf("open database: %w", err))
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return nil, closeAfterOpenFailure(db, fmt.Errorf("secure database permissions: %w", err))
	}
	if err := migrate(ctx, db, path); err != nil {
		return nil, closeAfterOpenFailure(db, err)
	}
	return db, nil
}

// OpenCoordination opens the typed coordination store and owns its connection.
func OpenCoordination(ctx context.Context, path string, config Config) (*Coordination, error) {
	db, err := OpenWithConfig(ctx, path, config)
	if err != nil {
		return nil, err
	}
	return NewCoordination(db), nil
}

func (s *Coordination) Close() error {
	return s.db.Close()
}

func closeAfterOpenFailure(db *sql.DB, cause error) error {
	if err := db.Close(); err != nil {
		return errors.Join(cause, fmt.Errorf("close database after open failure: %w", err))
	}
	return cause
}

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
		out = append(out, migration{
			version:      v,
			name:         n,
			sql:          string(b),
			legacyImport: n == "005_import_legacy_desktop_records.sql",
			repair:       n == repairMigration,
		})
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
		if current > 0 {
			if err := backupSchema(ctx, db, path, current); err != nil {
				return err
			}
		}
		if err := applyMigrations(ctx, db, ms, current); err != nil {
			return err
		}
	}
	if err := verifySchema(ctx, db, path); err != nil {
		return err
	}
	return recordChecksums(ctx, db, ms)
}

// applyMigrations applies ms[from:] in order, each in its own transaction.
func applyMigrations(ctx context.Context, db *sql.DB, ms []migration, from int) error {
	for _, m := range ms[from:] {
		if strings.HasPrefix(m.sql, foreignKeysOffDirective) {
			if err := applyWithForeignKeysOff(ctx, db, m); err != nil {
				return fmt.Errorf("apply %s: %w", m.name, err)
			}
			continue
		}
		err := withTransaction(ctx, db, func(tx *sql.Tx) error {
			// Another desktop process may have upgraded between discovery
			// and the acquisition of this write lock.
			var applied int
			err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM schema_migrations WHERE version = ?", m.version).Scan(&applied)
			if err != nil || applied != 0 {
				return err
			}
			if m.legacyImport {
				legacy, err := hasLegacyDesktopRecords(ctx, tx)
				if err != nil {
					return err
				}
				if legacy {
					if _, err := tx.ExecContext(ctx, ms[3].sql); err != nil {
						return fmt.Errorf("create normalized desktop schema for legacy import: %w", err)
					}
					if _, err := tx.ExecContext(ctx, m.sql); err != nil {
						return err
					}
				}
			} else if m.repair {
				if err := repairIssueConversationMessages(ctx, tx, ms, m.sql); err != nil {
					return err
				}
			} else if _, err := tx.ExecContext(ctx, m.sql); err != nil {
				return err
			}
			_, err = tx.ExecContext(ctx, `INSERT INTO schema_migrations(version, name, applied_at, checksum) VALUES (?, ?, ?, ?)`,
				m.version, m.name, time.Now().UTC().Format(time.RFC3339Nano), checksum(m))
			return err
		})
		if err != nil {
			return fmt.Errorf("apply %s: %w", m.name, err)
		}
	}
	return nil
}

func backupSchema(ctx context.Context, db *sql.DB, path string, version int) (err error) {
	target, err := os.CreateTemp(filepath.Dir(path), fmt.Sprintf("%s.v%d-*.bak", filepath.Base(path), version))
	if err != nil {
		return fmt.Errorf("reserve schema backup: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.Remove(target.Name()))
		}
	}()
	if err := target.Close(); err != nil {
		return fmt.Errorf("close empty schema backup: %w", err)
	}
	if _, err := db.ExecContext(ctx, "VACUUM INTO ?", target.Name()); err != nil {
		return fmt.Errorf("snapshot before migration: %w", err)
	}
	return nil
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

// foreignKeysOffDirective marks a migration that rebuilds tables. SQLite can
// only change a CHECK constraint by creating a new table, which needs foreign
// keys off; the pragma cannot change inside a transaction, so the migration runs
// on one pinned connection. Before commit, foreign_key_check must report nothing.
const foreignKeysOffDirective = "-- migrate: foreign-keys-off"

func applyWithForeignKeysOff(ctx context.Context, db *sql.DB, m migration) (err error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		return err
	}
	// Whatever happens, the connection returns to the pool with enforcement on.
	defer func() {
		if _, restoreErr := conn.ExecContext(context.WithoutCancel(ctx), "PRAGMA foreign_keys = ON"); restoreErr != nil {
			err = errors.Join(err, fmt.Errorf("restore foreign keys: %w", restoreErr))
		}
	}()
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin SQLite transaction: %w", err)
	}
	defer func() { err = rollbackOnReturn(tx, err) }()
	var applied int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM schema_migrations WHERE version = ?", m.version).Scan(&applied); err != nil || applied != 0 {
		return err
	}
	if _, err := tx.ExecContext(ctx, m.sql); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return err
	}
	violations := 0
	for rows.Next() {
		violations++
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	if violations > 0 {
		return fmt.Errorf("%d foreign key violations after the rebuild; the migration was rolled back", violations)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations(version, name, applied_at, checksum) VALUES (?, ?, ?, ?)`,
		m.version, m.name, time.Now().UTC().Format(time.RFC3339Nano), checksum(m)); err != nil {
		return err
	}
	return tx.Commit()
}

func utcNow() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}

func validUID(value string) bool {
	id, err := uuid.Parse(value)
	return err == nil && id.String() == value && id.Variant() == uuid.RFC4122 && (id.Version() == 4 || id.Version() == 7)
}
