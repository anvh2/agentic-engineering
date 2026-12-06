# DuckDB telemetry store (DB-first slice)

This package is a **storage-only** implementation for the approved Execution
Tracer design. It is not wired to the Wails UI, JSON fixture, native harness
adapters, or the current SQLite issue runtime.

## Ownership and layout

- `app/db/migrations/duckdb/001_create_observability.sql` is the authoritative,
  forward-only DuckDB schema. It is intentionally NOT part of SQLite's
  `db.Migrations` embedded set.
- `002_execution_evidence.sql` adds agent, turn, knowledge access, acceptance and delivery evidence.
- `agents.go`, `knowledge.go` and `evidence.go` persist these observations within the same batch transaction.
- `app/db/observability.go` embeds only DuckDB migrations.
- `migrate.go` checks migration sequence and SHA-256 content checksums;
  `ApplyMigrations` is explicit, not invoked by app startup.
- `store.go` is the transaction boundary for a bounded append-only batch.
- `traces.go` writes traces, operation spans, events and model usage;
  `snapshots.go` writes context evidence and sanitized configuration/budget
  snapshots; `queries.go` reads span hierarchy and aggregate usage.
- `validate.go` applies basic size limits, privacy guardrails and replay
  fingerprints. Callers must independently redact sensitive values.

The constructor receives an already opened `*sql.DB`. `Open` registers the pinned DuckDB driver v2.20001.0, opens a dedicated file and limits the pool to one connection. Migrations remain explicit. Linux integration tests are configured; macOS Wails packaging and latest-head acceptance remain unverified.

## Proposed storage invariants

- DuckDB stores telemetry **observations**, not business state. SQLite
  remains authoritative for issue status, ownership, approval and budget
  enforcement. Cross-database references are stable public UIDs, not FKs.
- Every event/record has a public `uid` and a private BIGINT `id`. All
  in-DuckDB FKs reference private `id`. A stable `uid` plus a SHA-256 payload
  fingerprint makes identical replays no-ops and rejects conflicting replays.
- One `Batch` is committed atomically. Parent spans must be stored before
  children; usage events refer to MODEL/AGENT spans within the same trace.
- Cost is integer micro-USD, never a floating point sum. Missing provider
  pricing is NULL with `cost_kind='UNAVAILABLE'`; zero is a real measurement.
  Budget snapshots are **historical only**, not budget authority.
- Context events distinguish AVAILABLE, SELECTED, INJECTED, REUSED, READ and SKIPPED. Older RETRIEVED rows remain readable after migration 006.
  Estimated context tokens are not model usage. Callers must exclude raw prompts, transcripts, tool output, repository source code and credentials; key-based validation alone is not a redaction guarantee.
- No automatic schema updates on startup; take a safe backup and obtain
  exclusive DuckDB access before applying migrations to an existing file.
  An unknown later migration or altered historical checksum is an error.

## Remaining before integration

1. Verify macOS arm64/amd64 Wails CGO packaging with the pinned driver.
2. Execute migrations and store tests against actual DuckDB in a disposable
   file, including crash recovery, idempotent replay, concurrent reader/writer,
   nullable cost, and migration upgrade checks.
3. Define durable ingestion and trace finalization: runtime transitions and
   provenance must remain correct across restart/crash and partial batches.
4. Decide limits, backup policy, retention, configuration for connection pool,
   and telemetry data directory. Do not touch the owner's existing SQLite file.
5. Map the existing JSON UI read contract to this store without showing mock
   telemetry in production.

## Verification

Default Go tests cover the migration file inventory/parser and batch
validation/fingerprinting. They do **not** constitute DuckDB integration tests.
The integration cannot be called complete until native DuckDB tests run.
