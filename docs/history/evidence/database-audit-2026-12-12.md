# Database architecture audit — 2026-12-12

> **Historical** (dated 2026-12-12). Kept as evidence; may not match `master`. Current docs: [map](../../README.md).

> Superseded by [sqlite-architecture.md](../sqlite-architecture-v55.md), which records what was changed. The owner kept SQLite and DuckDB separate, so recommendation 6 below (replace DuckDB) is declined. Counting note: the 41 tables at version 40 are 39 domain tables, `schema_migrations` and `sqlite_sequence`.

Read-only audit of the owner's migrated databases. No schema or data was changed. Measurements were taken on copies:

- **SQLite:** `.backup` of `collaboration.sqlite` at migration 040.
- **DuckDB:** a file copy of `observability.duckdb` and its WAL.

Row counts and sizes come from `dbstat` and DuckDB `pragma_storage_info`. Consumers come from the SQL statements in non-test Go code. Timings and memory come from a temporary Go test that called `sqlite.Open` and `duckdb.Open` plus `ApplyMigrations` on the copies; the test was then deleted.

## 1. Totals

| | SQLite `collaboration.sqlite` | DuckDB `observability.duckdb` |
|---|---|---|
| Tables | 41 (40 domain, plus `schema_migrations`) | 15 (14 domain, plus `schema_migrations`) |
| Indexes | 65: 18 declared, 47 automatic (PRIMARY KEY or UNIQUE) | 13 declared, plus primary-key and unique ART indexes |
| Views / triggers | 0 / 0 | 0 / 0 |
| File | 15.0 MiB, plus a 15.7 MiB WAL; 235 of 3,842 pages free | 47.2 MiB, plus a 0.8 MiB WAL; 78 of 189 blocks of 256 KiB free |
| Data alone | 15 MiB | **5.2 MiB** when all 14 tables are copied into a new file (no indexes) |
| Open on startup | 41 ms; +4 MiB RSS | 179 ms; **+148 MiB RSS** (21 → 169 MiB); 8 threads; `memory_limit` 12.7 GiB (the DuckDB default, 80% of RAM) |
| Snapshots kept | 13 `*.bak` files, 71.7 MiB, never pruned | none |

Other data on disk in the same directory:

- `evidence/`: 18 MiB, 615 files, the raw native stream of each turn.
- `adapters/`: 199 MiB, the installed ACP adapters. These are not database data, but they are the largest item in the directory.

## 2. Where the bytes are

Out of 15 MiB of SQLite data, 13.4 MiB sits in four tables:

| Table | Rows | Table + index size | What fills it |
|---|---:|---:|---|
| `executions` | 56 | 6.4 MiB | The checkpoint JSON: 6.2 MiB in total, 114 KiB on average, 838 KiB at most |
| `execution_events` | 7,560 | 3.2 MiB | Native events: `item.completed` 1.33 MiB (command output), `user` 0.64 MiB (tool results) |
| `sessions` | 122 | 1.8 MiB | `context_text` 1.65 MiB: the exact bootstrap of each session |
| `turns` | 198 | 0.9 MiB | `prompt` 0.55 MiB, `final_text` 0.08 MiB |

Where the checkpoint JSON goes:

| Key | Bytes | Duplicates |
|---|---:|---|
| `contextSnapshots` | 2.85 MiB | The bootstrap parts, which `sessions.context_text` holds as the exact injected text and DuckDB `context_components` holds as hashes and sizes |
| `view.commands` | 1.83 MiB (1,618 items) | The command output in `execution_events` and in the `evidence/` stream files |
| `view.activity` | 0.90 MiB (4,334 items) | Derived from `execution_events`; already rebuilt from `RecentExecutionEvents` on recovery |
| `view.runs` | 0.33 MiB (198 items) | `turns`, `execution_runs` and `usage_records` |
| `request`, `assignee`, `reviewer`, `projectSnapshot` | 0.20 MiB | Frozen inputs; these are the reason the checkpoint exists |
| Everything else | under 0.2 MiB | |

About 5.9 of the 6.2 MiB in checkpoints is a second copy of data stored in a table or a file.

## 3. The cost that matters: rewriting the checkpoint

A running turn rewrites the whole checkpoint every 5 seconds whenever it made progress (`defaultHeartbeat`). It does so with `synchronous(FULL)`, and also on every transition.

- **Version counters:** 4,515 checkpoint writes in total; one execution reached version 1,622.
- **Write volume:** the 56 checkpoints at their current size, multiplied by their version, give an upper bound of **1.75 GiB written**. The real figure is lower, because the checkpoints grew over time, but it is of that order. This is why the WAL (15.7 MiB) is larger than the database: `journal_size_limit` is not set, so the WAL never shrinks after a checkpoint.
- **Read cost is not the problem:** loading and decoding all 56 checkpoints takes 44 ms.
- **The lever is the write volume.** A checkpoint without the four duplicated keys would be about 6 KiB on average instead of 114 KiB. That cuts the bytes written per heartbeat by about 95%.

## 4. Unbounded history

| Data | Bound today | Growth |
|---|---|---|
| `execution_events` | none per execution; `maxActivity` 1,000 applies only to the view | Up to 413 events per run; grows with every turn |
| `evidence/` stream files | none | 615 files, 18 MiB |
| `*.bak` snapshots | none | One file of about 14 MiB per migrated version |
| DuckDB file | none; DuckDB does not give free blocks back | 47 MiB for 5.2 MiB of data |
| `sessions.context_text`, `turns.prompt` | per session or turn | Linear in the number of sessions and turns; this is the evidence and stays |
| Checkpoint `view.activity` and `view.commands` | 1,000 and 500 items per execution | Bounded, but rewritten on every heartbeat |

## 5. Indexes and queries

- **Not the bottleneck:** every table holds fewer than 8,000 rows. The heaviest joins (events with runs, turns with sessions and participants) run in under 1 ms, so no index is a measurable cost or saving at this scale.
- **Declared indexes:** all 18 back a lookup in the store code or a partial unique rule; none is unused.
- **Delivery tables:** `delivery_groups` and `repository_deliveries` carry four indexes each for 17 and 20 rows. They are harmless, and there is nothing to gain by dropping them.
- **DuckDB:** its 13 declared ART indexes are part of why its file is 9 times the size of its data.

## 6. Classification

Risk levels mean: **low**, a narrow change; **medium**, a migration or a reader to rewrite; **high**, it changes a contract or the evidence.

### SQLite: coordination and execution

| Table | Rows | Size | Production consumers | Class | Evidence and migration risk |
|---|---:|---:|---|---|---|
| `executions` | 56 | 6.4 MiB | `store/sqlite/executions.go`, `service/issues` | **OPTIMIZE** | Move `contextSnapshots`, `view.commands`, `view.activity` and `view.runs` out of the checkpoint and read them from their tables. Writes drop about 95%. **Risk: medium.** Old checkpoints still carry the keys, so the decoder must accept both formats, and the UI must read commands and activity from tables. History is kept. |
| `execution_events` | 7,560 | 3.2 MiB | `store/sqlite/events.go`, `coord_turns.go` | **OPTIMIZE** | Becomes the single source of commands and activity. Store a bounded output (as the view already does), with a reference to the full stream in `evidence/`. **Risk: medium**, because old rows stay as they are. |
| `sessions` | 122 | 1.8 MiB | `coord_turns.go`, `coord_objectives.go`, `coord_insights.go` | **KEEP** | The single source of the exact bootstrap (`context_text`, `context_digest`); the checkpoint copy is what goes. |
| `turns` | 198 | 0.9 MiB | `coord_turns.go`, `coord_insights.go` | **KEEP** | The evidence of each turn. |
| `execution_runs` | 198 | 136 KiB | `events.go`, `executions.go`, `coord_turns.go` | **KEEP** | Links attempts to turns. |
| `agent_run_snapshots` | 198 | 168 KiB | `coord_turns.go`, `desktop.go`, `team.go` | **MERGE** into `execution_runs` | One row per run; every run has exactly one. **Saving: one table and one index, under 20 KiB. Risk: low.** |
| `execution_attempts` | 96 | 24 KiB | `executions.go`, `delivery.go`, `events.go` | **KEEP** | |
| `objectives` | 67 | 132 KiB | `coord_objectives.go`, `coord_turns.go`, `coord_wakes.go` | **KEEP** | The authorization and collaboration scope (ADR-014). `wake_budget` and `wakes_used` become dead with the approved wake removal. Leave the columns: dropping a column that a CHECK names needs a table rebuild that FKs reference. **Risk of dropping: medium; benefit: none.** |
| `participants` | 134 | 76 KiB | MCP server, `coord_*` | **KEEP** | `notified_seq` becomes dead with the wake removal; leave it, as above. |
| `messages` | 219 | 424 KiB | MCP, chat, issues, conversations | **KEEP** | |
| `reviews` | 95 | 236 KiB | `coord_reviews.go`, issues | **KEEP** | |
| `turn_tokens` | 198 | 56 KiB | `coord_turns.go` (MCP authentication) | **KEEP** | Expired and revoked tokens could be pruned; the saving is too small to justify the change. |
| `usage_records` | 187 | 84 KiB | `coord_insights.go`, budget | **KEEP** | The authoritative usage record. The DuckDB copy is the duplicate. |
| `issue_conversations` | 56 | 8 KiB | `conversations.go`, `coord_messages.go` | **KEEP** | |
| `issue_conversation_objectives` | 67 | 12 KiB | **written only** (`executions.go:107`), never read | **REMOVE** | No query reads it; `executions.objective_id` and the checkpoint `history` give the same mapping. **Risk: low.** Keep the rows in a `.bak` or archive them in the migration. |
| `message_deliveries` | 17 | 8 KiB | `conversations.go` | **KEEP** | |
| `schema_migrations` | 40 | 12 KiB | migration and integrity code | **KEEP** | |

### SQLite: Working board, Team, Chat and Delivery

| Table | Rows | Class | Note |
|---|---:|---|---|
| `issues` | 71 | **KEEP** | The source of requirements and assignment (ADR-014) |
| `issue_activities` | 256 | **KEEP** | Board-level activity, distinct from execution activity |
| `issue_comments` | 30 | **KEEP** | |
| `projects` | 9 | **MERGE** with `working_projects` | `working_projects` holds one row per project and extends it. The saving is one table, which is negligible. **Risk: medium**: coordination code (`coord_objectives.go`) and Working code (`working_projects.go`) both use the table. Do not do this now. |
| `working_projects` | 9 | as above | |
| `project_repositories`, `repositories` | 12, 18 | **KEEP** | |
| `agents`, `roles`, `role_skill_preferences`, `knowledge_source` | 16, 4, 24, 1 | **KEEP** | Team registry |
| `global_knowledge`, `harness_settings` | 0, 0 | **KEEP** | Live features that this owner does not use |
| `desktop_settings`, `desktop_preferences` | 1, 1 | **KEEP** | |
| `desktop_imports` | 3 | **KEEP** | Write-only by design: it guards against a second one-time import (`ON CONFLICT DO NOTHING`) |
| `chat_conversations`, `chat_messages` | 9, 84 | **KEEP** | |
| `delivery_groups`, `repository_deliveries`, `delivery_operations`, `delivery_events` | 17, 20, 16, 67 | **KEEP** | |
| `delivery_gates` | 0 | **KEEP** | Live code path for dependency gates; empty because no delivery used gates |

### DuckDB

The only production consumer is the Execution Tracer page (`handler/desktop/tracer.go`, `service/tracer`). The writer is `service/tracing`, and recovery runs through `cmd/issues.go` (`Reconcile`).

| Table | Rows | Class | Evidence and migration risk |
|---|---:|---|---|
| `traces`, `spans`, `span_events`, `span_outcomes`, `trace_outcomes`, `trace_agents`, `agent_turns` | 94, 1,592, 5,527, 1,556, 75, 135, 188 | **KEEP** (if DuckDB stays) | The structure of the trace |
| `context_components` | 7,263 | **KEEP** | Hashes and sizes per bootstrap component; it records what was selected and injected, not the text |
| `knowledge_accesses`, `budget_snapshots`, `delivery_artifacts` | 42, 73, 66 | **KEEP** | |
| `usage_records` | 176 | **REMOVE** (duplicate) | A second copy of the SQLite `usage_records`. The tracer could read usage from SQLite. **Risk: medium**: the trace view changes. |
| `configuration_snapshots` | 94 | **REMOVE** (duplicate) | Duplicates `agent_run_snapshots` and `execution_runs.launch`. **Risk: medium.** |
| `acceptance_evidence` | 433 | **REMOVE the writer, KEEP the rows** | `tracing.Attempt.Acceptance` has had no caller since #188 removed criteria; the rows are history, still shown by the tracer. **Risk: low.** |

## 7. Recommendations, ranked by measured saving

1. **DuckDB resource limits (OPTIMIZE; low risk, no data change).** Set `memory_limit` (for example 256 MiB) and `threads` (1 or 2) when opening. DuckDB currently adds 148 MiB of RSS and up to 8 threads to the app for 5.2 MiB of data. The saving should be measured after the change; it was not measured here.
2. **Slim checkpoint (OPTIMIZE `executions`; medium risk).** About 95% fewer bytes written per heartbeat; the 1.75 GiB order of write volume and the WAL growth fall with it. Existing checkpoints stay readable. Combine this with `PRAGMA journal_size_limit` (for example 4 MiB), so the WAL shrinks back after a checkpoint.
3. **Retention (OPTIMIZE; low risk, but it deletes old data).** Keep the last N (for example 3) `*.bak` files: saves 50 to 60 MiB now. Compact the DuckDB file: about 40 MiB. Both need the owner's approval, because they remove local runtime evidence.
4. **Remove `issue_conversation_objectives` and the DuckDB acceptance writer (low risk).** A small saving, but both are dead paths.
5. **Merge `agent_run_snapshots` into `execution_runs` (low risk).** Fewer tables, with a negligible byte saving.
6. **A decision for the owner: replace DuckDB with SQLite tables.** The trace has 17,000 rows. SQLite serves the same reads in well under 1 ms, and DuckDB costs 148 MiB of RSS, 179 ms at startup, 47 MiB on disk, a cgo dependency and a separate CI job. This is the largest saving available, but it rewrites the tracer store and its tests. It is out of scope for the current freeze unless approved.

Not recommended: dropping indexes, dropping the dead wake columns, or merging `projects` with `working_projects`. None of these saves a measurable resource.

## 8. Limits of this audit

- The app's live RSS was not measured: the owner's `wails dev` and app had stopped during the audit. The memory figures come from a test process that opened the same files.
- The write volume in section 3 is an upper bound derived from version counters, not a measured I/O trace.
- The savings in section 7 are estimates from the measured sizes, except the DuckDB compaction (measured at 5.2 MiB) and the checkpoint byte split (measured per key).
