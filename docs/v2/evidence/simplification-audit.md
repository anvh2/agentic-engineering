# Product and architecture simplification audit (PR #207)

Status: 2026-12-13, schema version 55. Replaces `schema-review-22-vs-32.md` (in git history). Native acceptance stays paused.

Antra is an AI-native engineering workspace, not a workflow engine. The audit asks of every capability whether it serves native agent execution, human and agent collaboration, multi-agent coordination, session continuity, usage and cost efficiency, or runtime reliability and recovery.

## 1. What this PR simplified

| Area | Before | After | Migration |
|---|---|---|---|
| Configuration | `desktop_settings`, `harness_settings`, selected project column | `settings(key, value JSON)`; one Go struct per key | 052 |
| Team | `role_skill_preferences` | `roles.skill_exclusions` (JSON by harness) | 053 |
| Knowledge | `global_knowledge`, `knowledge_source` | `knowledge(type, name, content)`; the source is one `SOURCE` row | 053 |
| Collaboration | `issue_conversations`, `chat_conversations`, `chat_messages`, `messages`, `reviews`, `message_deliveries` | `conversations(ref_source, ref_id)` and `messages(type)`; a review is a `REVIEW` message; deliveries are a JSON list on the message | 054 |
| Usage | `usage_records`, `chat_usage` | one `usage` table (turn or chat reply; `NULL` is unreported) | 054 |
| Delivery | `delivery_groups`, `repository_deliveries`, `delivery_gates`, `delivery_operations`, `delivery_events` | `deliveries`, `delivery_repositories` (JSON `gates` and `operations`), `delivery_events` | 055 |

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
| `issue_comments` as conversation messages? | A comment is a Director note on the issue with its own idempotency key; the issue conversation is agent mail. Folding it adds a message type that only this feature uses and couples `work` to `collaboration`. | Keep (decision list, item 3) |
| `issue_activities` | Append-only issue timeline, read by the board. | Keep |
| `message_deliveries` and the participant cursor | The cursor (`read_seq`) says what a participant fetched; the delivery list says whether a wake-up reached it. Different questions. | Folded into the message as JSON (done) |
| Duplicated persisted state | The checkpoint's bounded `view.*` cache is rebuilt from events on recovery; `usage_records` and `configuration_snapshots` in DuckDB duplicate SQLite, and `ObjectiveSpend` still reads SQLite for budgets. | Keep; DuckDB trim is deferred |
| Dead fields | `chat.Usage.Source` was always `ACP` and never stored. | Removed |
| Hypothetical-future features | Package-publication gates and merge from the app (see item 2). | Decision list |

## 4. Persistence layer review: go-queryset and GORM

Measured on this branch (`origin/master` has neither):

| | Value |
|---|---:|
| Generated query-set lines | 19,095 in 6 files (31,854 before this PR) |
| Hand-written row-type lines | 366 |
| ORM call sites / raw SQL call sites | 50 / 168 |
| Modules still on query sets | project, team, work, execution, delivery |
| Dependencies it brings | `gorm.io/gorm`, `gorm.io/driver/sqlite`, `go-queryset`, and `mattn/go-sqlite3` (CGO, linked but never opened; the application uses `modernc`) |
| Binary cost | about 0.5 MB (GORM) and 1.3 MB (mattn symbols) of a 109 MB binary |

- **Type safety.** Real for single-row reads and updates, none for joins, CTEs, JSON reads or guarded updates, which are 77 % of the call sites and stay SQL.
- **Mapping and generated code.** One row type per table, a generated file 50 times its size, and a mapping from row to domain type on top.
- **Driver and transactions.** GORM only builds statements; the store owns the connection and every transaction. A second SQLite engine (`mattn`) is compiled in to satisfy the dialector.
- **Verdict.** The ORM does not pay for itself at this ratio. Removal is mechanical per module and does not change a table; the Owner chose go-queryset on 2026-12-13, so removal waits for approval (item 1).

## 5. Module review

- 54 packages under `internal` (34 on `master`; most of the increase is the per-module `api` and `model` split). No empty package, no import cycle (`app/tools/dependencies.go` enforces direction in the test suite).
- Conventions applied: `model` holds persisted types only; the types the settings, knowledge and collaboration modules owned for row mapping are gone (`record.go` removed from configuration, knowledge, collaboration and observability).
- Not changed: one SQLite package; the `api` packages that Wails needs for the TypeScript namespace.

## 6. Decision list for the Owner

Approve, change or reject each item once. Nothing below is implemented.

1. **Remove go-queryset and GORM** from the five remaining modules. Deletes about 19,000 generated and 366 row-type lines and four dependencies, including the CGO SQLite driver; adds about 600 to 800 hand-written SQL lines. No table, migration or behaviour changes. *Recommended: yes.*
2. **Trim delivery to what the brief requires.** Keep local commits, push with authorization, Draft PR, status and failure display, retry without rerunning agents, no duplicate side effects. Remove the optional parts: package-publication and version gates (`PACKAGE_PUBLISHED`, `VERSION_AVAILABLE`, the registry check), merge from the application, and polling of CI and approvals. Users merge in the hosting provider. About 500 to 900 hand-written lines (estimate) and the gate kinds beyond `UPSTREAM_MERGE`. *Recommended: yes, but it removes a visible feature.*
3. **Fold `issue_comments` into the issue conversation** as a `COMMENT` message type (one table fewer). *Recommended: no.* The gain is one table; the cost is a type only the board uses and a dependency from `work` to `collaboration`.
