// Package sqlite opens the V2 SQLite database and applies embedded,
// forward-only migrations. It owns the application's SQL and SQLite connection lifecycle.
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	_ "modernc.org/sqlite" // pure-Go driver: no extra cgo or system library in the DMG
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

// DefaultConfig returns desktop defaults for a local WAL database. The
// application sizes its pool from its own configuration; these serve callers
// without one, such as tests.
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

// OpenStore opens the typed coordination store and owns its connection.
func OpenStore(ctx context.Context, path string, config Config) (*Store, error) {
	db, err := OpenWithConfig(ctx, path, config)
	if err != nil {
		return nil, err
	}
	return NewStore(db), nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func closeAfterOpenFailure(db *sql.DB, cause error) error {
	if err := db.Close(); err != nil {
		return errors.Join(cause, fmt.Errorf("close database after open failure: %w", err))
	}
	return cause
}

func utcNow() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}

func validUID(value string) bool {
	id, err := uuid.Parse(value)
	return err == nil && id.String() == value && id.Variant() == uuid.RFC4122 && (id.Version() == 4 || id.Version() == 7)
}
