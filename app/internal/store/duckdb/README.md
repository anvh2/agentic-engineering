# DuckDB telemetry store

Status: **Current**, checked against `51554ae5` (2026-12-15). Overview and context: [database, section 2](../../../../docs/architecture/database.md#2-duckdb-observability).

This package stores execution telemetry (traces, spans, events, usage, context components, configuration and budget snapshots) in `<data dir>/observability.duckdb`. It holds observations only; SQLite stays authoritative for issues, ownership, approval and budget enforcement. The application starts without it if DuckDB cannot be opened.

## Files

- `storage.go`: `Open` / `OpenWithConfig` open an absolute `.duckdb` path with exactly one connection (driver `github.com/duckdb/duckdb-go/v2`, cgo).
- `migrate.go`: `ApplyMigrations` checks the sequence and SHA-256 checksum of the embedded migrations (`app/db/migrations/duckdb/*.sql`, embedded by `app/db/observability.go`). `OpenMigrated`, called at startup from `cmd/observability.go`, renames a file with an earlier schema aside as `observability.duckdb.legacy-<time>` and starts a new one.
- `store.go`: `Ingest` commits one `observability.Batch` in one transaction.
- `traces.go`, `snapshots.go`, `outcomes.go`: inserts, and the one-time outcome update of spans and traces.
- `read.go`, `queries.go`: reads for the Execution Tracer and recovery (`ListTraces`, `GetTrace`, `ListUnfinalized`, `FindAttempt`, usage summaries).
- `validate.go`: batch validation, size limits, attribute guardrails and replay fingerprints.

## Invariants

- References to SQLite rows (`project_id`, `issue_id`, `attempt_id`) are integers, never foreign keys.
- Each row has a `uid` and a `payload_sha256`: an identical replay is a no-op, a conflicting one is refused.
- A span's parent must already be stored, earlier in the batch or in an earlier one.
- Cost is integer micro-USD. `cost_kind` is `ESTIMATED`, `REPORTED` or `UNKNOWN`, and `UNKNOWN` exactly when the cost is NULL; zero is a real measurement. Budget snapshots are history, not budget authority.
- Outcome columns are updated in place once, so they must never be indexed (DuckDB rejects updating an indexed column of a referenced row).
- Callers must not pass raw prompts, transcripts, tool output, source code or credentials; the key-based checks in `validate.go` are a guardrail, not redaction.

## Tests

Default tests (`migrate_test.go`, `validate_test.go`) cover the migration inventory and batch validation without a database. Tests against real DuckDB run with `-tags duckdbintegration` in `app/tests/integration/duckdb` and `app/tests/execution`; see [testing](../../../../docs/engineering/testing.md).
