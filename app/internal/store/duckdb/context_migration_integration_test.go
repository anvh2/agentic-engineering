//go:build duckdbintegration

package duckdb

import (
	"path/filepath"
	"testing"
)

func TestContextActionMigrationPreservesExistingRows(t *testing.T) {
	ctx := t.Context()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "old.duckdb"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.ExecContext(ctx, `CREATE TABLE schema_migrations (
		version INTEGER PRIMARY KEY, name VARCHAR NOT NULL, checksum VARCHAR NOT NULL,
		applied_at TIMESTAMP NOT NULL DEFAULT current_timestamp)`); err != nil {
		t.Fatal(err)
	}
	list, err := migrations()
	if err != nil {
		t.Fatal(err)
	}
	for _, migration := range list[:5] {
		if err := applyOne(ctx, db, migration); err != nil {
			t.Fatalf("old migration %d: %v", migration.version, err)
		}
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO traces
		(uid,payload_sha256,trace_id,project_uid,issue_uid,execution_uid,attempt,name,status,started_at)
		VALUES ('old-trace',repeat('0',64),'0123456789abcdef0123456789abcdef','p','i','e',1,'old','RUNNING',current_timestamp)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO context_components
		(uid,payload_sha256,trace_id,component_key,kind,action,occurred_at,source)
		VALUES ('old-context',repeat('0',64),1,'doc','KNOWLEDGE','RETRIEVED',current_timestamp,'AE_RUNTIME')`); err != nil {
		t.Fatal(err)
	}
	if err := ApplyMigrations(ctx, db); err != nil {
		t.Fatal(err)
	}
	var legacy, precise string
	if err := db.QueryRowContext(ctx, `SELECT action, COALESCE(action_v2, action) FROM context_components WHERE uid = 'old-context'`).Scan(&legacy, &precise); err != nil {
		t.Fatal(err)
	}
	if legacy != "RETRIEVED" || precise != "RETRIEVED" {
		t.Fatalf("old context changed on migration: %q %q", legacy, precise)
	}
}
