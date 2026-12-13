//go:build duckdbintegration

package duckdb_test

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"testing"
	"time"

	schema "github.com/anvh2/agentic-engineering/app/db"
	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
	"github.com/anvh2/agentic-engineering/app/internal/store/duckdb"
	fixtures "github.com/anvh2/agentic-engineering/app/tests/fixtures/observability"
)

func TestMigrationUpgradeAndRecovery(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "upgrade.duckdb")
	db, err := duckdb.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	available, err := fs.ReadDir(schema.ObservabilityMigrations, "migrations/duckdb")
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
	if err := seedMigration(t, db, available[0]); err != nil {
		t.Fatal(err)
	}
	store, err := duckdb.New(db)
	if err != nil {
		t.Fatal(err)
	}
	batch := fixtures.Batch()
	if err := store.Ingest(ctx, batch); err != nil {
		t.Fatal(err)
	}

	// Force the real v002 migration to fail after its first DDL statements.
	if _, err := db.ExecContext(ctx, "CREATE TABLE trace_agents (id INTEGER)"); err != nil {
		t.Fatal(err)
	}
	if err := duckdb.ApplyMigrations(ctx, db); err == nil {
		t.Fatal("invalid migration unexpectedly succeeded")
	}
	var count int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM schema_migrations").Scan(&count); err != nil || count != 1 {
		t.Fatalf("failed migration changed ledger: %d, %v", count, err)
	}
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM duckdb_sequences() WHERE sequence_name = 'trace_agents_id_seq'").Scan(&count); err != nil || count != 0 {
		t.Fatalf("failed migration left partial DDL: %d, %v", count, err)
	}
	if _, err := db.ExecContext(ctx, "DROP TABLE trace_agents"); err != nil {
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
	upgraded, err := duckdb.New(reopened)
	if err != nil {
		t.Fatal(err)
	}
	spans, err := upgraded.ListSpans(ctx, batch.Trace.UID, 100)
	if err != nil || len(spans) != 1 || spans[0].Span.UID != batch.Spans[0].UID {
		t.Fatalf("upgrade lost existing span: %+v, %v", spans, err)
	}
	if err := upgraded.Ingest(ctx, fixtures.EvidenceBatch()); err != nil {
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

func TestLegacyUsageUpgrade(t *testing.T) {
	ctx := t.Context()
	db, err := duckdb.Open(ctx, filepath.Join(t.TempDir(), "legacy.duckdb"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	available, err := fs.ReadDir(schema.ObservabilityMigrations, "migrations/duckdb")
	if err != nil || len(available) < 3 {
		t.Fatalf("missing migrations: %v", err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE schema_migrations (
		version INTEGER PRIMARY KEY, name VARCHAR NOT NULL,
		checksum VARCHAR NOT NULL, applied_at TIMESTAMP NOT NULL DEFAULT current_timestamp
	)`); err != nil {
		t.Fatal(err)
	}
	for _, migration := range available[:2] {
		if err := seedMigration(t, db, migration); err != nil {
			t.Fatal(err)
		}
	}
	store, err := duckdb.New(db)
	if err != nil {
		t.Fatal(err)
	}
	batch := fixtures.Batch()
	if err := store.Ingest(ctx, batch); err != nil {
		t.Fatal(err)
	}
	usage := observability.SpanUsage{
		UID:        "legacy-usage",
		SpanUID:    "span-1",
		Provider:   "CLAUDE",
		Model:      "test",
		ObservedAt: batch.Trace.StartedAt,
		CostKind:   "UNAVAILABLE",
	}
	var traceID, spanID int64
	if err := db.QueryRowContext(ctx, "SELECT id FROM traces WHERE uid = ?", batch.Trace.UID).Scan(&traceID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "SELECT id FROM spans WHERE uid = ?", usage.SpanUID).Scan(&spanID); err != nil {
		t.Fatal(err)
	}
	// Reproduce the pre-v003 payload shape independently of the fallback.
	legacyPayload := struct {
		UID, SpanUID, Provider, Model                                                                          string
		ObservedAt                                                                                             time.Time
		UncachedInputTokens, CacheReadTokens, CacheCreationTokens, OutputTokens, ReasoningTokens, CostMicroUSD *int64
		CostKind                                                                                               observability.CostKind
	}{
		UID:        usage.UID,
		SpanUID:    usage.SpanUID,
		Provider:   usage.Provider,
		Model:      usage.Model,
		ObservedAt: usage.ObservedAt,
		CostKind:   usage.CostKind,
	}
	args := []any{traceID, spanID, usage.Provider, usage.Model, usage.ObservedAt.UTC(),
		nil, nil, nil, nil, nil, nil, usage.CostKind}
	encoded, err := json.Marshal(struct {
		Payload    any
		Parameters []any
	}{Payload: legacyPayload, Parameters: args})
	if err != nil {
		t.Fatal(err)
	}
	checksum := fmt.Sprintf("%x", sha256.Sum256(encoded))
	if _, err := db.ExecContext(ctx, `INSERT INTO usage_records
		(uid, payload_sha256, trace_id, span_id, provider, model, observed_at, cost_kind)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, usage.UID, checksum, traceID, spanID,
		usage.Provider, usage.Model, usage.ObservedAt, usage.CostKind); err != nil {
		t.Fatal(err)
	}
	if err := duckdb.ApplyMigrations(ctx, db); err != nil {
		t.Fatal(err)
	}
	batch.Usage = []observability.SpanUsage{usage}
	if err := store.Ingest(ctx, batch); err != nil {
		t.Fatalf("legacy usage replay failed: %v", err)
	}
	batch.Usage[0].ProviderRequestID = "changed-request"
	if err := store.Ingest(ctx, batch); !errors.Is(err, observability.ErrConflictingReplay) {
		t.Fatalf("expected changed legacy intent rejection, got %v", err)
	}
	summary, err := store.SummarizeUsage(ctx, batch.Trace.UID)
	if err != nil || summary.Records != 1 {
		t.Fatalf("legacy usage not preserved: %+v, %v", summary, err)
	}
}

// seedMigration installs a historical schema from the actual embedded SQL.
// It is test-only and deliberately independent of the production migration runner.
func seedMigration(t *testing.T, db *sql.DB, entry fs.DirEntry) error {
	t.Helper()
	body, err := schema.ObservabilityMigrations.ReadFile("migrations/duckdb/" + entry.Name())
	if err != nil {
		return err
	}
	var version int
	if _, err := fmt.Sscanf(entry.Name(), "%d_", &version); err != nil {
		return err
	}
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(t.Context(), string(body)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(t.Context(), "INSERT INTO schema_migrations (version, name, checksum) VALUES (?, ?, ?)", version, entry.Name(), fmt.Sprintf("%x", sha256.Sum256(body))); err != nil {
		return err
	}
	return tx.Commit()
}
