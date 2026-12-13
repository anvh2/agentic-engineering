# SQLite architecture and table inventory

Status: 2026-12-13, schema version 51. SQLite and DuckDB stay separate stores; this document covers SQLite. DuckDB (observability) work is deferred, and its findings are in section 7 for the record.

## Sources and method

- **Schema.** A clean database has exactly the 32 business tables below, plus `schema_migrations` and `sqlite_sequence` (`app/internal/store/sqlite/migrate_test.go`, for a clean install and for upgrades from versions 43 to 50).
- **Upgrade evidence.** Migration tests use synthetic databases in temporary directories. An upgrade was also run on a private copy of the owner's database; the owner's database itself was not touched.
- **Earlier measurements.** Sizes, row counts and the checks behind migrations 041 and 042 were taken on copies of the owner's database at versions 40 to 42. The full version-42 inventory is in git history.
- **No table count target.** Tables were merged only where two tables described one business entity, and were split again where a merge had joined different entities (see "Entities that stay separate"). The number follows from the entities.

## 1. Totals

| | `master` (version 42) | Version 51 |
|---|---:|---:|
| Business tables | 37 | **32** |
| Indexes: declared / total | 18 / 62 | **21 / 59** |
| Views / triggers | 0 / 0 | 0 / 0 |

Migration 043 adds `chat_usage`, so the work started from 38 tables.

## 2. Relationships

```mermaid
erDiagram
    projects ||--o{ issues : "issues"
    projects ||--o{ project_repositories : "repositories"
    repositories ||--o{ project_repositories : "linked"
    issues ||--o| executions : "one execution per issue"
    issues ||--o| issue_conversations : "issue conversation"
    issue_conversations ||--o{ messages : "mail, handoffs, review notices"
    messages ||--o| reviews : "a REVIEW notice has its verdict"
    executions ||--|{ execution_attempts : "attempts"
    executions ||--o{ execution_participants : "assignee, reviewer, per generation"
    execution_participants ||--o{ execution_sessions : "native sessions"
    execution_sessions ||--o{ execution_turns : "turns"
    execution_attempts ||--o{ execution_turns : "turns"
    execution_turns ||--o{ execution_events : "native events"
    execution_turns ||--o{ usage_records : "usage"
    execution_attempts ||--o| delivery_groups : "delivery"
    delivery_groups ||--o{ repository_deliveries : "one per changed repository"
    repository_deliveries ||--o{ delivery_gates : "dependency gates"
    repository_deliveries ||--o{ delivery_operations : "idempotent operations"
    delivery_groups ||--o{ delivery_events : "history"
    agents ||--o{ chat_conversations : "direct chat"
    chat_conversations ||--o{ chat_messages : "transcript"
    chat_messages ||--o| chat_usage : "reply usage"
```

- **Issue.** The requirements and the assignment (ADR-014).
- **Execution.** The lifecycle. Its checkpoint is the durable state of the issue workflow.
- **Generation.** `executions.generation` is the current objective; participants and messages carry the generation they belong to. A fresh start sets a new one, and the execution keeps the earlier ones in its checkpoint history. A generation is active while it is current and `accepted_at` is empty.
- **Conversations.** An issue has one conversation across attempts and generations; Director chat has one per agent or harness and project, in its own tables.
- **Turn.** One native run: prompt, state, final text, the attempt it belongs to and its immutable launch metadata. Its MCP credential is held in memory and is not stored.
- **Agent.** The Team agent is in `agents`, with its reasoning effort as a column. Its profile at launch is copied into `execution_participants`, so later edits never change the attribution of a past run.

## 3. One authoritative source per field

| Data | Authoritative | Copies and their role |
|---|---|---|
| Requirements, assignment | `issues.record` | Frozen request in the checkpoint: the input of the attempt, by design. Some columns of `issues` repeat fields of the record. |
| Lifecycle | `executions.phase`, `execution_attempts.status` | Issue status, written in the same transaction |
| Acceptance | `executions.accepted_at` | None |
| Commands and native activity | `execution_events` | Checkpoint `view.commands` and `view.activity`: a bounded display cache, rebuilt from the events on recovery |
| Exact bootstrap of a session | `execution_sessions.context_text` | None |
| Inputs of the bootstrap | `executions.context_snapshots` | None |
| Turn, usage | `execution_turns`, `usage_records` | Checkpoint `view.runs` (display); DuckDB `usage_records` (deferred) |
| Review verdict | `reviews`, linked to its `REVIEW` notice in `messages` | None |
| Delivery state | `delivery_groups`, `repository_deliveries`, `delivery_gates`, `delivery_operations` | `delivery_events` is history |

## 4. Table inventory

| Module | Tables | Notes |
|---|---|---|
| Project | `projects`, `repositories`, `project_repositories` | Integer key and public `uid` (DB-15); `repositories.canonical_id` is the external identifier |
| Team | `agents`, `roles`, `role_skill_preferences` | Role names are unique ignoring case; the effort is a column of `agents` |
| Knowledge | `global_knowledge`, `knowledge_source` | Entries are keyed by their kind and name in the pack |
| Work | `issues`, `issue_comments`, `issue_activities` | |
| Collaboration | `issue_conversations`, `messages`, `message_deliveries`, `reviews`, `chat_conversations`, `chat_messages`, `chat_usage` | Issue mail and Director chat are different entities with different columns |
| Execution | `executions`, `execution_attempts`, `execution_events`, `execution_participants`, `execution_sessions`, `execution_turns` | |
| Delivery | `delivery_groups`, `repository_deliveries`, `delivery_gates`, `delivery_operations`, `delivery_events` | One typed table per entity; no discriminator column |
| Observability | `usage_records` | |
| Configuration | `desktop_settings`, `harness_settings` | Typed columns, one row |

The store is one Go package on purpose: saving an execution writes the execution, its attempt, the delivery activation, the issue conversation, the issue status and its history in one transaction ([ADR-018](decisions.md)). Ownership is by file.

### Migrations 043 to 051

| Migration | Change |
|---|---|
| 043 | Adds `chat_usage` (#199) |
| 044 | The settings tables become typed `desktop_settings` columns; the browser import ledger is retired |
| 045 | `working_projects` into `projects` |
| 046 | `execution_runs` into `execution_turns`; events keyed by turn; `turn_tokens` dropped; participants, sessions and turns renamed |
| 047 | `objectives` into `executions` (generation); issue messages keep the issue conversation; reviews keep their own table; history from before executions removed and counted |
| 048 | Role names that differ only in case merged without losing references, configuration or instructions; unique ignoring case |
| 049 | The harness is `CLAUDE` or `CODEX` in every table and in the profile copies kept in checkpoints |
| 050 | `projects` and `repositories` get an integer key and a `uid`; the old text key becomes the uid |
| 051 | `agents.effort` replaces the profile copy in `agents.configuration` |

Delivery stays in four typed tables plus `delivery_events`, and `desktop_settings`/`harness_settings` stay typed: an earlier iteration of this branch merged them into discriminator or key-value tables and was reverted.

### Upgrade safety

`upgrade.go` runs every pending migration in one transaction, so an upgrade is complete or has not happened:

1. The existing database must pass `integrity_check` and `foreign_key_check`. A row that references a missing one stops the upgrade, because a migration that joins it would drop it.
2. A snapshot is written beside the database (`<name>.v<version>-*.bak`) and verified: it opens, passes its integrity check and holds as many rows in every table.
3. The pending migrations run with foreign keys off; foreign keys and the schema shape are checked before the commit.
4. If anything fails, or the process dies, the database is still at the old version and the older build can open it.

**What the upgrade removes.** History from before the database had executions (migration 008) has no execution to belong to. Migration 047 removes a generation only when all of this holds: no execution names it, it was created before migration 008 was applied, and none of its messages belongs to an issue or an attempt. It also removes the copy of a Director message that a fresh start replayed, when the same issue already holds it. The counts, with the token and cost totals of the removed usage, are written to `<name>.v<version>-*.report.json` beside the backup.

**What stops the upgrade.** Any other generation no execution owns (even an empty one), a generation two executions claim, a review without its message, or a row that references a missing one.

**Restoring.** Quit the application, replace `collaboration.sqlite` with the `.bak` file and delete `collaboration.sqlite-wal` and `collaboration.sqlite-shm`. What was recorded after the upgrade is lost.

Migrations are forward-only and checksummed, and a build refuses a newer schema. `migrate_test.go`, `generations_test.go` and `upgrade_test.go` cover the refusals, the removal and its report, a failed step, and a process killed before the commit.

## 5. `agent_run_snapshots`: merged (migration 042)

The owner approved the merge on 2026-12-12 on condition of field-level equivalence, immutability of the attribution and refusal instead of loss. All three were checked on a copy of the owner's database at version 40: 198 of 198 rows matched, and migration 042 refuses to change any attribution. A participant must name an existing Team agent, so no run can be attributed to a deleted one. The full comparison is in git history of this file.

## 6. Not changed, with reasons

- **The bounded view in the checkpoint.** `view.commands` and `view.activity` stay. They are bounded, recovery rebuilds them from events, and lifecycle activity exists only there.
- **Issue fields stored twice.** `issues.record` repeats columns of `issues`. Removing the duplication changes the board contract and is not part of the consolidation.
- **Text keys that stay (DB-15).** `roles.name`, `harness_settings.harness`, `global_knowledge(kind, name)` and `role_skill_preferences` are business keys. `repositories.canonical_id` is an external identifier. The identifiers of execution participants, sessions and turns, reviews and messages are minted by the runtime and handed to native processes and MCP calls, so they stay opaque text.
- **JSON that stays.** `executions.checkpoint` and `context_snapshots` are document snapshots. `projects.profile`, `tools`, `environments`, `sources` and `knowledge` are free-form project configuration. `agents.languages`, `assigned` and `assigned_groups` list identifiers of the engineering-knowledge manifest, which are not rows here. `projects.delivery_dependencies` is a configuration value replaced whole when the project is saved and names repositories by uid; it is the one candidate for a table if dependencies ever need to be queried across projects.
- **Text that is not an enum.** `agents.model` ("Default" or a native model identifier), `agents.effort` and `execution_events.kind` are the harness's own vocabulary, and ACP tool and observation kinds are protocol values. `issue_activities.actor` is a display label recorded at the time of the event, and the execution checkpoint's activity kinds are a display journal that no code branches on (DB-20).
- **Retention.** Retention of `execution_events`, evidence stream files and backups is unchanged: it would delete history and needs the owner's approval ([retention policy](retention-policy.md)).
- **VACUUM.** Not run automatically. Freed pages are reused, and a VACUUM rewrites the whole file.

## 7. DuckDB (deferred, recorded only)

Measured on a copy of `observability.duckdb`, 2026-12-12:

- **File and data.** A 47 MiB file holding 5.2 MiB of data.
- **Opening.** Adds 148 MiB of RSS and takes 179 ms.
- **Defaults.** 8 threads, and a `memory_limit` of 12.7 GiB.
- **Duplicates.** `usage_records` and `configuration_snapshots` duplicate SQLite data.

These are inputs for the deferred DuckDB optimization; no change is proposed here.
