//go:build duckdbintegration

package duckdb

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestMigrationUpgradeAndRecovery(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "upgrade.duckdb")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	available, err := migrations()
	if err != nil || len(available) < 2 {
		t.Fatalf("expected two migrations: %v", err)
	}
	_, err = db.ExecContext(ctx, `CREATE TABLE schema_migrations (
		version INTEGER PRIMARY KEY,
		name VARCHAR NOT NULL,
		checksum VARCHAR NOT NULL,
		applied_at TIMESTAMP NOT NULL DEFAULT current_timestamp
	)`)
	if err != nil {
		t.Fatal(err)
	}
	if err := applyOne(ctx, db, available[0]); err != nil {
		t.Fatal(err)
	}
	store, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	batch := testBatch()
	if err := store.Ingest(ctx, batch); err != nil {
		t.Fatal(err)
	}

	broken := available[1]
	broken.body = "CREATE TABLE recovery_probe (id INTEGER); INSERT INTO missing_table VALUES (1);"
	if err := applyOne(ctx, db, broken); err == nil {
		t.Fatal("invalid migration unexpectedly succeeded")
	}
	var count int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM schema_migrations").Scan(&count); err != nil || count != 1 {
		t.Fatalf("failed migration changed ledger: %d, %v", count, err)
	}
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM information_schema.tables WHERE table_name = 'recovery_probe'").Scan(&count); err != nil || count != 0 {
		t.Fatalf("failed migration left partial DDL: %d, %v", count, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	if err := ApplyMigrations(ctx, reopened); err != nil {
		t.Fatal(err)
	}
	upgraded, err := New(reopened)
	if err != nil {
		t.Fatal(err)
	}
	spans, err := upgraded.ListSpans(ctx, batch.Trace.UID, 100)
	if err != nil || len(spans) != 1 || spans[0].Span.UID != batch.Spans[0].UID {
		t.Fatalf("upgrade lost existing span: %+v, %v", spans, err)
	}
	if err := upgraded.Ingest(ctx, evidenceBatch()); err != nil {
		t.Fatal(err)
	}
	assertEvidenceCounts(t, reopened)
	if err := ApplyMigrations(ctx, reopened); err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.ExecContext(ctx, "UPDATE schema_migrations SET checksum = ? WHERE version = 1", "invalid"); err != nil {
		t.Fatal(err)
	}
	if err := ApplyMigrations(ctx, reopened); !errors.Is(err, ErrMigrationMismatch) {
		t.Fatalf("expected checksum mismatch, got %v", err)
	}
}

func TestRejectNewerMigrationSchema(t *testing.T) {
	ctx := t.Context()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "newer.duckdb"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := ApplyMigrations(ctx, db); err != nil {
		t.Fatal(err)
	}
	available, err := migrations()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx,
		"INSERT INTO schema_migrations (version, name, checksum) VALUES (?, ?, ?)",
		len(available)+1, "future.sql", "future"); err != nil {
		t.Fatal(err)
	}
	if err := ApplyMigrations(ctx, db); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("expected newer schema rejection, got %v", err)
	}
}
