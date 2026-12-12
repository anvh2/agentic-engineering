# SQLite architecture and table inventory

Status: 2026-12-13, schema version 50. SQLite and DuckDB stay separate stores; this document covers SQLite. DuckDB (observability) work is deferred, and its findings are in section 7 for the record.

## Sources and method

- **Schema.** A clean database has exactly the 22 business tables below, plus `schema_migrations` and `sqlite_sequence` (`table_inventory_test.go`, for a clean install and an upgrade from version 43).
- **Consumers.** The writers and readers are the SQL statements in non-test Go code under `app/internal/store/sqlite/`.
- **Upgrade evidence.** Migration tests use synthetic databases in temporary directories. No migration was run against the owner's database.
- **Earlier measurements.** Sizes, row counts and the checks behind migrations 041 and 042 were taken on copies of the owner's database at versions 40 to 42. The full version-42 inventory is in git history.

## 1. Totals

| | `master` (version 42) | Version 50 |
|---|---:|---:|
| Business tables | 37 | **22** |
| Indexes: declared / total | 18 / 62 | **22 / 47** |
| Views / triggers | 0 / 0 | 0 / 0 |

Migration 043 adds `chat_usage`, so the consolidation started from 38 tables.

## 2. Relationships

```mermaid
erDiagram
    projects ||--o{ issues : "issues"
    projects ||--o{ project_repositories : "repositories"
    issues ||--o| executions : "one execution per issue"
    issues ||--o| conversations : "issue conversation"
    executions ||--|{ execution_attempts : "attempts"
    executions ||--o{ execution_participants : "assignee, reviewer, per generation"
    execution_participants ||--o{ execution_sessions : "native sessions"
    execution_sessions ||--o{ execution_turns : "turns"
    execution_attempts ||--o{ execution_turns : "turns"
    execution_turns ||--o{ execution_events : "native events"
    execution_turns ||--o{ usage : "usage"
    conversations ||--o{ messages : "mail, handoffs, reviews, chat"
    messages ||--o| usage : "chat reply usage"
    execution_attempts ||--o| deliveries : "delivery group"
    deliveries ||--o{ deliveries : "repository deliveries"
    deliveries ||--o{ delivery_events : "history"
    agents ||--o{ conversations : "direct chat"
```

- **Issue.** The requirements and the assignment (ADR-014).
- **Execution.** The lifecycle. Its checkpoint is the durable state of the issue workflow.
- **Generation.** `executions.generation` is the current objective; participants and messages carry the generation they belong to. A fresh start sets a new one, and the execution keeps the earlier ones in its checkpoint history. A generation is active while it is current and `accepted_at` is empty.
- **Conversation.** One per issue, across attempts and generations. Direct chat has one per agent or harness and project.
- **Turn.** One native run: prompt, state, final text, the attempt it belongs to and its immutable launch metadata. Its MCP credential is held in memory and is not stored.
- **Agent configuration.** The Team agent is in `agents`. Its profile at launch is copied into `execution_participants`, so later edits never change the attribution of a past run.

## 3. One authoritative source per field

| Data | Authoritative | Copies and their role |
|---|---|---|
| Requirements, assignment | `issues.record` | Frozen request in the checkpoint: the input of the attempt, by design. Some columns of `issues` repeat fields of the record. |
| Lifecycle | `executions.phase`, `execution_attempts.status` | Issue status, written in the same transaction |
| Acceptance | `executions.accepted_at` | None |
| Commands and native activity | `execution_events` | Checkpoint `view.commands` and `view.activity`: a bounded display cache, rebuilt from the events on recovery |
| Exact bootstrap of a session | `execution_sessions.context_text` | None |
| Inputs of the bootstrap | `executions.context_snapshots` | None |
| Turn, usage | `execution_turns`, `usage` | Checkpoint `view.runs` (display); DuckDB `usage_records` (deferred) |
| Review verdict | `messages` of kind `REVIEW` | None |
| Delivery state | `deliveries` | `delivery_events` is history |

## 4. Table inventory

| Module | Table | Written by | Read by |
|---|---|---|---|
| Project | `projects`, `repositories`, `project_repositories` | `projects.go` | `projects.go`, `issues.go` |
| Team | `agents` | `team.go` | `team.go`, `roles.go`, `issues.go`, `chat.go`, `generations.go` |
| Team | `roles` (skill exclusions as JSON) | `roles.go`, `role_skill_exclusions.go` | the same |
| Knowledge | `knowledge` | `knowledge.go` | `knowledge.go` |
| Work | `issues` | `issues.go`, `executions.go` | `issues.go`, `executions.go`, `delivery.go`, `messages.go`, `conversations.go`, `generations.go`, `team.go` |
| Work | `issue_comments`, `issue_activities` | `issues.go` | `issues.go` |
| Collaboration | `conversations` | `executions.go`, `chat.go` | `conversations.go`, `messages.go`, `chat.go`, `team.go` |
| Collaboration | `messages` | `messages.go`, `chat.go` | `messages.go`, `reviews.go`, `conversations.go`, `chat.go`, `integrity.go` |
| Collaboration | `message_deliveries` | `conversations.go` | `conversations.go` |
| Execution | `executions` | `executions.go`, `generations.go` | `executions.go`, `events.go`, `turns.go`, `messages.go`, `generations.go`, `delivery.go`, `team.go` |
| Execution | `execution_attempts` | `executions.go` | `executions.go`, `events.go`, `messages.go`, `conversations.go`, `delivery.go` |
| Execution | `execution_events` | `events.go` | `events.go`, `turns.go` |
| Execution | `execution_participants` | `generations.go`, `messages.go` (read cursor) | `participants.go`, `turns.go`, `messages.go`, `reviews.go`, `usage.go` |
| Execution | `execution_sessions` | `turns.go`, `generations.go` | `turns.go`, `generations.go`, `usage.go`, `team.go` |
| Execution | `execution_turns` | `turns.go`, `executions.go` | `turns.go`, `executions.go`, `events.go`, `messages.go`, `generations.go`, `usage.go` |
| Delivery | `deliveries`, `delivery_events` | `delivery.go` | `delivery.go` |
| Observability | `usage` | `usage.go`, `chat.go` | the same |
| Configuration | `settings` (closed key set) | `settings.go` | `settings.go` |

The package is one Go package on purpose: saving an execution writes the execution, its attempt, the delivery activation, the issue conversation, the issue status and its history in one transaction ([ADR-018](decisions.md)).

### Migrations 043 to 050

| Migration | Change |
|---|---|
| 043 | Adds `chat_usage` (#199) |
| 044 | `settings` replaces `desktop_settings`, `desktop_preferences`, `harness_settings`; `desktop_imports` is retired |
| 045 | `working_projects` into `projects` |
| 046 | `role_skill_preferences` into `roles.skill_exclusions` |
| 047 | `global_knowledge` and `knowledge_source` into `knowledge` |
| 048 | `execution_runs` into `execution_turns`; events keyed by turn; `turn_tokens` dropped; participants, sessions and turns renamed |
| 049 | `objectives` into `executions`; one `conversations` and one `messages` table; `usage` replaces `usage_records` and `chat_usage`; `reviews` into `messages` |
| 050 | `delivery_groups`, `repository_deliveries`, `delivery_gates`, `delivery_operations` into `deliveries` |

Upgrade safety:

- Migrations are forward-only and checksummed, a backup is taken before the pending ones, and a build refuses a newer schema.
- Migration 049 refuses, and rolls back, when a generation that ran turns has no execution or a review has no message. A generation with no owner and no turn, left by a start that stopped before it was recorded, is dropped.
- `consolidation_paths_test.go` upgrades a version-37 database with its history and checks both refusals. The other `consolidation_*_test.go` files check field-level results from version 43.

## 5. `agent_run_snapshots`: merged (migration 042)

The owner approved the merge on 2026-12-12 on condition of field-level equivalence, immutability of the attribution and refusal instead of loss. All three were checked on a copy of the owner's database at version 40: 198 of 198 rows matched, and migration 042 refuses to change any attribution. A participant must name an existing Team agent, so no run can be attributed to a deleted one. The full comparison is in git history of this file.

## 6. Not changed, with reasons

- **The bounded view in the checkpoint.** `view.commands` and `view.activity` stay. They are bounded, recovery rebuilds them from events, and lifecycle activity exists only there.
- **Issue fields stored twice.** `issues.record` repeats columns of `issues`. Removing the duplication changes the board contract and is not part of the consolidation.
- **Retention.** Retention of `execution_events`, evidence stream files and backups is unchanged: it would delete history and needs the owner's approval ([retention policy](retention-policy.md)).
- **VACUUM.** Not run automatically. Freed pages are reused, and a VACUUM rewrites the whole file.

## 7. DuckDB (deferred, recorded only)

Measured on a copy of `observability.duckdb`, 2026-12-12:

- **File and data.** A 47 MiB file holding 5.2 MiB of data.
- **Opening.** Adds 148 MiB of RSS and takes 179 ms.
- **Defaults.** 8 threads, and a `memory_limit` of 12.7 GiB.
- **Duplicates.** `usage_records` and `configuration_snapshots` duplicate SQLite data.

These are inputs for the deferred DuckDB optimization; no change is proposed here.
