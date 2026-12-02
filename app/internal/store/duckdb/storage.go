package duckdb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	_ "github.com/duckdb/duckdb-go/v2"
)

// Open creates or opens a dedicated analytical database using a registered
// DuckDB driver. Migration remains an explicit caller-owned operation.
// The caller must close the returned connection.
func Open(ctx context.Context, path string) (*sql.DB, error) {
	if !filepath.IsAbs(path) || filepath.Ext(path) != ".duckdb" {
		return nil, errors.New("an absolute .duckdb database path is required")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create analytical data directory: %w", err)
	}
	info, err := os.Lstat(path)
	if err == nil && !info.Mode().IsRegular() {
		return nil, errors.New("analytical database must be a regular file")
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	database, err := sql.Open("duckdb", path)
	if err != nil {
		return nil, fmt.Errorf("open analytical database: %w", err)
	}
	// Serialize transactions until the ingestion concurrency contract is tested.
	database.SetMaxOpenConns(1)
	database.SetMaxIdleConns(1)
	if err := database.PingContext(ctx); err != nil {
		return nil, errors.Join(err, database.Close())
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return nil, errors.Join(err, database.Close())
	}
	return database, nil
}
