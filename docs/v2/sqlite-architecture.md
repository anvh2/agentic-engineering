# SQLite architecture and table inventory

Status: 2026-12-12, schema version 42. SQLite and DuckDB stay separate stores; this document covers SQLite. DuckDB (observability) work is deferred, and its findings are in section 7 for the record.

## Sources and method

- **Database copies.** Measurements come from a `.backup` copy of the owner's `collaboration.sqlite` at version 40, and from the same copy migrated to 41 and to 42 by `sqlite.Open`. The owner's database was only read.
- **Row counts and sizes.** These come from `dbstat`.
- **Consumers.** These are the SQL statements in non-test Go code under `app/internal` (paths below are relative to it).
- **Derivability.** Each "derivable" claim was checked row by row with SQL on the copy.

## 1. Totals

| | Version 40 (before) | Version 42 (after) |
|---|---:|---:|
| Tables | 41: 39 domain, `schema_migrations`, `sqlite_sequence` | **39** |
| Indexes | 65: 18 declared, 47 automatic | **62**: 18 declared, 44 automatic |
| Views / triggers | 0 / 0 | 0 / 0 |
| Execution checkpoint JSON, total | 6.37 MB | **3.52 MB**; the 2.85 MB of context snapshots moved to `executions.context_snapshots`, unchanged |
| Checkpoint, average / largest | 114 KiB / 838 KiB | **63 KiB / 782 KiB** |
| Checkpoint writes while a turn makes progress | one every 5 s | **one every 30 s** |
| WAL after a checkpoint | keeps its peak size (15.7 MiB observed) | **truncated to at most 4 MiB** (`journal_size_limit`) |
| File | 15.0 MiB (freed pages are reused, not returned) | 15.0 MiB |
| Open time | 41 ms; +4 MiB RSS | unchanged; migrations 041 and 042 run once, 185 ms together |

Bytes written for each minute in which a turn makes progress:

| Execution | Before | After | Change |
|---|---:|---:|---:|
| Average (114 KiB, then 63 KiB) | 12 × 114 KiB = 1.34 MiB | 2 × 63 KiB = 0.12 MiB | −91% |
| Largest (838 KiB, then 782 KiB) | 12 × 838 KiB = 9.8 MiB | 2 × 782 KiB = 1.5 MiB | −84% |

Context snapshots are written once per preparation, not with each checkpoint. The upper bound of bytes ever written to checkpoints, version × current size, was 1.84 GB, and 1.60 GB of it is outside the snapshots. The interval change applies to most of what remains.

Migration 041 was verified on the copy:

- `integrity_check` returns ok, and `foreign_key_check` returns no rows.
- The executions, messages, reviews, turns and sessions tables have the same row counts as before.
- All 56 executions keep their snapshots.

## 2. Relationships

```mermaid
erDiagram
    issues ||--o| executions : "one execution per issue"
    executions ||--|{ execution_attempts : "attempts"
    execution_attempts ||--o{ execution_runs : "runs"
    execution_runs ||--|| turns : "one turn"
    execution_runs ||--o{ execution_events : "native events"
    executions }o--|| objectives : "current objective"
    objectives ||--|{ participants : "assignee, reviewer"
    participants ||--o{ sessions : "native sessions"
    sessions ||--o{ turns : "turns"
    turns ||--|| turn_tokens : "MCP credential"
    turns ||--o{ usage_records : "usage"
    objectives ||--o{ messages : "messages"
    objectives ||--o{ reviews : "verdicts"
    issues ||--o| issue_conversations : "conversation"
    issue_conversations ||--o{ messages : "issue messages"
    agents ||--o{ chat_conversations : "direct chat"
    execution_attempts ||--o| delivery_groups : "delivery"
```

- **Issue.** The issue holds the requirements and the assignment (ADR-014).
- **Execution.** The execution holds the lifecycle. Its checkpoint is the durable state of the issue workflow. The attempts and runs link that lifecycle to turns.
- **Objective.** The objective is the authorization and collaboration scope. The principal, the participants, messages and reviews are keyed by it. A fresh start creates a new objective, and the execution keeps the earlier ones in its checkpoint history.
- **Conversation.** An issue has one conversation, and its messages carry the issue ID. Direct chat with an agent is separate (`chat_conversations`).
- **Agent and configuration.**
  - The Team agent is in `agents`.
  - Its profile at launch is copied into `participants` (per objective) and `execution_runs.launch` (per turn).
  - Global settings are in `desktop_settings`, `harness_settings`, `roles`, `role_skill_preferences`, `knowledge_source` and `global_knowledge`.
- **Run, turn and snapshot.** These record a native run:
  - `turns` (prompt, state, final text)
  - `sessions.context_text` (the exact bootstrap)
  - `execution_runs.launch` (immutable launch metadata)
  - `executions.context_snapshots` (the inputs that rebuild a resumed session's instructions)

## 3. One authoritative source per field

| Data | Authoritative | Copies and their role |
|---|---|---|
| Requirements, assignment | `issues.record` | Frozen request in the checkpoint: the input of the attempt, by design |
| Lifecycle | `executions.phase`, `execution_attempts.status` | Working issue status, written in the same transaction |
| Commands and native activity | `execution_events` | Checkpoint `view.commands` and `view.activity`: a bounded display cache, rebuilt from the events on recovery (`restoreObservations`; `TestAbruptTerminationRecovery` runs without a heartbeat) |
| Exact bootstrap of a session | `sessions.context_text` | None |
| Inputs of the bootstrap | `executions.context_snapshots` | None since migration 041; the checkpoint copy was removed |
| Turn, usage | `turns`, `usage_records` | Checkpoint `view.runs` (display); DuckDB `usage_records` (deferred) |
| Agent configuration of a turn | `participants`, `sessions`, `execution_runs.launch` | None since migration 042; `agent_run_snapshots` was removed (section 5) |
| Issue-to-objective links | `executions.objective_id` plus the checkpoint history | `issue_conversation_objectives`, removed by migration 041 (67 of 67 rows derivable) |

## 4. Table inventory

Rows and sizes are from the version-40 copy. Paths are under `app/internal/store/sqlite/` unless they say otherwise.

### Execution and coordination

| Table | Rows | Size | Writers / readers | Class | Justification |
|---|---:|---:|---|---|---|
| `executions` | 56 | 6.2 MiB | W `executions.go`; R `executions.go`, `delivery.go`, `team.go`, `working.go`, `events.go`, `coord_messages.go` | **OPTIMIZE (done)** | Migration 041 moved the context snapshots into their own column. They are written only when they change (`service/issues/checkpoint.go`, `persistLocked`). The heartbeat went from 5 s to 30 s. |
| `execution_events` | 7,560 | 3.1 MiB | W `events.go`; R `events.go`, `coord_turns.go` | **KEEP** | The authoritative journal of native events, and the source for recovery. It has no retention bound; pruning would delete evidence and needs approval. |
| `execution_attempts` | 96 | 24 KiB | W `executions.go`; R `events.go`, `conversations.go`, `coord_messages.go`, `executions.go`, `delivery.go` | **KEEP** | The lifecycle of each attempt, and the anchor of delivery groups and runs |
| `execution_runs` | 198 | 136 KiB | W `executions.go`; R `executions.go`, `events.go`, `coord_messages.go`, `coord_turns.go` | **KEEP** | Links each turn to its attempt and stores the immutable launch metadata (518 B per turn on average). Events point to it. Nothing else holds the turn-to-attempt link. |
| `objectives` | 67 | 132 KiB | W `coord_objectives.go`; R `coord_turns.go`, `coord_objectives.go` | **KEEP** | The authorization and collaboration scope (ADR-014). `wake_budget` and `wakes_used` are unused since ADR-015. `wake_budget` has a table CHECK, so dropping it needs a rebuild of a table that many foreign keys reference, and the benefit is nil. |
| `participants` | 134 | 76 KiB | W `coord_messages.go`, `coord_objectives.go`; R seven `coord_*` files, `conversations.go` | **KEEP** | The agent's profile per objective, and the principal of MCP calls. `notified_seq` is unused since ADR-015; it stays, as above. |
| `sessions` | 122 | 1.7 MiB | W `coord_turns.go`, `coord_objectives.go`; R `coord_turns.go`, `coord_insights.go`, `coord_objectives.go` | **KEEP** | The native session and its exact bootstrap |
| `turns` | 198 | 0.9 MiB | W `coord_turns.go`; R `team.go`, `coord_insights.go`, `coord_turns.go`, `coord_objectives.go` | **KEEP** | The evidence of each turn |
| `turn_tokens` | 198 | 56 KiB | W/R `coord_turns.go` | **KEEP** | The digest of each per-turn MCP credential. Expired rows could be pruned, but the saving is too small to justify it. |
| `usage_records` | 187 | 84 KiB | W/R `coord_turns.go`; R `coord_insights.go` | **KEEP** | The authoritative usage, used for budget enforcement |
| `agent_run_snapshots` | 198 | 168 KiB | W `CaptureTurnAgent` (removed); R the agent delete guard and `TeamAgentActivity` in `team.go`, which now read `participants` | **MERGE (done, 042)** | See section 5 |
| `messages` | 219 | 424 KiB | W `coord_messages.go`; R `coord_reviews.go`, `integrity.go`, `coord_messages.go`, `conversations.go` | **KEEP** | Agent and Director messages, including the handoff |
| `reviews` | 95 | 236 KiB | W/R `coord_reviews.go` | **KEEP** | Independent verdicts; the acceptance gate reads the latest one |
| `message_deliveries` | 17 | 8 KiB | W/R `conversations.go` | **KEEP** | Delivery state of Director messages to agents |
| `issue_conversations` | 56 | 8 KiB | W `executions.go`; R `coord_messages.go`, `conversations.go` | **KEEP** | Gives each issue's conversation a stable identity across fresh starts; messages reference it |
| `issue_conversation_objectives` | 67 | 12 KiB | W `executions.go` (only); no reader | **REMOVE (done, 041)** | Write-only. Each row was the execution's `objective_id` (55) or an objective in its checkpoint history (12). |

### Working board, Team, Chat, Delivery and settings

| Table | Rows | Writers / readers | Class | Justification |
|---|---:|---|---|---|
| `issues` | 71 | W `working.go`, `executions.go`; R `executions.go`, `delivery.go`, `team.go`, `working.go` | **KEEP** | Requirements and assignment |
| `issue_activities` | 256 | W/R `working.go` | **KEEP** | Board history: status changes and manual completion |
| `issue_comments` | 30 | W/R `working.go` | **KEEP** | Director comments; executions read them as steering |
| `projects` | 9 | W `coord_objectives.go`, `working_projects.go`; R `working.go`, `working_projects.go`, `coord_objectives.go` | **KEEP** | Merging it with `working_projects` (1:1) would save one table and no measurable resource. Both the coordination code and the Working code depend on it. |
| `working_projects` | 9 | W/R `working_projects.go`; R `working.go` | **KEEP** | Working-only project fields |
| `project_repositories`, `repositories` | 12, 18 | W `working_projects.go`; R `working.go`, `working_projects.go` | **KEEP** | Repositories and their project links |
| `agents` | 16 | W `team.go`; R `coord_turns.go`, `chat.go`, `roles.go`, `team.go`, `working.go` | **KEEP** | The Team registry |
| `roles`, `role_skill_preferences` | 4, 24 | W/R `roles.go`, `role_skill_preferences.go` | **KEEP** | Imported and custom roles |
| `knowledge_source`, `global_knowledge` | 1, 0 | W/R `knowledge_source.go`, `roles.go`, `global_knowledge.go` | **KEEP** | The knowledge pack source; global documents are a live feature this owner does not use |
| `harness_settings` | 0 | W/R `harness_settings.go` | **KEEP** | Executable overrides; a live feature, unused here |
| `desktop_settings` | 1 | W/R `settings.go` | **KEEP** | Budget, profile and knowledge loading. `persistent_sessions` is unused since ADR-015; dropping it would save nothing. |
| `desktop_preferences` | 1 | W/R `chat.go` | **KEEP** | The selected project and UI preferences |
| `desktop_imports` | 3 | W `team.go`, `roles.go`, `global_knowledge.go`, `working.go`, `working_projects.go` | **KEEP** | Write-only by design: `ON CONFLICT DO NOTHING` guards each one-time import of browser records |
| `chat_conversations`, `chat_messages` | 9, 84 | W/R `chat.go`; R `team.go` | **KEEP** | Direct chat history |
| `chat_usage` | 1 | W/R `chat.go` | **KEEP** | Usage of one Director Chat reply as the harness reported it (migration 043, #199); one row per reply, unknown is NULL; never holds issue-conversation usage |
| `delivery_groups`, `repository_deliveries`, `delivery_operations`, `delivery_events`, `delivery_gates` | 17, 20, 16, 67, 0 | W/R `delivery.go` | **KEEP** | Delivery Management. Gates are a live path that no delivery has used yet. |
| `schema_migrations` | 40 | W/R `storage.go`, `integrity.go` | **KEEP** | Migration ledger with checksums |
| `sqlite_sequence` | 18 | SQLite | **KEEP** | Internal to AUTOINCREMENT |

**Totals:**

- KEEP: 38, counting `projects` and `working_projects` separately and `sqlite_sequence` as one.
- OPTIMIZE: 1 (done).
- REMOVE: 1 (done).
- MERGE: 1 (done).

## 5. `agent_run_snapshots`: merged (migration 042)

The owner approved the merge on 2026-12-12 on condition that the following held. Each was checked on a copy of the owner's database at version 40, with 198 snapshots.

- **Semantic equivalence, field by field.** `CaptureTurnAgent` wrote the snapshot inside `BeginTurn`, after `LinkExecutionRun`, in one transaction. It was a single SELECT over `participants`, `sessions` and `execution_runs`. The same SELECT over today's rows was compared per field:
  - 13 of 14 fields match in all 198 rows: `id`, `username`, `name`, `role`, `model`, `knowledgeRoot`, `languages`, `assigned`, `assignedGroups`, `binaryPath`, `binaryVersion`, `workdir`, `instructionsDigest`.
  - `harness` differs in 4 rows from 2026-12-02 only by case (`claude` against `CLAUDE`), because migration 026 normalized the enum in `participants`.
  - No stored key is missing from the reconstruction; `created_at` equals `turns.started_at` in all rows.
- **Immutability.** No production statement deletes participants, sessions, turns or execution runs. The only updates are `participants.read_seq` and the session state, end time and native session ID, none of which the snapshot held. Updating, deactivating or reassigning an agent changes `agents` or the issue, never an earlier participant, so attribution and configuration of past runs stay as they were. Migrations 026 and 039 rewrote participant columns (enum case, reviewer `workdir`); the snapshot took `workdir` from `sessions`, which no migration rewrote.
- **Readers.** Nothing read the configuration JSON. The two readers needed only which agent ran a turn:
  - `TeamAgentActivity` now joins `turns → sessions → participants → agents` by UID. On the copy its result is identical before and after: 14 agents with the same counts and times.
  - The delete guard now counts `participants` with the agent's UID. This is stricter than before: an agent assigned to an objective that never ran is refused as well. The count and the delete share one `BEGIN IMMEDIATE` transaction, and participants are never deleted, so no race reopens. The foreign key never protected the race of a deletion before the first turn: `CaptureTurnAgent` then inserted nothing. Since b46b869, `InsertParticipant` also refuses a non-empty agent UID that is not in `agents`, in the same write transaction, so no caller can create a participant for a deleted agent (`TestConcurrentAgentDeletionNeverOrphansAParticipant`).
- **Imported legacy runs.** A participant imported from the first desktop build (migration 005) has no agent ID; only its snapshot named the agent. Migration 042 copies that attribution to the participant. The original profiles stay in `desktop_agent_snapshots`. The owner's database has no such participant.
- **Refusal instead of loss.** If any snapshot names another agent than its participant, migration 042 fails and changes nothing: the version stays 41, and the snapshots and the backup stay. A test covers this.
- **Query plans and latency.** Measured over 2,000 runs on the copy:

  | Query | Before | After |
  |---|---|---|
  | `TeamAgentActivity` | scan of the covering autoindex: 115 µs | scan of `turns` with three index lookups: 145 µs |
  | Delete guard | scan of the covering autoindex: 7 µs | scan of `participants`: 9 µs |

  No index was added. Both remain linear in history and far below 1 ms.
- **Savings.**
  - Storage: 168 KiB, the table and its unique index.
  - Writes per turn: one fewer row (668 B of JSON on average), one index entry and a `sqlite_sequence` update, which is 12 KiB of WAL per turn and 25 KiB on a page split, measured alone.
  - Code: `CaptureTurnAgent` and its interface method.
- **Migration on the copy.**
  - 041 and 042 ran together in 185 ms, and the reopen took 2 ms.
  - `integrity_check` returned ok, and `foreign_key_check` returned no rows.
  - The row counts of 13 history tables did not change.
  - Tables went from 41 to 39 and indexes from 65 to 62. The pages in use went from 14.77 MB to 14.59 MB.

## 6. Not changed, with reasons

- **The bounded view in the checkpoint.** `view.commands` and `view.activity` stay. They are bounded (500 and 1,000 items), recovery already rebuilds them from events, and lifecycle activity exists only there.
- **Indexes.** Every table holds fewer than 8,000 rows, the heaviest join runs in under 1 ms, and each of the 18 declared indexes backs a lookup or a unique rule.
- **Retention.** Retention of `execution_events`, the `evidence/` stream files and the 13 `*.bak` files (71.7 MiB) was not changed: it would delete history and needs the owner's approval.
- **VACUUM.** VACUUM is not run automatically. Freed pages are reused, and a VACUUM rewrites the whole file.

## 7. DuckDB (deferred, recorded only)

Measured on a copy of `observability.duckdb`:

- **File and data.** A 47 MiB file holding 5.2 MiB of data.
- **Opening.** Adds 148 MiB of RSS and takes 179 ms.
- **Defaults.** 8 threads, and a `memory_limit` of 12.7 GiB.
- **Dead writer.** The writer of `acceptance_evidence`, `tracing.Attempt.Acceptance`, has had no caller since #188.
- **Duplicates.** `usage_records` and `configuration_snapshots` duplicate SQLite data.

These are inputs for the deferred DuckDB optimization; no change is proposed here.
