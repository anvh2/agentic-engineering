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

	_ "modernc.org/sqlite"
)

var ErrNewerSchema = errors.New("database schema is newer than this application")

const maxOpenConns = 64

type Config struct {
	MaxOpenConns    int
	MaxIdleConns    int
	BusyTimeout     time.Duration
	MaxConnLifetime time.Duration
}

func DefaultConfig() Config {
	return Config{MaxOpenConns: 8, MaxIdleConns: 2, BusyTimeout: 10 * time.Second}
}

func (c Config) validate() error {
	if c.MaxOpenConns < 1 || c.MaxOpenConns > maxOpenConns || c.MaxIdleConns < 0 || c.MaxIdleConns > c.MaxOpenConns || c.BusyTimeout < time.Millisecond || c.MaxConnLifetime < 0 {
		return errors.New("invalid SQLite pool or busy timeout configuration")
	}
	return nil
}

func Open(ctx context.Context, path string) (*sql.DB, error) {
	return OpenWithConfig(ctx, path, DefaultConfig())
}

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
	q.Add("_pragma", "synchronous(FULL)")
	q.Add("_pragma", "journal_size_limit(4194304)")
	q.Set("_txlock", "immediate")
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
		var legacy *legacyUpgradeError
		if !errors.As(err, &legacy) {
			return nil, closeAfterOpenFailure(db, err)
		}
		// Fold the WAL into the main file first, so a crash between the
		// renames of the set-aside cannot leave committed pages behind.
		if _, ckErr := db.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`); ckErr != nil {
			return nil, closeAfterOpenFailure(db, errors.Join(err, fmt.Errorf("checkpoint the legacy database: %w", ckErr)))
		}
		if closeErr := db.Close(); closeErr != nil {
			return nil, errors.Join(err, fmt.Errorf("close database after open failure: %w", closeErr))
		}
		if err := setLegacyAside(path, legacy); err != nil {
			return nil, err
		}
		return OpenWithConfig(ctx, path, config)
	}
	return db, nil
}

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
