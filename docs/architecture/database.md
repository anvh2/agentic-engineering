# Database

Status: **Current**, checked against the code at `51554ae5` (2026-12-15). Schema: `app/db/migrations/` (SQLite, latest version **57**) and `app/db/migrations/duckdb/001_telemetry.sql`. Models: `app/internal/models`. Stores: `app/internal/store/sqlite`, `app/internal/store/duckdb`.

Two stores with different jobs ([ADR-004](decisions.md#adr-004--sqlite-is-the-durable-coordination-authority)):

- **SQLite** (`collaboration.sqlite`) is the authority for all domain state, including usage and budget enforcement.
- **DuckDB** (`observability.duckdb`) is an analytical telemetry projection for the Tracer. It is never read for a domain decision.

## 1. SQLite

### Connection

`store/sqlite/storage.go`: WAL journal, `synchronous(FULL)`, `busy_timeout` 10 s, `journal_size_limit` 4 MiB, foreign keys on, 8 open and 2 idle connections by default (`AE_SQLITE_*` to override). The driver is `modernc.org/sqlite` (no cgo). GORM (`gorm.io/gorm` with `gorm.io/driver/sqlite`) only builds statements on the store's own connection or transaction (`store/sqlite/orm.go`).

### Tables (22)

Migration `057_target_models.sql` rebuilt every business table to the approved models. Every table has one `INTEGER` `id` and no public `uid`; times are `DATETIME`; typed documents are one JSON `metadata` column per table (checked with `json_valid`); money is integer micro-USD.

| Module | Tables | Notes |
|---|---|---|
| Project | `projects`, `repositories`, `project_repositories` | `projects.key` is the issue-key prefix and unique; `repositories.local_path` is unique; a repository can be linked to several projects; `projects.delivery_policy` is preselected at acceptance |
| Team | `agents`, `roles` | Agent `harness` is `CLAUDE` or `CODEX`, plus model and effort; role names are unique ignoring case |
| Knowledge | `knowledge` | Locally edited documents, `DRAFT` or `PUBLISHED`, unique by `(name, status)` |
| Configuration | `settings` | Singleton row (`id = 1`): selected project and typed desktop settings, harness paths and knowledge source |
| Work | `issues`, `issue_comments`, `issue_activities` | Issue key `<PROJECT KEY>-<n>`; nullable `assignee_id`, `reviewer_id`; `workspace_policy` `ISOLATED` or `CURRENT`; `commit_policy`; optimistic `version` |
| Execution | `executions`, `execution_attempts`, `execution_participants`, `execution_sessions`, `execution_turns`, `execution_events` | At most one active execution per issue (`uq_executions_issue_id_active`); one active session per participant; one running turn per session |
| Collaboration | `conversations`, `messages` | Conversation `type` `ISSUE`, `AGENT` or `HARNESS` with a text `ref_id`; one conversation per issue across all its executions. Message `type` `TEXT`, `HANDOFF` or `REVIEW`, `sender_type` `HUMAN`, `AGENT` or `SYSTEM`; a review's verdict is on its message; per-recipient delivery state is in the message metadata |
| Observability | `usage` | One row per turn, harness and model, or one per chat reply (exactly one of `turn_id`, `message_id`). Counters are `NULL` when not reported; `cost_kind` `ESTIMATED`, `REPORTED` or `UNKNOWN`, and `UNKNOWN` exactly when the cost is `NULL` |
| Delivery | `deliveries`, `delivery_repositories`, `delivery_events` | One delivery per accepted attempt; one row per repository with its operation ledger in metadata; `delivery_events` is history |

Plus `schema_migrations` (version, name, applied time, SHA-256 checksum). The schema declares **21 indexes** and **4 triggers**. The triggers guard the polymorphic conversation reference: a referenced issue or agent must exist, an issue or agent that owns a conversation cannot be deleted, and a message must match its conversation. Composite foreign keys tie `messages.attempt_id` to its execution and `messages.turn_id` to its attempt. Column comments in `057_target_models.sql` document every column with an example.

```mermaid
erDiagram
    projects ||--o{ issues : ""
    projects ||--o{ project_repositories : ""
    repositories ||--o{ project_repositories : ""
    issues ||--o{ executions : "many over time, one active"
    issues ||--o| conversations : "type ISSUE"
    agents ||--o{ conversations : "type AGENT"
    conversations ||--o{ messages : ""
    executions ||--|{ execution_attempts : ""
    executions ||--o{ execution_participants : "assignee, reviewer"
    execution_participants ||--o{ execution_sessions : ""
    execution_sessions ||--o{ execution_turns : ""
    execution_attempts ||--o{ execution_turns : ""
    execution_turns ||--o{ execution_events : ""
    execution_turns ||--o{ usage : ""
    messages ||--o| usage : "chat reply"
    execution_attempts ||--o| deliveries : ""
    deliveries ||--o{ delivery_repositories : ""
    deliveries ||--o{ delivery_events : ""
```

The SQLite store is one Go package on purpose: saving an execution writes the execution, its attempt, the delivery activation, the issue conversation and the issue status in one transaction (ADR-018, D6). Ownership inside the package is by file.

### Migrations and upgrades

Migrations are embedded SQL (`app/db/migrations.go`), applied in order by `store/sqlite/migrate.go` and `upgrade.go`. They are **forward-only and checksummed**: never edit a merged migration; fix a defect with a new one. There is no `AutoMigrate`.

On startup:

1. A database newer than the build is refused (`ErrNewerSchema`). Going back means restoring a backup.
2. The migration history must be contiguous and every recorded checksum must match.
3. If migrations are pending, the database must pass `integrity_check` and `foreign_key_check`; a snapshot `collaboration.sqlite.v<version>-*.bak` is written with `VACUUM INTO` and verified (it opens, passes its integrity check, and every table has the same row count).
4. All pending migrations run in **one transaction** with foreign keys off; foreign keys and the schema shape are checked before commit. If anything fails the database stays at its old version and the redundant backup is removed. If rows were removed by design, a `*.report.json` beside the backup counts them.
5. **Legacy reset.** Migration 057 discards the rows of every business table (the product has not shipped; Owner decision recorded in [the PR #207 baseline](../history/pr207/owner-baseline.md)) and counts them in the upgrade report; the verified backup keeps the old data. A database older than 57 whose history or upgrade fails is renamed aside (`collaboration.sqlite.legacy-v<N>-<time>`, with a report) and the application starts with an empty current schema. Nothing is deleted.

To restore a backup: quit the application, replace `collaboration.sqlite` with the `.bak` file, delete `collaboration.sqlite-wal` and `collaboration.sqlite-shm`. Anything recorded after the upgrade is lost.

A summary of what each earlier migration did is in [the v55 SQLite inventory](../history/sqlite-architecture-v55.md) (Historical).

### Persistence conventions

These apply to every module and to agents that change the store. They come from the Owner's decisions of 2026-12-13 ([ADR-018](decisions.md#adr-018--one-go-application-organised-by-owning-module) and [the PR #207 baseline](../history/pr207/owner-baseline.md)).

- **One canonical model per table** in `app/internal/models`, one file per module plus `enums.go`, named by the entity with no `Row`, `Record` or `Entity` suffix, and a `TableName()` method. No mirror structs or mappers that only copy fields.
- **Generated query sets.** Each model file carries `//go:generate go tool goqueryset -in <file>.go -out=autogenerated_<file>.go` and `// gen:qs` markers; the generator (`github.com/valencesec/go-queryset`) is pinned as a `go.mod` tool. Never edit `autogenerated_*.go` by hand; `go generate ./internal/models` from a clean state must reproduce them byte for byte.
- **Query sets for ordinary CRUD; raw SQL when it is clearer or cheaper:** joins, CTEs, aggregates, guarded or computed inserts and updates, in-place JSON edits. A JSON column or a polymorphic reference is not by itself a reason for raw SQL. A write that touches a typed JSON `metadata` column uses GORM's struct form (`Model(&row).Select(cols).Updates(&row)`), because the generated `Update` does not run the JSON serializer.
- **Projections live in `app/api/<module>`**; parameter objects only a service and its store share live beside the store interface that takes them.
- **Enums** are typed strings with `UPPER_SNAKE_CASE` values, constants named `<Type><Value>`; labels are made at the UI edge. **Nullability**: a pointer means "not reported"; never conflate it with zero. **Optimistic locking** counters are named `Version`.
- **Migrations are the schema**: uniqueness and checks are declared in SQL, not in GORM tags.

## 2. DuckDB (observability)

`cmd/observability.go` opens `<data dir>/observability.duckdb` at startup with `duckdb.OpenMigrated` (driver `github.com/duckdb/duckdb-go/v2` v2.20001.0, cgo, one connection). It applies the embedded DuckDB migrations; a file written by an earlier schema is renamed aside (`observability.duckdb.legacy-<time>`) and a new one is started. If DuckDB cannot be opened, the application runs with tracing reported as unavailable.

One migration, `001_telemetry.sql`, creates **7 tables**: `traces`, `spans`, `span_events`, `usage`, `context_components`, `configuration_snapshots`, `budget_snapshots`. Cross-database references (`project_id`, `issue_id`, `attempt_id`) are integers, never foreign keys. Each row has a `uid` and `payload_sha256`, so an identical replay is a no-op and a conflicting one is refused. Outcome columns (`status`, `ended_at`, `duration_ms`, `attributes` of spans; `status`, `ended_at` of traces) are updated once in place; **never index them**, because DuckDB rejects an update of an indexed column on a row other rows reference.

The writer is the tracing recorder (`service/observability/tracing`); the reader is the Tracer (`service/observability/tracer`, Wails `ExecutionTracer`). Optimization of DuckDB's memory footprint is deferred; the last measurements (2026-12-12, pre-merge) are in [the v55 inventory, section 7](../history/sqlite-architecture-v55.md#7-duckdb-deferred-recorded-only).

## 3. Files and retention

The data directory also holds native event evidence (`evidence/`), process records, backups and set-aside legacy files ([overview](overview.md#5-configuration-and-data)). Nothing prunes them today. A retention design exists and needs the Owner's approval before any implementation: [retention policy](../planned/retention-policy.md) (**Planned**). `VACUUM` is not run automatically.

## 4. Privacy

The repository is public. Never commit a real database, real repository paths or row counts from the Owner's data; test on synthetic fixtures or protected copies only.
