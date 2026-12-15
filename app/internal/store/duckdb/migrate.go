package duckdb

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	schema "github.com/anvh2/agentic-engineering/app/db"
)

const legacyFirstMigration = "001_create_observability.sql"

var (
	ErrLegacySchema      = errors.New("observability file was written by the earlier telemetry schema")
	ErrNewerSchema       = errors.New("observability schema is newer than this build")
	ErrMigrationMismatch = errors.New("observability migration was changed after application")
)

type migration struct {
	version  int
	name     string
	body     string
	checksum string
}

func migrations() ([]migration, error) {
	const directory = "migrations/duckdb"
	entries, err := fs.ReadDir(schema.ObservabilityMigrations, directory)
	if err != nil {
		return nil, fmt.Errorf("read DuckDB migrations: %w", err)
	}
	result := make([]migration, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		part, _, ok := strings.Cut(entry.Name(), "_")
		if !ok {
			return nil, fmt.Errorf("invalid observability migration name %q", entry.Name())
		}
		version, err := strconv.Atoi(part)
		if err != nil || version < 1 {
			return nil, fmt.Errorf("invalid observability migration version in %q", entry.Name())
		}
		body, err := schema.ObservabilityMigrations.ReadFile(directory + "/" + entry.Name())
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", entry.Name(), err)
		}
		checksum := fmt.Sprintf("%x", sha256.Sum256(body))
		result = append(result, migration{version: version, name: entry.Name(), body: string(body), checksum: checksum})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].version < result[j].version })
	for i, item := range result {
		if item.version != i+1 {
			return nil, fmt.Errorf("DuckDB migrations must have contiguous versions starting at 1: %s", item.name)
		}
	}
	return result, nil
}

func ApplyMigrations(ctx context.Context, database *sql.DB) error {
	if database == nil {
		return errors.New("DuckDB connection is required")
	}
	available, err := migrations()
	if err != nil {
		return err
	}
	_, err = database.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY,
		name VARCHAR NOT NULL,
		checksum VARCHAR NOT NULL,
		applied_at TIMESTAMP NOT NULL DEFAULT current_timestamp
	)`)
	if err != nil {
		return fmt.Errorf("create DuckDB migration ledger: %w", err)
	}
	rows, err := database.QueryContext(ctx, `SELECT version, name, checksum FROM schema_migrations ORDER BY version`)
	if err != nil {
		return fmt.Errorf("read DuckDB migration ledger: %w", err)
	}
	applied := make([]migration, 0)
	for rows.Next() {
		var item migration
		if err := rows.Scan(&item.version, &item.name, &item.checksum); err != nil {
			return errors.Join(err, rows.Close())
		}
		applied = append(applied, item)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	if len(applied) > 0 && applied[0].name == legacyFirstMigration {
		return ErrLegacySchema
	}
	if len(applied) > len(available) {
		return fmt.Errorf("%w: found %d versions, know %d", ErrNewerSchema, len(applied), len(available))
	}
	for i, old := range applied {
		if old.version != i+1 {
			return fmt.Errorf("%w: non-contiguous version %d", ErrMigrationMismatch, old.version)
		}
		if old.name != available[i].name || old.checksum != available[i].checksum {
			return fmt.Errorf("%w: %s", ErrMigrationMismatch, old.name)
		}
	}
	for _, next := range available[len(applied):] {
		if err := applyOne(ctx, database, next); err != nil {
			return fmt.Errorf("apply DuckDB migration %s: %w", next.name, err)
		}
	}
	return nil
}

func OpenMigrated(ctx context.Context, path string) (*sql.DB, bool, error) {
	database, err := Open(ctx, path)
	if err != nil {
		return nil, false, err
	}
	err = ApplyMigrations(ctx, database)
	if err == nil {
		return database, false, nil
	}
	err = errors.Join(err, database.Close())
	if !errors.Is(err, ErrLegacySchema) {
		return nil, false, fmt.Errorf("migrate observability store: %w", err)
	}
	if err := setAside(path, time.Now().UTC()); err != nil {
		return nil, false, fmt.Errorf("set aside the earlier observability store: %w", err)
	}
	database, err = Open(ctx, path)
	if err != nil {
		return nil, true, err
	}
	if err := ApplyMigrations(ctx, database); err != nil {
		return nil, true, errors.Join(fmt.Errorf("migrate observability store: %w", err), database.Close())
	}
	return database, true, nil
}

func setAside(path string, now time.Time) error {
	aside := path + ".legacy-" + now.Format("20060102T150405.000000000")
	err := os.Rename(path+".wal", aside+".wal")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return os.Rename(path, aside)
}

func applyOne(ctx context.Context, database *sql.DB, next migration) (err error) {
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, tx.Rollback())
		}
	}()
	for _, statement := range splitStatements(next.body) {
		if _, err = tx.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx,
		`INSERT INTO schema_migrations (version, name, checksum) VALUES (?, ?, ?)`,
		next.version, next.name, next.checksum)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func splitStatements(script string) []string {
	var (
		statements  []string
		quoted      rune
		lineComment bool
		start       int
	)
	runes := []rune(script)
	for i := 0; i < len(runes); i++ {
		char := runes[i]
		if lineComment {
			if char == '\n' {
				lineComment = false
			}
			continue
		}
		if quoted != 0 {
			if char == quoted {
				if i+1 < len(runes) && runes[i+1] == quoted {
					i++
					continue
				}
				quoted = 0
			}
			continue
		}
		if char == '-' && i+1 < len(runes) && runes[i+1] == '-' {
			lineComment = true
			continue
		}
		if char == '\'' || char == '"' {
			quoted = char
			continue
		}
		if char == ';' {
			if statement := strings.TrimSpace(string(runes[start:i])); statement != "" {
				statements = append(statements, statement)
			}
			start = i + 1
		}
	}
	if tail := strings.TrimSpace(string(runes[start:])); tail != "" {
		statements = append(statements, tail)
	}
	return statements
}
