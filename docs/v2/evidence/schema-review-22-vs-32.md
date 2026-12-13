# Schema review: master, 22 tables, 32 tables

Status: **proposal for the Owner's approval.** No schema change follows from it until approved. Written for the Owner, as the architecture review gate of PR #207.

## 1. What happened

The 22-table schema was agreed in ADR-018 (D1 to D7). Later a brief said not to use generic key-value tables, discriminators or JSON "only to lower the table count". I read that as a ban, and moved from 22 to 32 tables (commits `9ef7bc73`, `53d86813`, `acf6e79b`, then `5b323edb` and `d8fc7925` for keys and the agent profile) without asking the Owner. The same brief also said that a discriminator or JSON is not forbidden when it fits, and that normalization is not better by default. This document redoes the decision group by group, on the evidence, and recommends which of the 10 added tables to keep. Everything else done on the branch (bug fixes, regression tests, migration safety, keys, enums, role merge, worktree exclude) stays whichever schema is chosen.

Compared versions (each measured from its own source and migrations):

| | Commit | Schema version |
|---|---|---|
| master | `origin/master` `49ce21fa` | 42 |
| 22 tables | `86bd1530`, the last commit before the split | 50 |
| 32 tables | `HEAD` | 51 |

(Migrations 043 and later are unreleased and were re-cut when the schema moved to 32 tables, so the numbers of the 22-table line, which ended in `050_deliveries`, do not map one to one onto the current files. Migration 047 below refers to the current numbering.)

## 2. Measurements

Same script on all three trees. Non-blank lines; production excludes tests, `*.gen.go` and the frontend. These are used to find complexity, not as targets.

| | master | 22 tables | 32 tables |
|---|---:|---:|---:|
| Business tables | 37 | 22 | 32 |
| Indexes declared / total | 18 / 62 | 22 / 47 | 21 / 59 |
| Migrations / lines | 42 / 1,238 | 50 / 1,934 | 51 / 2,093 |
| Handwritten production Go | 39,906 | 42,296 | 42,373 |
| Generated Go (files) | 0 | 26,187 (10) | 31,854 (10) |
| Persistence code (`internal/store`, handwritten) | 5,710 | 6,208 | 6,162 |
| Row types (`gen:qs` structs) / `record.go` lines | 0 / 0 | 21 / 502 | 30 / 624 |
| Raw SQL call sites in the store / query-set call sites | 240 / 0 | 132 / 78 | 134 / 89 |
| Test lines | 34,828 | 37,944 | 38,204 |
| Packages | 34 | 55 | 54 |
| Interfaces / structs | 48 / 434 | 56 / 465 | 51 / 471 |
| Package imports / module edges / service-to-service edges | 81 / 66 / 9 | 169 / 81 / 14 | 171 / 81 / 14 |
| Discriminator references in store code (delivery, chat, usage, messages) | n/a | 17 | 0 |

Reading them:

- **22 versus 32 changes persistence code very little**: 6,208 to 6,162 handwritten lines. The delivery file went from 767 to 719 lines, chat from 286 to 298, reviews from 87 to 114, settings from 126 to 100. The split did not add code, and the merge did not save any.
- **The structural change of the branch is the module split**, not the table count: packages 34 to 55, package imports 81 to 169, service-to-service edges 9 to 14. Neither schema moves those.
- **Persistence did not get smaller than master**: 5,710 handwritten lines on master, about 6,200 now, plus 26,000 to 32,000 generated.

## 3. Group by group

Criteria: business semantics, ownership and lifecycle, cardinality, constraints, read and write patterns, transaction boundary, query and persistence complexity. "Merged" is the 22-table design, "split" the 32-table one.

### 3.1 Delivery: `deliveries` + `delivery_events` (2) or five tables

| | Merged | Split |
|---|---|---|
| Semantics | A group (one per attempt) and its repository deliveries (one per changed repository) in one self-referencing table, `kind` GROUP or REPOSITORY. | Group, repository delivery, gates, operations and events. |
| Cardinality | 1 to N inside one table. | Ordinary parent and child. |
| Columns | About 25 columns that are NULL depending on the kind, with a `CHECK` per kind. | Each table has only its own columns and `NOT NULL`. |
| Gates | JSON array on the repository row. A gate is a relation between two repository deliveries (downstream waits for upstream), updated one at a time; each update reads the array, edits it and rewrites it. | A row with two foreign keys; an update is `UPDATE ... WHERE`. |
| Operations | JSON object on the repository row. They are the ledger of remote side effects (push, pull request) and their idempotency keys. | A row unique on (delivery, kind); attempts and status are plain columns. |
| Code | 767 lines, 11 discriminator references. | 719 lines, none. |

**Recommendation: keep the split (5 tables).** The group and the repository delivery have different cardinality and lifecycle, and the merged table needed a discriminator and many nullable columns to hold them. Gates are a real relation and operations are the idempotency ledger of remote effects, where a uniqueness constraint is worth more than a document. The measured code is smaller, not larger. This is the clearest case against the 22-table design.

### 3.2 Issue mail and Director chat: `conversations` + `messages` (2) or `issue_conversations`, `messages`, `chat_conversations`, `chat_messages`

| | Merged | Split |
|---|---|---|
| Semantics | A conversation is an issue's, an agent's or a harness's; a message is mail, handoff, review or chat. | Issue mail between agents; transcript between the Director and one agent or harness. |
| Scope | `kind` decides which of the scope columns is set; a multi-branch `CHECK`. | `issue_id` on one side; agent or harness, and the project, on the other. |
| Message columns | 25 columns; mail uses `generation`, `from_username`, `idempotency_key`, `body_sha256`, chat uses `role`, `author`, `blocks`, `error`, review uses `verdict`, `summary`, `verification`; `CHECK`s keep them apart. | Each message table has the columns it uses. |
| Reads | Mail: by generation, recipient and sequence cursor, with delivery rows. Chat: the last messages of a conversation. No query reads both. | Same queries without the `kind` filter. |
| Transactions | Mail, delivery and review in one; chat reply, its usage and `last_session` in another. No transaction spans both. | Same. |
| Lifecycle | Issue mail follows the execution and its generations; chat is long-lived per scope and has no generation, attempt or idempotency key. | Same. |

**Recommendation: keep chat apart from issue mail.** They share the word "message" and nothing else: no key, no column group, no query and no transaction. The merged table existed to lower a count.

**But drop `issue_conversations`.** It holds `issue_id`, a `uid` copied from the issue and a timestamp; it is created in one place (`executions.go`), joined in one query (`messages.go`) and its `uid` is never read. It is a pass-through row. `messages.issue_id` should reference `issues` directly. This is better than both versions.

### 3.3 Reviews: a kind of message (22) or a table (32)

A review is a verdict by one review turn, delivered to the assignee as a `REVIEW` notice. In the merged design the verdict, summary and verification are three columns of the notice (`verdict` set exactly when `kind = 'REVIEW'`); in the split design `reviews` has its own row linked to the notice by `message_seq`, and carries `participant_id` and `turn_id`.

The split adds a table, a foreign key to the message, a second insert in the same transaction and 27 more lines, for three columns that always travel with the notice. Attribution is already on the message (`from_turn_id`).

**Recommendation: return to the merged design: `reviews` becomes columns of `messages`.** This is a legitimate discriminator: one subtype, three columns, one-to-one, same lifecycle and a `CHECK` that pins it.

### 3.4 Usage: `usage` (22) or `usage_records` + `chat_usage` (32)

What each is, from the code:

- **`usage_records`: what the harness reported for one execution turn, per provider and model** (`UsageRow`: turn, provider, model, uncached input, cache read and write, output, reasoning, cost estimate and its kind, normalization version, the harness's raw object, the session counter it was derived from, peak context, coverage COMPLETE or PARTIAL). It is a turn-level aggregate, not one row per model request. **Request-level usage lives in DuckDB** (`usage_records` there, with the span and provider request id) and is untouched by either design.
- **`chat_usage`: what the harness reported for one Director chat reply**, keyed by the reply (`message_id`): provider, source (ACP or native CLI), input, cache read and write, output, the harness's cumulative session cost and the reply's cost estimate. No model, raw object, normalization version or coverage.

Why they differ, beyond the columns:

| | `usage_records` | `chat_usage` |
|---|---|---|
| Subject and identity | a turn, a provider and a model; several rows per turn | exactly one reply |
| Delete rule | evidence of work: `RESTRICT` against the turn | follows the reply: `CASCADE` |
| Unreported | a row whose figures are `NULL` (never zero) | no row; counted as "unrecorded" |
| Used by | the per-issue budget (`ObjectiveSpend` joins turns and generations), traces, execution views | the chat usage summary |

The merged `usage` needed `turn_id` XOR `message_id`, two chat-only columns (`source`, `session_cost`), a second provider spelling (`'Claude'` for chat, `CLAUDE` for turns) and two foreign keys with opposite delete rules in one table. No query reads both kinds: the budget joins through turns, and the chat summary filters on messages. Nothing is lost either way: both designs keep the token split, cache metrics, per-record cost, `NULL` for unreported and the unrecorded count.

**Recommendation: keep `usage_records` and `chat_usage` apart.** The deciding reason is identity and the delete rule, not tidiness; the benefit of merging (one table) is not used by any query. This is the closest call of the review: either choice is correct and loses nothing.

**Why Observability owns the persisted turn usage, not the module that produces it.** The turn is produced by Execution runtime and the reply by Chat, but the rows are read by cost policy and evidence: the per-issue budget, the tracer, usage views and the reconciliation with DuckDB. The runtime writes them through the `UsageLedger` interface that `cmd` injects, so runtime does not import observability. It is a placement convention, not a data-model fact; putting the row type under `execution/runtime` instead would work and would only move a file. `chat_usage` sits under collaboration because its reader is the chat summary.

### 3.5 Settings and knowledge

| | 22 tables | 32 tables | Recommendation |
|---|---|---|---|
| Settings | `settings(key, value)` with a closed key set and a per-key `CHECK` on text values; the selected project as text; per-harness paths under keys | `desktop_settings` (one typed row: integer budget, enum columns, a real foreign key for the project) and `harness_settings` | **Keep typed.** A closed set of keys with different types, validated by string checks, is a table with columns written the long way. |
| Knowledge | `knowledge(kind, name, content)`; for `SOURCE` the `content` is JSON, for `DOCUMENT` and `DRAFT` Markdown | `global_knowledge(kind, name, content)` and `knowledge_source` (typed) | **Keep split.** One column holding two kinds of payload is the wrong reuse of a discriminator. |
| Role skill exclusions | `roles.skill_exclusions` JSON (harness to list) | `role_skill_preferences(role, harness, skill)` | **Neutral; keep.** A list read and replaced whole is a fair JSON case; the table gives uniqueness and a foreign key. Reverting costs a rewrite of migration 048 and its tests for no measured gain. The Owner may choose either. |

### 3.6 Unchanged since the 22-table design

Objectives as a generation of the execution, `working_projects` into `projects`, runs into turns, the settings import ledger: as agreed. The keys (projects and repositories) and the agent's `effort` column are independent of the table count.

## 4. Decisions that changed, and the proposal

| Decision | ADR-018 | 32 tables | Proposed |
|---|---|---|---|
| D1 delivery | 2 tables | 5 | **5** (3.1) |
| D3 mail, handoff, review, chat | all `messages` | 4 message-side tables plus `reviews` | **chat apart; reviews back into `messages`; `issue_conversations` dropped** (3.2, 3.3) |
| Usage | one `usage` | 2 | **2** (3.4) |
| Settings, knowledge | key-value, one `knowledge` | typed | **typed** (3.5) |
| Skill exclusions | JSON on `roles` | table | **table** (neutral) |

Proposed total: **30 business tables** (the 32 less `issue_conversations` and `reviews`). It is not a target: of the 8 tables above 22, delivery accounts for 3, and each of chat, usage, settings, knowledge and skill exclusions for 1, and each has a reason in section 3.

## 5. Proposed schema

```mermaid
erDiagram
    projects ||--o{ issues : ""
    projects ||--o{ project_repositories : ""
    repositories ||--o{ project_repositories : ""
    repositories ||--o{ repository_deliveries : ""
    agents ||--o{ issues : "assignee, reviewer"
    agents ||--o{ chat_conversations : ""
    roles ||--o{ role_skill_preferences : ""
    issues ||--o{ issue_comments : ""
    issues ||--o{ issue_activities : ""
    issues ||--o| executions : ""
    issues ||--o{ messages : "issue mail"
    executions ||--|{ execution_attempts : ""
    executions ||--o{ execution_participants : ""
    execution_participants ||--o{ execution_sessions : ""
    execution_sessions ||--o{ execution_turns : ""
    execution_attempts ||--o{ execution_turns : ""
    execution_turns ||--o{ execution_events : ""
    execution_turns ||--o{ usage_records : ""
    execution_turns ||--o{ messages : "sent by"
    messages ||--o{ message_deliveries : ""
    execution_attempts ||--o| delivery_groups : ""
    delivery_groups ||--o{ repository_deliveries : ""
    repository_deliveries ||--o{ delivery_gates : "downstream"
    repository_deliveries ||--o{ delivery_gates : "upstream"
    repository_deliveries ||--o{ delivery_operations : ""
    delivery_groups ||--o{ delivery_events : ""
    chat_conversations ||--o{ chat_messages : ""
    chat_messages ||--o| chat_usage : ""
    projects ||--o{ chat_conversations : "scope"
    projects ||--o| desktop_settings : "selected"
```

Also `global_knowledge`, `knowledge_source` and `harness_settings` (no relations), and `schema_migrations`. Relations are shown for the proposal; check the exact foreign keys against the migrations when implementing.

## 6. Ownership and transaction boundaries

| Module | Tables | Typical single transaction |
|---|---|---|
| Project | `projects`, `repositories`, `project_repositories` | a project with its repositories and links |
| Team | `agents`, `roles`, `role_skill_preferences` | a save of agents; a role save with its renames |
| Knowledge | `global_knowledge`, `knowledge_source` | one document or the source |
| Work | `issues`, `issue_comments`, `issue_activities` | an issue with its activity |
| Execution (workflow) | `executions`, `execution_attempts` | the checkpoint, the attempt and the issue status; it crosses Work and Delivery, which is why the store is one package (ADR-018) |
| Execution (runtime) | `execution_participants`, `execution_sessions`, `execution_turns`, `execution_events` | a turn with its events |
| Collaboration | `messages`, `message_deliveries`, `chat_conversations`, `chat_messages`, `chat_usage` | a handoff or review with its deliveries; a chat reply with its usage and `last_session`. No transaction spans mail and chat |
| Delivery | `delivery_groups`, `repository_deliveries`, `delivery_gates`, `delivery_operations`, `delivery_events` | a delivery step with its gate, operation and event |
| Observability | `usage_records` (SQLite); DuckDB separately | written by the runtime through the injected ledger |
| Configuration | `desktop_settings`, `harness_settings` | one row |

## 7. Migration impact of the proposal

- **Migration 047** is unreleased, so it can be edited. It currently builds `messages` and `reviews` and creates `issue_conversations`. It would instead make `messages.issue_id` reference `issues`, add the three review columns with the `CHECK`, copy each review onto its notice, and drop `reviews` and `issue_conversations`. Migrations 043 to 046 and 048 to 051 do not change, apart from any that mention the removed tables.
- **Go:** remove `IssueConversationRow` and `ReviewRow`; `reviews.go` and the review and conversation parts of `messages.go` and `executions.go` shrink (the 22-table review code was 87 lines against 114). Regenerate the query sets. No API, frontend or DuckDB change.
- **Tests:** the review, conversation and upgrade tests and their seeds; a new check that a review column set without a REVIEW kind is rejected.
- **Upgrade safety:** re-run the private-copy trial (integrity, foreign keys, before and after comparison), the upgrade kill runs and the full race suites, then update the schema documents. About one working session.
- **Not touched:** keys, enums, role merge, effort column, worktree exclude and every bug fix and regression test.

## 8. Is go-queryset worth it?

Measured: raw SQL call sites in the store went from 240 to 134 (plus 89 query-set calls), but handwritten persistence code did **not** shrink (5,710 to 6,162 lines), row types cost 624 lines, and 31,854 generated lines were added, five times the handwritten persistence code. What it moved: simple reads and writes became typed and checked at compile time; joins, CTEs, upserts and aggregates are still SQL; the question "what does this column do" now spans a row struct, a generated file and a conversion to the domain type. GORM and a second SQLite driver (`mattn`) are now linked.

Assessment: **a real gain in type safety for simple CRUD, no reduction in complexity.** The Owner chose it and nothing here reverses that; I would stop short of converting further SQL, and not count generated lines as simplification.

## 9. Recommendation

1. Approve the **30-table proposal** in section 4: keep delivery in five tables, chat and usage apart, typed settings and knowledge; merge reviews back into `messages`; drop `issue_conversations`.
2. Or, if the Owner prefers the 22-table design in full: say so, and I implement 3.1 to 3.5 as merges. The measured cost is a larger rewrite of the delivery store (gates and operations to JSON read-modify-write), nullable columns again, and no reduction in persistence code.
3. Skill exclusions (3.5) can go either way.

Until then no schema code changes. The documents that describe the 32-table schema as decided stay as they are and are superseded by the Owner's answer.
