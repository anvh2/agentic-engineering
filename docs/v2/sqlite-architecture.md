# SQLite architecture and table inventory

Status: 2026-12-13, schema version 55; the tables added since (060 to 064) are listed under "Later tables". SQLite and DuckDB stay separate stores; this document covers SQLite. DuckDB (observability) work is deferred, and its findings are in section 7 for the record.

## Sources and method

- **Schema.** A clean database has exactly the 22 business tables below, plus `schema_migrations` and `sqlite_sequence` (`app/internal/store/sqlite/migrate_test.go`, for a clean install and for upgrades from versions 43 to 55).
- **Upgrade evidence.** Migration tests use synthetic databases in temporary directories. An upgrade was also run on a private copy of the owner's database; the owner's database itself was not touched.
- **Earlier measurements.** Sizes, row counts and the checks behind migrations 041 and 042 were taken on copies of the owner's database at versions 40 to 42. The full version-42 inventory is in git history.
- **No table count target.** The Owner's brief of 2026-12-13 (Product & Architecture Simplification) replaced the earlier rule of typed tables only: a type discriminator, a polymorphic reference, a bounded JSON column or a key-value row is accepted where it removes a table without hiding a query the application needs. The number follows from the entities.

## 1. Totals

| | `master` (version 42) | Version 55 |
|---|---:|---:|
| Business tables | 37 | **22** |
| Indexes: declared / total | 18 / 62 | **21 / 49** |
| Views / triggers | 0 / 0 | 0 / **4** |

The four triggers guard the one polymorphic reference of `conversations` (see section 2).

## 2. Relationships

```mermaid
erDiagram
    projects ||--o{ issues : "issues"
    projects ||--o{ project_repositories : "repositories"
    repositories ||--o{ project_repositories : "linked"
    issues ||--o| executions : "one execution per issue"
    issues ||--o| conversations : "ref_source ISSUE, ref_id = issue uid"
    agents ||--o| conversations : "ref_source AGENT, ref_id = agent uid"
    projects ||--o{ conversations : "optional scope"
    conversations ||--o{ messages : "mail, handoffs, reviews, chat"
    executions ||--|{ execution_attempts : "attempts"
    executions ||--o{ execution_participants : "assignee, reviewer, per generation"
    execution_participants ||--o{ execution_sessions : "native sessions"
    execution_sessions ||--o{ execution_turns : "turns"
    execution_attempts ||--o{ execution_turns : "turns"
    execution_turns ||--o{ execution_events : "native events"
    execution_turns ||--o| usage : "turn usage"
    messages ||--o| usage : "chat reply usage"
    execution_attempts ||--o| deliveries : "delivery"
    deliveries ||--o{ delivery_repositories : "one per changed repository"
    deliveries ||--o{ delivery_events : "history"
```

`projects`, `agents`, `roles`, `settings` and `knowledge` have no other table pointing at them by key: `roles.skill_exclusions`, `settings.value` and `knowledge.content` are JSON documents, and `delivery_repositories.operations` is a JSON column of its row.

- **Issue.** The requirements and the assignment (ADR-014).
- **Execution.** The lifecycle. Its checkpoint is the durable state of the issue workflow.
- **Generation.** `executions.generation` is the current objective; participants and messages carry the generation they belong to. A fresh start sets a new one, and the execution keeps the earlier ones in its checkpoint history. A generation is active while it is current and `accepted_at` is empty.
- **Conversations.** One `conversations` table and one `messages` table. `conversations(ref_source, ref_id, project_id)` is unique and `ref_source` is `ISSUE` (`ref_id` is the issue uid), `AGENT` (the agent uid) or `HARNESS` (`CLAUDE` or `CODEX`). A reference cannot be a foreign key, so four triggers keep it honest: the referenced issue or agent must exist, an issue or agent that owns a conversation cannot be deleted, and a message type must belong to its conversation (`MAIL`, `HANDOFF` and `REVIEW` in an issue, the others in chat). An issue has one conversation across attempts and generations. `messages.type` is `MAIL`, `HANDOFF`, `REVIEW`, `DIRECTOR`, `AGENT` or `SYSTEM`; a review verdict, summary and verification are columns of its `REVIEW` message, and per-recipient delivery state is a JSON list on the message that the participant cursor (`read_seq`) complements.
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
| Turn, usage | `execution_turns`, `usage` (one row per turn or per chat reply; `NULL` is unreported, never zero) | Checkpoint `view.runs` (display); DuckDB `usage_records` holds request-level telemetry and is not used for budget enforcement |
| Review verdict | the `REVIEW` message in `messages` | None |
| Delivery state | `deliveries`, `delivery_repositories` (with its operation ledger) | `delivery_events` is history |
| Settings | `settings` (`desktop`, `harness_paths`, `selected_project`) | None |

## 4. Table inventory

| Module | Tables | Notes |
|---|---|---|
| Project | `projects`, `repositories`, `project_repositories` | Integer key and public `uid` (DB-15); `repositories.canonical_id` is the external identifier |
| Team | `agents`, `roles` | Role names are unique ignoring case; the effort is a column of `agents`; `roles.skill_exclusions` is JSON by harness |
| Knowledge | `knowledge` | `type` is `DOCUMENT`, `DRAFT` or `SOURCE`; the one `SOURCE` row (`selected`) holds the engineering-knowledge location as JSON |
| Work | `issues`, `issue_comments`, `issue_activities` | |
| Collaboration | `conversations`, `messages` | Issue, agent and harness scopes through `ref_source`/`ref_id`; reviews and deliveries live on the message |
| Execution | `executions`, `execution_attempts`, `execution_events`, `execution_participants`, `execution_sessions`, `execution_turns` | |
| Delivery | `deliveries`, `delivery_repositories`, `delivery_events` | A delivery ends at the draft pull request. The operation ledger is a bounded JSON column of the repository delivery, written in the transaction that changes it |
| Observability | `usage` | One table for working and Direct Chat usage |
| Configuration | `settings` | `key`, JSON `value`; one typed Go struct per key |

The store is one Go package on purpose: saving an execution writes the execution, its attempt, the delivery activation, the issue conversation, the issue status and its history in one transaction ([ADR-018](decisions.md)). Ownership is by file.

### Migrations 043 to 056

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
| 052 | `desktop_settings`, `harness_settings` and the selected project become keys of one `settings` table |
| 053 | `role_skill_preferences` becomes `roles.skill_exclusions`; `global_knowledge` and `knowledge_source` become one `knowledge` table |
| 054 | `issue_conversations`, `chat_conversations`, `chat_messages`, `reviews`, `message_deliveries`, `chat_usage` and `usage_records` become `conversations`, `messages` and `usage`; four triggers guard the polymorphic reference |
| 055 | `delivery_gates` and `delivery_operations` become JSON columns of `delivery_repositories`; `delivery_groups` and `repository_deliveries` are renamed `deliveries` and `delivery_repositories` |
| 056 | Delivery ends at the draft pull request (Owner decision, 2026-12-13). The gates, stage, CI, approval, protection, merge and next-check columns and `projects.delivery_dependencies` are dropped. A repository that was `PR_OPEN`, `VERIFYING`, `READY_TO_MERGE` or `MERGING` becomes `COMPLETED`; one that waited on an upstream becomes `PENDING`; the `MERGE` operation leaves the ledger; a delivery that completes this way completes its group and moves its `IN_REVIEW` issue to `DONE`, with an activity row. A `DELIVERY_SIMPLIFIED` event records each remapped repository |

Migrations 052 to 056 each abort, inside the upgrade transaction, when a guard table finds that a row would be lost. The Owner's brief of 2026-12-13 approved these consolidations; the 32-table schema they replace was a result of the earlier typed-tables-only rule.

### Later tables

Added after the consolidation above, eight tables in all; a clean database has 28 business tables and the two of the section index at version 64.

| Migration | Change |
| --- | --- |
| 060 | `documents`, append-only `document_revisions`, `document_links` (ADR-022) |
| 062 | Append-only `evidence`; the `REPORT` document type |
| 063 | `objectives` and append-only `objective_events` (ADR-027). `issues` gets `objective_id`, `approval_id` and `depends_on`; `documents` is rebuilt with `objective_id` and without the orchestration and follow-up columns; `document_links` loses `depends_on`; `document_revisions` gets `impact` |
| 064 | `documents.supersedes_id`; the derived section index `memory_sections` and its FTS5 table `memory_text` (ADR-028) |

The section index holds nothing of its own. The transaction that changes a document or accepts an execution replaces its sections; `PRAGMA user_version` holds the index format, and a database with another format is indexed again when it opens.

`issues.objective_id` is kept in the issue's project by two triggers: SQLite can add the composite foreign key only by rebuilding `issues`, the table most others refer to. `documents` has the composite foreign key.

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
- **Text keys that stay (DB-15).** `roles.name`, `settings.key` and `knowledge(type, name)` are business keys. `repositories.canonical_id` is an external identifier. The identifiers of execution participants, sessions and turns and of messages are minted by the runtime and handed to native processes and MCP calls, so they stay opaque text.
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
