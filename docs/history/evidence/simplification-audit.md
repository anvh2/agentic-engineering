# Product and architecture simplification audit (PR #207)

> **Historical** (dated 2026-12-13). Kept as evidence; may not match `master`. Current docs: [map](../../README.md).

Status: 2026-12-13, schema version 56. Replaces `schema-review-22-vs-32.md` (in git history). Native acceptance stays paused.

Antra is an AI-native engineering workspace, not a workflow engine. The audit asks of every capability whether it serves native agent execution, human and agent collaboration, multi-agent coordination, session continuity, usage and cost efficiency, or runtime reliability and recovery.

## 1. What this PR simplified

| Area | Before | After | Migration |
|---|---|---|---|
| Configuration | `desktop_settings`, `harness_settings`, selected project column | `settings(key, value JSON)`; one Go struct per key | 052 |
| Team | `role_skill_preferences` | `roles.skill_exclusions` (JSON by harness) | 053 |
| Knowledge | `global_knowledge`, `knowledge_source` | `knowledge(type, name, content)`; the source is one `SOURCE` row | 053 |
| Collaboration | `issue_conversations`, `chat_conversations`, `chat_messages`, `messages`, `reviews`, `message_deliveries` | `conversations(ref_source, ref_id)` and `messages(type)`; a review is a `REVIEW` message; deliveries are a JSON list on the message | 054 |
| Usage | `usage_records`, `chat_usage` | one `usage` table (turn or chat reply; `NULL` is unreported) | 054 |
| Delivery | `delivery_groups`, `repository_deliveries`, `delivery_gates`, `delivery_operations`, `delivery_events` | `deliveries`, `delivery_repositories` (JSON `operations`), `delivery_events` | 055, 056 |

Business tables: 37 on `master`, 32 before this work, **22** now. Every migration rebuilds inside the upgrade transaction and aborts when a guard table finds a row would be lost. Kept: one conversation per issue, continuity across attempts, generation isolation, ordering and idempotency, agent attribution, handoff and review, Direct Chat, no double counting, no unknown cost turned into zero, retry without rerunning agents, no duplicate remote side effects, every authorization boundary.

## 2. Classification (hand-written non-blank Go lines, tests and generated code excluded)

| Class | Capability | Lines |
|---|---|---:|
| CORE | Issue workflow, attempts, review and acceptance (`execution/workflow`) | 6,767 |
| CORE | Native turn runtime, sessions, participants (`execution/runtime`) | 2,937 |
| CORE | Native harness adapters, ACP (`external/agent`, `acpadapter`, `acpclient`) | 7,495 |
| CORE | Collaboration and Direct Chat | 1,848 |
| CORE | Team and Environment Doctor | 826 |
| SUPPORTING | Project, work board, knowledge, configuration | 1,779 |
| SUPPORTING | Workspace and CLI discovery | 1,582 |
| SUPPORTING | Observability service, tracer, budget; DuckDB store | 3,201 + 1,659 |
| SUPPORTING | SQLite store (one package, by design: cross-module transactions) | 4,094 |
| OPTIONAL | Delivery: service, remote, GitHub, registry, desktop handler | 3,499 |

## 3. The audit questions

| Question | Finding | Action |
|---|---|---|
| `executions` and `issues` duplicate? | No. An issue is the requirement and assignment; the execution is the lifecycle and the checkpoint. `issues.record` repeats some columns of `issues` (ADR-018), which is a board contract change. | Keep |
| `execution_events` and DuckDB telemetry? | Different readers. `execution_events` is the bounded tail Working shows and the source of a turn's end time; DuckDB holds request-level spans. | Keep both |
| `issue_comments` as conversation messages? | A comment is a Director note on the issue with its own idempotency key; the issue conversation is agent mail. Folding it adds a message type that only this feature uses and couples `work` to `collaboration`. | Keep (Owner decision 3: rejected folding) |
| `issue_activities` | Append-only issue timeline, read by the board. | Keep |
| `message_deliveries` and the participant cursor | The cursor (`read_seq`) says what a participant fetched; the delivery list says whether a wake-up reached it. Different questions. | Folded into the message as JSON (done) |
| Duplicated persisted state | The checkpoint's bounded `view.*` cache is rebuilt from events on recovery; `usage_records` and `configuration_snapshots` in DuckDB duplicate SQLite, and `ObjectiveSpend` still reads SQLite for budgets. | Keep; DuckDB trim is deferred |
| Dead fields | `chat.Usage.Source` was always `ACP` and never stored. | Removed |
| Hypothetical-future features | Package-publication gates, version gates, the registry check, merge from the app and CI/approval polling. | Removed (Owner decision 2, migration 056) |

## 4. Persistence layer review: go-queryset and GORM

Measured on this branch (`origin/master` has neither):

| | Value |
|---|---:|
| Generated query-set lines | 23,586 in 10 files (31,854 before this PR; 19,095 in 6 files before the four modules below came back) |
| Hand-written row-type lines | 397 |
| ORM call sites / raw SQL call sites | 74 / 136 (50 / 168 before) |
| Modules on query sets | project, team, work, execution, delivery, configuration, knowledge, collaboration, observability |
| Dependencies it brings | `gorm.io/gorm`, `gorm.io/driver/sqlite`, `go-queryset`, and `mattn/go-sqlite3` (CGO, linked but never opened; the application uses `modernc`) |
| Binary cost | about 0.5 MB (GORM) and 1.3 MB (mattn symbols) of a 109 MB binary |

- **Type safety.** Real for reads and writes of one table, none for joins, CTEs, guarded inserts and computed updates, which stay SQL.
- **Mapping and generated code.** One row type per table, a generated file 50 times its size, and a mapping from row to domain type on top.
- **Driver and transactions.** GORM only builds statements; the store owns the connection and every transaction. A second SQLite engine (`mattn`) is compiled in to satisfy the dialector.
- **Verdict.** The audit judged that the ORM does not pay for itself at this ratio. The Owner rejected its removal (decision 1): the goal is maintainability, developer experience and type safety, and generated lines are not hand-written complexity. go-queryset and GORM stay. Query sets serve the CRUD they suit, raw SQL serves joins, CTEs, JSON reads and computed updates, and neither is forced. SQL migrations stay authoritative, there is no `AutoMigrate`, and `go generate` is reproducible.

**Follow-up (Owner decision, 2026-12-13).** Query sets came back to configuration (`settings`), knowledge, collaboration (`conversations`, `messages`) and observability (`usage`), which had lost them in the consolidation, and the remaining raw call sites were reviewed. What stays SQL, and why, is in [system baseline, persistence conventions](../system-baseline-2026-12-13.md#persistence-conventions). No table, migration or behaviour changed.

## 5. Module review

- 54 packages under `internal` (34 on `master`; most of the increase is the per-module `api` and `model` split). No empty package, no import cycle (`app/tools/dependencies.go` enforces direction in the test suite).
- Conventions applied: `model` holds persisted types only; the types the settings, knowledge and collaboration modules owned for row mapping are gone (`record.go` removed from configuration, knowledge, collaboration and observability).
- Not changed: one SQLite package; the `api` packages that Wails needs for the TypeScript namespace.

## 6. Owner decisions (2026-12-13)

| # | Proposal | Decision | Result |
|---|---|---|---|
| 1 | Remove go-queryset and GORM | **Rejected** | Kept; see section 4 |
| 2 | Trim delivery to what the brief requires | **Approved** | Migration 056 and the code below |
| 3 | Fold `issue_comments` into the issue conversation | **Rejected** | `issue_comments` stays independent; Work does not depend on Collaboration |

**What delivery simplification removed.** Package-publication and version gates, the registry check (`external/registry`), merge from the application and marking a pull request ready, polling of CI, approvals and branch protection, the dependency plan and its stages (`projects.delivery_dependencies`, `delivery_repositories.gates` and `stage`), merge authorization, and the `READY_TO_MERGE`, `MERGING`, `PR_OPEN` and `VERIFYING` repository states with the `WAITING` recovery class. The desktop no longer exposes `MergeDelivery` or `RefreshDelivery`, and the project settings no longer hold a dependency editor.

**What stays.** Local commits, export of patches, push with explicit remote authorization, a draft pull request, delivery status and history, retry of a failed or blocked repository without rerunning agents, the idempotent operation ledger and crash recovery (a restart finds a pushed branch or an opened pull request again and neither pushes nor opens twice), and the check that a pull request carries exactly the reviewed commit. A repository is `COMPLETED` once its draft pull request exists; GitHub owns review, checks and merge.

**Upgrade.** Migration 056 maps an existing delivery without losing a row: a repository that waited on the provider is `COMPLETED`, one that waited on an upstream is `PENDING`, the `MERGE` operation leaves the ledger, and a group and its `IN_REVIEW` issue that complete this way are completed with an activity row and a `DELIVERY_SIMPLIFIED` event. `TestUpgradeEndsDeliveryAtTheDraftPullRequest` and `TestUpgradeKeepsTheOperationLedgerOnTheRepositoryDelivery` cover it.
