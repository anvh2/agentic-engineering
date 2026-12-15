//go:build duckdbintegration

package duckdb_test

import (
	"errors"
	"io/fs"
	"path/filepath"
	"testing"

	schema "github.com/anvh2/agentic-engineering/app/db"
	"github.com/anvh2/agentic-engineering/app/internal/store/duckdb"
	fixtures "github.com/anvh2/agentic-engineering/app/tests/fixtures/observability"
)

func TestFailedMigrationRollsBackAndRecovers(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "recovery.duckdb")
	db, err := duckdb.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	if _, err := db.ExecContext(ctx, "CREATE TABLE traces (id INTEGER)"); err != nil {
		t.Fatal(err)
	}
	if err := duckdb.ApplyMigrations(ctx, db); err == nil {
		t.Fatal("a migration that collides with an existing table unexpectedly succeeded")
	}
	var count int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM schema_migrations").Scan(&count); err != nil || count != 0 {
		t.Fatalf("failed migration changed ledger: %d, %v", count, err)
	}
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM duckdb_sequences() WHERE sequence_name = 'traces_id_seq'").Scan(&count); err != nil || count != 0 {
		t.Fatalf("failed migration left partial DDL: %d, %v", count, err)
	}
	if _, err := db.ExecContext(ctx, "DROP TABLE traces"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := duckdb.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	if err := duckdb.ApplyMigrations(ctx, reopened); err != nil {
		t.Fatal(err)
	}
	store, err := duckdb.New(reopened)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Ingest(ctx, fixtures.EvidenceBatch()); err != nil {
		t.Fatal(err)
	}
	fixtures.AssertEvidenceCounts(t, reopened)
	if err := duckdb.ApplyMigrations(ctx, reopened); err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.ExecContext(ctx, "UPDATE schema_migrations SET checksum = ? WHERE version = 1", "invalid"); err != nil {
		t.Fatal(err)
	}
	if err := duckdb.ApplyMigrations(ctx, reopened); !errors.Is(err, duckdb.ErrMigrationMismatch) {
		t.Fatalf("expected checksum mismatch, got %v", err)
	}
}

func TestRejectNewerMigrationSchema(t *testing.T) {
	ctx := t.Context()
	db, err := duckdb.Open(ctx, filepath.Join(t.TempDir(), "newer.duckdb"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := duckdb.ApplyMigrations(ctx, db); err != nil {
		t.Fatal(err)
	}
	available, err := fs.ReadDir(schema.ObservabilityMigrations, "migrations/duckdb")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx,
		"INSERT INTO schema_migrations (version, name, checksum) VALUES (?, ?, ?)",
		len(available)+1, "future.sql", "future"); err != nil {
		t.Fatal(err)
	}
	if err := duckdb.ApplyMigrations(ctx, db); !errors.Is(err, duckdb.ErrNewerSchema) {
		t.Fatalf("expected newer schema rejection, got %v", err)
	}
}

func TestLegacyStoreIsSetAsideAndStartsFresh(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	path := filepath.Join(dir, "legacy.duckdb")
	db, err := duckdb.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE schema_migrations (
		version INTEGER PRIMARY KEY, name VARCHAR NOT NULL,
		checksum VARCHAR NOT NULL, applied_at TIMESTAMP NOT NULL DEFAULT current_timestamp
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO schema_migrations (version, name, checksum) VALUES (1, '001_create_observability.sql', 'legacy')"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "CREATE TABLE usage_records (uid VARCHAR)"); err != nil {
		t.Fatal(err)
	}
	if err := duckdb.ApplyMigrations(ctx, db); !errors.Is(err, duckdb.ErrLegacySchema) {
		t.Fatalf("expected the earlier schema to be refused, got %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	fresh, setAside, err := duckdb.OpenMigrated(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = fresh.Close() })
	if !setAside {
		t.Fatal("the earlier store was not reported as set aside")
	}
	kept, err := filepath.Glob(path + ".legacy-*")
	if err != nil || len(kept) == 0 {
		t.Fatalf("the earlier store was not kept beside the new one: %v %v", kept, err)
	}
	store, err := duckdb.New(fresh)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Ingest(ctx, fixtures.EvidenceBatch()); err != nil {
		t.Fatal(err)
	}
	fixtures.AssertEvidenceCounts(t, fresh)
	var legacy int
	if err := fresh.QueryRowContext(ctx, "SELECT count(*) FROM information_schema.tables WHERE table_name = 'usage_records'").Scan(&legacy); err != nil || legacy != 0 {
		t.Fatalf("the fresh store still holds the earlier tables: %d %v", legacy, err)
	}
}
