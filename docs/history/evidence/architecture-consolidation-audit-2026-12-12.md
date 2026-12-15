# Architecture consolidation — Phase A audit (2026-12-12)

> **Historical** (dated 2026-12-12). Kept as evidence; may not match `master`. Current docs: [map](../../README.md).

**Gate:** architecture review. Nothing in this document is implemented. No migration, schema, service package or model package was changed, no pull request was merged and no paid native inference ran. The only code change made in this session, the removal of the legacy chat runtime and the ACP spike, is separate and does not touch the schema.

**Recommendation: GO for incremental implementation, with seven Owner decisions (section 9).** The evidence-based plan reaches **23 tables**. Twenty-two needs one more merge that this audit rates unsafe as stated (delivery in two tables, D1). Declining the two conditional merges that need a design (chat messages, D3; objectives, D4) gives 25, the ceiling.

## 1. Basis and method

| Item | Value |
|---|---|
| Code | `master` 49ce21fa plus PR #204 head 19b090be (migrations 001 to 043, including `chat_usage`) |
| Data | The owner's `collaboration.sqlite` at version 43, opened read-only (`immutable=1`) while the app was stopped; DuckDB schema from `app/db/migrations/duckdb` |
| Prior evidence reused | [sqlite-architecture.md](../sqlite-architecture-v55.md) and [database-audit-2026-12-12.md](database-audit-2026-12-12.md) (sizes, consumers, migration 041 and 042 checks), [decisions.md](../../architecture/decisions.md) ADR-012 to ADR-017, [m2-readiness-audit-2026-12-12.md](m2-readiness-audit-2026-12-12.md) |
| New in this audit | Row-level 1:1 checks, token and review semantics, delivery operation identity, import graph, transaction inventory, Wails namespace dependence, frontend model imports |

Labels: **VERIFIED** means read from code or measured on the data. **ASSUMPTION** means not verified; each one is listed in section 11.

## 2. Verified current state

- **38 business tables**, not 37: `chat_usage` (#199, migration 043) was added after the Owner's count. The 22-table target therefore needs one more absorption, `chat_usage` into `usage`. Plus `schema_migrations` and `sqlite_sequence`.
- **One Go package holds the whole store**: `internal/store/sqlite` (7,808 non-test lines, one `Coordination` type). The `internal/store` package defines the interfaces (objectives, messages, turns, reviews, executions).
- **Cross-domain atomic writes exist.** `SaveExecution` (`store/sqlite/executions.go`) writes in one transaction the execution, its attempt, the delivery activation, the issue conversation, the issue status and its activity. The invariant "an issue is Done only once the delivery policy is satisfied" depends on it.
- **Services**: `issues` (11,099 lines, the execution workflow engine under a misleading name) imports eight other services; `core` (1,684) is the MCP coordination core; `collaboration` (696) is the native turn runner.
- **DuckDB** refers to SQLite only through public UIDs (`uid`, `issue_uid`, `execution_uid`, `project_uid`, `agent_uid`) and attempt numbers, never through integer keys. VERIFIED from the migrations.
- **Wails**: the generated TypeScript namespaces are Go package names (`chat`, `coordination`, `deliveries`, `delivery`, `doctor`, `issues`, `knowledge`, `team`, `tracer`, `working`, `workspace`, `desktop`). Twelve frontend files import them. Renaming a Go package renames a namespace.

Row counts of the owner's database, the basis of the 1:1 checks below: executions 58, attempts 98, runs 202, turns 202, turn tokens 202, sessions 126, participants 138, objectives 69, messages 223, reviews 97, chat messages 84, usage 191, delivery groups 19, repository deliveries 22, operations 22, gates 0.

## 3. Findings that shape the plan

| # | Finding | Evidence | Consequence |
|---|---|---|---|
| F1 | Every turn has exactly one execution run, and the reverse. | 0 turns without a run; `execution_runs.turn_id` is UNIQUE; 202 of 202 | `turns` and `execution_runs` merge safely |
| F2 | Every turn token is revoked, and recovery revokes the rest. | 202 of 202 revoked; `RevokeInterruptedTokens` runs at startup; authentication also requires turn RUNNING, session ACTIVE and objective ACTIVE (`coord_turns.go:67-138`) | A token never outlives its process; durable storage adds nothing across a restart |
| F3 | Every review has its notice message. | 97 reviews, 97 messages with key `review-<id>`, written in one transaction (`core/reviews.go:27-120`) | Review evidence already lives in `messages`; the `reviews` table is a second copy of structured fields |
| F4 | A handoff is found by a `LIKE 'handoff-%'` on `idempotency_key`. | `HasHandoff`, `coord_reviews.go:19` | A `kind` column is a correction, not only a merge |
| F5 | An objective is the generation of an execution. A fresh start creates a new objective, new participants, new sessions; the execution keeps abandoned ones in its checkpoint `history`. | `issues/service.go:624-650`, `workflow.go:262-278`; 12 abandoned, 32 active, 26 done, 11 cancelled | Eliminating `objectives` needs a replacement for "generation"; it is not a free deletion |
| F6 | Objective acceptance and settlement are separate steps with retry logic that exists because they are separate. | `issues/service.go:1004-1060`: `AcceptObjective`, `ObjectiveStatus`, `settleAccepted` | A single transition on the execution can remove that retry logic, but it is a crash-window change |
| F7 | `delivery_operations.idempotency_key` is `repositoryUID:kind`, unique per (delivery, kind). | `StartOperation`, `delivery.go:389-430`; five kinds; 22 of 22 SUCCEEDED | Operations are a map keyed by kind per repository delivery, whatever table holds them |
| F8 | `delivery_gates` has never held a row. | 0 rows; live code path (`ChangeGate`, `readGates`) | Gates can fold into the repository delivery without a data migration |
| F9 | A group aggregates its repositories: status is computed by `settleGroup`; policy, plan, authorization and acceptance are group-level. | `delivery.go:307-355`; 22 repository deliveries in 19 groups | Group fields cannot live on repository rows without duplication |
| F10 | `issue_conversations.uid` equals the issue UID; the table is three columns. | `executions.go:119-124` | The issue conversation is a stub keyed by the issue |
| F11 | Chat and issue messages have different shapes. | Mail: global `seq`, objective scope, sender and recipient handles, idempotency key, digest. Chat: per-conversation `seq`, role, author, `blocks`, `error` | Their union carries about eight kind-specific nullable columns |
| F12 | Direct Chat has no participant, session ledger or turn table. It keeps a resume pointer (`last_session` JSON) and one usage row per reply. | `chat_conversations.last_session`, `chat_usage` | "No parallel chat session and turn tables" holds if Chat stays that way |
| F13 | `working_projects` is 1:1 with `projects` (9 of 9). | Same primary key | Safe merge; avoids rebuilding the referenced `projects` table |
| F14 | Role skill exclusions are always read and replaced as a set per (role, harness). 24 rows: Developer, Lead, Reviewer, each 8 for CLAUDE; none for CODEX. | `role_skill_preferences.go`, the Team UI | A per-role JSON set loses no query |
| F15 | The legacy browser import is guarded by `desktop_imports` (3 rows, all done); `AcceptsBrowserImport` is still called at startup. | `main.ts:23`, `issues.go:43-77` | Retiring the guard means retiring the importer; the Owner decides |
| F16 | Dead state remains: `wake_budget`, `wakes_used`, `notified_seq`, `persistent_sessions`; turn triggers `START` and `WAKE` (all 202 turns are `HUMAN`); the deprecated `Participant.Handle` alias. | Schema, ADR-015 | The rebuilds of the consolidation can drop them without a separate migration |
| F17 | Upgrade tests rewind `schema_migrations` and undo each migration by hand (`execfixture.BeforeTaskRemoval`). Migration 043 broke two CI shards for that reason on 2026-12-12. | PR #204 CI | The plan needs frozen upgrade fixtures before the first schema change |
| F18 | The migration backup is taken once per open, before all pending migrations (`storage.go:197-205`). | Code | A release with several steps costs one 15 MiB backup, not one per step |

## 4. Current-to-target table mapping

Classes: **SAFE** (invariants preserved, verified), **CONDITIONAL** (safe if the stated condition holds), **UNSAFE AS STATED** (an invariant breaks; smallest alternative given).

| Current | Target | Class | Why, and what must hold |
|---|---|---|---|
| `projects`, `working_projects` | `projects` | **SAFE** | F13. Add the `working_projects` columns to `projects` with `ALTER TABLE ADD COLUMN`, copy, drop `working_projects`: the table that `issues` and `chat_conversations` reference is never rebuilt. The JSON columns stay JSON (no new JSON). Issues, repositories and chat keep their foreign keys. |
| `roles`, `role_skill_preferences` | `roles` with a `skill_exclusions` JSON column `{"CLAUDE":[...],"CODEX":[...]}` | **CONDITIONAL** | F14. Condition: the refusal rule ("a saved exclusion the harness cannot enforce fails the turn") reads the same set; keep `json_valid` and a length bound. No agent-level override exists in code, so none is added. |
| `global_knowledge`, `knowledge_source` | `knowledge(kind, name, content)` with kind `DOCUMENT`, `DRAFT`, `SOURCE` | **SAFE** | The singleton source (root, repository, ref, manifest; the manifest is 13 bytes) becomes the one `SOURCE` row with a JSON `content`. `global_knowledge` has 0 rows. Roles keep `source_id`. |
| `issue_conversations`, `chat_conversations` | `conversations` with `kind` `ISSUE`, `AGENT`, `HARNESS` | **SAFE** | F10, F12. Issue conversation is keyed by the issue (UID retained); chat keeps its scope index `ifnull(agent_id,0), ifnull(harness,''), ifnull(project_id,'')` and its `last_session`. History stays continuous across retries because the key is the issue, not an attempt. No chat session or turn table is added. |
| `messages`, `chat_messages` | `messages` | **CONDITIONAL** | F11. Mail rows keep the global `seq` that read cursors use (`participants.read_seq`); chat rows take new global `seq` values in conversation order, and `chat_usage.message_id` is remapped. Condition: a `kind` discriminator (`MAIL`, `HANDOFF`, `REVIEW`, `CHAT`), partial unique indexes per kind, and Owner approval of about eight nullable kind-specific columns. Fallback: keep `chat_messages` (one more table). |
| `reviews` | `messages` of kind `REVIEW` with `verdict`, `verification` columns | **SAFE** | F3, F4. Author and turn attribution come from `from_username` and `from_turn_id`; replay safety already comes from the key `review-<id>`; the acceptance gate reads the latest `REVIEW` message instead of the latest review row. Migration: set kind and verdict on the 97 existing notice messages; refuse if any review has no message. |
| `objectives` | `executions.generation` plus `execution_participants.generation`; no table | **CONDITIONAL** | F5, F6. Highest risk. Condition: a written generation design (below), crash-window tests for accept and settle, and the MCP tool names and fields unchanged (`get_objective` stays; its `id` is derived from the execution UID and generation). Fallback: keep `objectives` renamed (one more table). |
| `participants` | `execution_participants` | **SAFE** | Rename plus `execution_id`, `generation` replacing `objective_id`; drop `notified_seq`. Keeps the per-launch snapshot of the Team agent (historical attribution). |
| `sessions` | `execution_sessions` | **SAFE** | Rename; the unique active-session-per-participant index is kept. 126 sessions are 126 participants today, but the model keeps the replacement-session case. |
| `turns`, `execution_runs` | `execution_turns` | **SAFE** | F1. Add `attempt_id` and `launch` to `turns`; re-key `execution_events` from the run integer id to the turn text id by join. Public turn IDs and token scopes are unchanged (DB-15). |
| `turn_tokens` | in memory, or three columns on `execution_turns` | **CONDITIONAL** | F2. Preferred: an in-memory digest registry; validity still comes from the database state, and a restart already revokes every token. Alternative with no behavior change: `token_sha256`, `token_expires_at`, `token_revoked_at` on the turn. |
| `delivery_groups`, `repository_deliveries`, `delivery_gates`, `delivery_operations`, `delivery_events` | `deliveries`, `delivery_events` | **UNSAFE AS STATED** for two tables | F7 to F9. Folding the group into repository rows duplicates policy, plan, authorization and acceptance on every row. Smallest alternative (three tables): keep the group row, merge the repository row's gates and operations into it as JSON maps keyed by kind (at most five entries, atomic with the row's version check), and keep `delivery_events`. |
| `usage_records`, `chat_usage` | `usage` | **SAFE** | A subject of exactly one of `turn_id` or `message_id` (CHECK); the two unique keys become partial unique indexes; unknown stays NULL (ADR-006). |
| `desktop_settings`, `desktop_preferences`, `harness_settings` | `settings(key, value, updated_at)` | **CONDITIONAL** | Condition: a closed key set enforced by CHECK, enum values validated by CHECK where the old table had them (`WARN`/`HARD`, `NATIVE`/`LEAN`, `MANIFEST_FIRST`/`FULL_BOOTSTRAP`, budget at least 0), multi-key updates in one transaction. |
| `desktop_imports` | retired | **CONDITIONAL** | F15. Owner decision D5. |
| `agents`, `issues`, `issue_comments`, `issue_activities`, `repositories`, `project_repositories`, `executions`, `execution_attempts`, `execution_events`, `message_deliveries`, `delivery_events` | unchanged | — | |

### Target table count

| Domain | Tables | Count |
|---|---|---:|
| project | projects, repositories, project_repositories | 3 |
| team | agents, roles | 2 |
| knowledge | knowledge | 1 |
| work | issues, issue_comments, issue_activities | 3 |
| collaboration | conversations, messages, message_deliveries | 3 |
| execution | executions, execution_attempts, execution_events, execution_participants, execution_sessions, execution_turns | 6 |
| delivery | deliveries (group), delivery_events (+ repository rows, see D1) | 2 to 3 |
| observability | usage | 1 |
| configuration | settings | 1 |
| **Total** | | **22 to 23** |

The recommended path is 23. With D1 accepted as two tables it is 22. With D3 and D4 declined it is 25, the ceiling; declining D2 adds columns, not a table.

### Generation design (needed by the objective mapping)

- `executions.generation INTEGER NOT NULL DEFAULT 1` increments on a fresh start; the earlier ids in the checkpoint `history` become the lower generations.
- A generation is active when it equals `executions.generation` and the execution phase is not ACCEPTED, STOPPED-for-good or FAILED-for-good; the authentication check replaces `o.status = 'ACTIVE'` with that predicate.
- Acceptance becomes one write: the execution reaches ACCEPTED, its sessions close, in the transaction that `SaveExecution` already holds. `AcceptObjective`, `ObjectiveStatus` and the retry in `settleAccepted` go away.
- ASSUMPTION: the derived predicate covers every state the 32 ACTIVE objectives are in (IN_REVIEW, STOPPED, FAILED). It must be checked against each phase before implementation.

## 5. Column-level disposition (changed tables only)

| Current column | Disposition |
|---|---|
| `working_projects.project_id` | Becomes `projects.id` (same key). |
| `working_projects.default_repository_id, issue_prefix, knowledge, profile, sources, tools, environments, delivery_policy, delivery_dependencies` | MOVE to `projects`, same names, same CHECKs. |
| `role_skill_preferences.(role_name, harness, skill_name)` | MOVE to `roles.skill_exclusions` (`role_name` is the row, `harness` the object key, `skill_name` the array item). |
| `knowledge_source.(root, repository, ref, manifest)` | MOVE into the `SOURCE` row's `content` JSON; `id = 1` is dropped. |
| `global_knowledge.(kind, name, content)` | KEEP as `knowledge.(kind, name, content)`; `kind` gains `SOURCE`. |
| `issue_conversations.(issue_id, uid, created_at)` | MOVE to `conversations.(issue_id, created_at)`; `uid` DERIVE (the issue UID). |
| `chat_conversations.(agent_id, harness, project_id, repository_dir, last_session, created_at, updated_at)` | KEEP in `conversations`; `kind` DERIVE from the XOR check. |
| `chat_messages.(conversation_id, role, author, body, blocks, error, created_at)` | KEEP in `messages`; `seq` per conversation is DROPPED (global `seq`); `id` is remapped for `usage.message_id`. |
| `messages.(seq, id, from_username, from_turn_id, to_username, body, body_sha256, idempotency_key, created_at, execution_attempt_id)` | KEEP; `objective_id` becomes `generation`; `issue_id` becomes `conversation_id`; `kind` added. |
| `reviews.(id, objective_id, participant_id, turn_id, verdict, summary, verification, created_at)` | `verdict`, `verification` MOVE to the message; `summary` is already the message body (verified by `ReviewNotice`); `participant_id` DERIVE from `from_username`; `objective_id` DERIVE; `id` is kept as the key suffix `review-<id>`. |
| `objectives.(id, project_id, title, description, status, created_at, updated_at)` | `id` DERIVE (execution UID and generation); `project_id`, `title`, `description` DERIVE from the issue (the frozen request in the checkpoint keeps the text of the time); `status` DERIVE; timestamps DROP. `wake_budget`, `wakes_used` DROP. |
| `participants.(id, objective_id, username, agent, role, workdir, read_seq, created_at, agent_id, agent_name, model, knowledge_root, languages, assigned, duty)` | KEEP all; `objective_id` becomes `execution_id`, `generation`; `notified_seq` DROP. |
| `sessions.*` | KEEP all. |
| `turns.*` | KEEP; `trigger` values `START` and `WAKE` DROP from the CHECK once no row holds them (all 202 are `HUMAN`). |
| `execution_runs.(attempt_id, launch)` | MOVE to `execution_turns`; `id` DROP; `turn_id` is the key. |
| `execution_events.execution_run_id` | Re-keyed to `turn_id` (text). |
| `turn_tokens.*` | In memory, or `execution_turns.token_*`. |
| `delivery_gates.*` | MOVE to `deliveries.gates` JSON on the downstream repository row. |
| `delivery_operations.*` | MOVE to `deliveries.operations` JSON keyed by kind; the key `repositoryUID:kind` is derived. |
| `usage_records.*` | KEEP; `turn_id` becomes nullable; `message_id` added. |
| `chat_usage.(message_id, provider, source, input_tokens, cache_read, cache_write, output_tokens, cost_cumulative, cost_usd_estimate, created_at)` | MOVE into `usage`; `source` keeps `ACP` and `NATIVE_CLI` (no new value is invented; the legacy runtime is removed, the CHECK value stays for rows already written). |
| `desktop_settings.(budget_cents, currency, budget_enforcement, native_profile, knowledge_loading)` | MOVE to keys; `currency` (always `USD`) and `persistent_sessions` (unused since ADR-015) DROP. |
| `desktop_preferences.SELECTED_PROJECT`, `harness_settings.(harness, executable_path)` | MOVE to keys. |

## 6. Ownership and source of truth

| Data | Owner module | Authoritative table | Derived or copied (and why) |
|---|---|---|---|
| Project, repositories | project | `projects`, `repositories`, `project_repositories` | |
| Agent, role | team | `agents`, `roles` | Per-launch agent snapshot in `execution_participants` (immutable attribution, by design) |
| Knowledge pack and global documents | knowledge | `knowledge` | |
| Requirements, assignment, board activity | work | `issues`, `issue_comments`, `issue_activities` | `issues.record` repeats several columns as JSON (status through `json_set`); out of scope, listed in section 10 |
| Conversation, messages, review evidence | collaboration | `conversations`, `messages`, `message_deliveries` | |
| Lifecycle, attempts, retry, acceptance | execution/workflow | `executions`, `execution_attempts`, `execution_events` | Issue status is written in the same transaction (the mapping `executionStatuses`) |
| Participants, native session, turns | execution/runtime | `execution_participants`, `execution_sessions`, `execution_turns` | Bootstrap in `execution_sessions.context_text` |
| Delivery plan, state, operations | delivery | `deliveries`, `delivery_events` | |
| Usage and cost | observability | `usage` | DuckDB `usage_records` duplicates it (kept out of this initiative; D7) |
| Budget, profile, loading, executables, selected project | configuration | `settings` | |

## 7. Service and model packages

### Current to target

| Current package | Content | Target |
|---|---|---|
| `service/issues` (11,099 lines) | `board.go`; `service.go`, `workflow.go`, `checkpoint.go`, `phase.go`, `dispatch.go`, `heartbeat.go`, `leases.go`, `guard.go`, `quarantine.go`, `diagnostic.go`, `evidence.go`, `summary.go`, `trace.go`, `errors.go`, `authority.go`; `budget.go`; `environment.go`, `preflight.go`, `context_builder.go`, `instructions.go`, `knowledge.go`, `profile.go`; `conversation.go`; `delivery*.go` | `work` (board); `execution/workflow` (lifecycle, checkpoint, guard, leases, evidence, trace, summary); `execution/runtime` (environment, preflight, context builder, instructions, knowledge selection, profile); `observability` (budget); `collaboration` (conversation); `execution/workflow` keeps the delivery activation calls |
| `service/core` (1,684) | `objectives.go`, `participants.go`, `turns.go`, `dispatch.go`; `messages.go`, `handoff.go`, `reviews.go`; `usage.go`, `insights.go` | `execution/runtime`; `collaboration`; `observability` |
| `service/collaboration` (696) | native turn runner | `execution/runtime` (the package name `collaboration` then belongs to messages) |
| `service/deliveries` (3,631) | | `delivery` |
| `service/team` (566) | registry | `team` |
| `service/knowledge` (1,703) | | `knowledge` |
| `service/chat` (1,616) | Direct Chat, ACP | `collaboration` |
| `service/doctor` (680) | skill, MCP, plugin discovery | `team` (role capabilities) |
| `service/tracing`, `service/tracer` (3,301) | | `observability` |
| `models/working` | Issue, Project | `work` (Issue), `project` (Project) |
| `models/coordination` | Principal, Participant, Objective, Turn, Usage, Message, Review | `execution/runtime`, `collaboration`, `observability` |
| `models/delivery`, `models/team`, `models/chat`, `models/observability`, `models/discovery` | | `delivery`, `team`, `collaboration`, `observability`, `team` |

### Dependency graph

Current (VERIFIED with `go list`, production imports only; no cycle):

```text
issues  -> core, collaboration, deliveries, knowledge, team, tracing, store, external/{agent,discovery,workspace}
core    -> store, external/agent
collaboration -> core
deliveries -> store, external/{remote,workspace}
chat    -> knowledge, external/{acpadapter,acpclient,agent,discovery}
tracer  -> issues, tracing
store/sqlite -> models/*, store
```

Target edges: `work` to `project`; `execution/workflow` to `work`, `project`, `team`, `knowledge`, `delivery`, `execution/runtime`, `collaboration`, `observability`, `configuration`; `execution/runtime` to `collaboration`, `team`, `knowledge`, `observability`; `delivery` to `project`; `collaboration` to `team`, `work`.

Cycle risks, each with the verified mechanism that avoids it:

1. **workflow and work.** Execution transitions change the issue status. Today this is one store transaction (`SaveExecution`). Keep it as a named store operation in the workflow module; `work` never imports `execution`.
2. **workflow and delivery.** Acceptance activates the delivery; delivery completion moves the issue to Done. Keep the activation inside the same store transaction; `delivery` imports no execution package, and refers to attempts by id.
3. **collaboration and runtime.** A new message wakes dispatch. The existing callback (`notifyMessage`, `ObjectiveChanged`) already inverts the dependency; keep it as an interface owned by `collaboration`.
4. **tracer and workflow.** `tracer` imports `issues` today. After the move `observability` would import `execution/workflow`; invert it with the read interface the tracer needs.

### Constraints that follow

- **One SQLite package.** Because of the transaction above, the nine ownership directories of the target tree should be file ownership inside `store/sqlite`, not nine Go packages, until a cross-domain transaction needs no more than an interface. Splitting the package now would put `SaveExecution` in three packages that cannot import each other. This is decision D6.
- **Wails namespaces.** Keep the Go package names that appear in `models.ts` (`working`, `team`, `chat`, `delivery`, `coordination`, `issues`, `knowledge`, `doctor`, `tracer`, `deliveries`) while directories move, or change the twelve importing frontend files in the same step. A package rename without that fails `npm run typecheck`.
- **MCP contract.** Tool names and field names (`get_objective`, `read_messages`, `submit_review`, `objective_id` in payloads) stay; only their storage changes.

## 8. Migration, compatibility and recovery

- **Forward-only**, one numbered migration per step, never edited after it ships. Migration 041 and 042 are the pattern: refuse and change nothing if a check fails (042 refuses when a snapshot names another agent than its participant).
- **Frozen fixtures first (F17).** Before the first schema step, generate version-43 databases from the current binary with synthetic data (a clean database, and one with executions in each phase, reviews, deliveries, chats, a fresh start) and store them under `app/tests/testdata/`. Upgrade tests then migrate a fixture instead of rewinding `schema_migrations` and undoing each migration by hand. No owner data enters the repository.
- **Per step, a migration test checks**: row counts of every history table unchanged; `PRAGMA integrity_check` ok; `foreign_key_check` empty; field-level equality for attribution fields (the check used for 042); every identifier an agent or DuckDB sees unchanged (turn id, issue UID, execution UID, attempt number); and a refusal case.
- **Backup**: the existing per-open backup (F18) covers all pending steps of a release. The retention policy, still awaiting the Owner's dry run, keeps the last N backups; the consolidation adds about one 15 MiB backup per released step set.
- **Recovery**: every step keeps `InterruptRunningTurns`, `PendingOperations` and the delivery recovery working; the existing crash tests (`TestAbruptTerminationRecovery`, the delivery recovery tests) must pass unchanged at every step. An added crash-window test covers accept and settle once objectives go (F6).
- **Clean install and upgrade**: both paths run in CI at every step (the clean install applies all migrations; the upgrade applies the fixtures).
- **Rebuilds**: use `ALTER TABLE ADD COLUMN` and `DROP COLUMN` where SQLite allows them, so tables referenced by foreign keys (`projects`, `issues`, `turns`) are not rebuilt; the one unavoidable rebuild is `execution_events` (re-key, 7,663 rows).

## 9. Risks and Owner decisions

| ID | Decision | Recommendation | If declined |
|---|---|---|---|
| D1 | Delivery in two tables or three | **Three**: keep the group row (F9), fold gates and operations into the repository row (F7, F8) | Two tables duplicate group fields on each repository row and make `delivery_events` carry mutable operation state; accepted only with a written update rule |
| D2 | Turn tokens | **In memory** (F2); fall back to turn columns if a multi-process server is planned | Three columns on `execution_turns` |
| D3 | Chat transcript in `messages` | **Merge**, after the conversation merge has shipped | Keep `chat_messages`: 24 tables |
| D4 | Eliminate `objectives` through a generation | **Approve the design** in section 4 | Keep `objectives` as `execution_generations`: plus one table |
| D5 | Retire `desktop_imports` and the browser importer | **Retire** if no install holds un-imported browser state (the owner's three imports are all done) | Keep the table and the importer |
| D6 | Directory ownership versus Go packages for the store | **Ownership by file inside one package** (section 7) | Nine packages need a shared transaction abstraction, which the mandate forbids |
| D7 | DuckDB `usage_records` and `configuration_snapshots` duplicates | **Out of this initiative**; record as follow-up | |

Other risks: the objective mapping is the only change that touches authentication and acceptance (mitigation: last in its group, behind characterization tests); the `messages` union keeps sparse columns (mitigation: `kind` CHECKs per kind); moving packages churns imports (mitigation: structural moves separate from schema changes); any step in flight while PR #204 is unmerged would conflict with migration 043 (mitigation: start after PR #204 merges).

## 10. Complexity removed beyond the table count

| Item | Before | After |
|---|---|---|
| Tables in the authentication join | 5 (`turn_tokens`, `turns`, `sessions`, `participants`, `objectives`) | 3 to 4 (`execution_turns`, `execution_sessions`, `execution_participants`, and `executions` for the generation) |
| Places that hold one review | 2 (`reviews` row, notice message) | 1 (the message) |
| Handoff detection | `LIKE 'handoff-%'` on a key | `kind = 'HANDOFF'` |
| Lifecycle write steps at acceptance | 2 stores, with retry logic (`AcceptObjective`, `ObjectiveStatus`, `settleAccepted`) | 1 transaction |
| Conversation concepts | 2 (`issue_conversations`, `chat_conversations`) | 1 |
| Dead columns, values and aliases | `wake_budget`, `wakes_used`, `notified_seq`, `persistent_sessions`, `START`/`WAKE`, `Participant.Handle` | removed |
| Rewound-migration test helpers | grows with every migration | none (frozen fixtures) |

Not addressed here, recorded for later: `issues.record` JSON repeating columns; the execution checkpoint JSON (63 KiB average); the DuckDB duplicates; the issue status represented in four places (`issues.status`, `issues.record`, `executions.phase`, `execution_attempts.status`) tied by `executionStatuses`.

## 11. Implementation plan

Each step is a separate pull request, structural moves apart from schema changes, with its migration test and the unchanged suite green. Table counts assume the recommended decisions (23).

| Step | Change | Tables after | Acceptance criteria (measurable) |
|---|---|---:|---|
| 0 | Frozen fixtures, characterization tests for the invariants of the brief, baseline numbers (38 tables, join counts) | 38 | Fixtures migrate on current code; each invariant has a named test |
| 1 | `usage` (absorbs `chat_usage`) | 37 | Row counts equal; chat cost deltas unchanged; Usage page identical on the fixture |
| 2 | `settings`; retire `desktop_imports` (D5) | 34 | Budget, profile and loading read back unchanged; the closed key set refuses an unknown key |
| 3 | `projects` (absorbs `working_projects`) | 33 | 9 of 9 projects with every column equal; `issues` rows untouched |
| 4 | `roles.skill_exclusions` | 32 | 24 exclusions equal; Codex refusal unchanged |
| 5 | `knowledge` | 31 | Source and documents read back; role import unchanged |
| 6 | `execution_turns` (turn, run, event re-key); `execution_participants` and `execution_sessions` renames | 30 | 202 of 202 turns with attempt and launch; 7,663 of 7,663 events resolve; public ids unchanged |
| 7 | Tokens (D2) | 29 | Authentication rejects revoked, expired and restarted tokens; the 5-table join is gone |
| 8 | Reviews into messages; `kind` for handoff | 28 | 97 of 97 reviews map; the acceptance gate returns the same verdicts on the fixture |
| 9 | `conversations` | 27 | One conversation per issue across a fresh start; 9 chat scopes unchanged |
| 10 | Chat messages into `messages` (D3) | 26 | 84 of 84 messages and their usage rows remapped; mail cursors unchanged |
| 11 | Generation in place of objectives (D4) | 25 | Crash-window tests for accept and settle pass; 69 objectives map to generations; MCP contract tests unchanged |
| 12 | Delivery: gates and operations into the repository row (D1) | 23 | 22 repositories and 22 operations equal; idempotency key `repositoryUID:kind` replays; crash recovery tests unchanged |
| 13 | Package and model moves, one module per pull request, in the order project, team, knowledge, work, collaboration, delivery, observability, configuration, then execution | 23 | `go list` shows no cycle; `npm run typecheck` passes; no Wails namespace renamed |

Steps 1 to 5 are independent and can run in parallel. Steps 6 to 12 are ordered. Step 13 can start for modules whose tables are done.

Cost: steps 0 to 12 touch about 7,800 lines of store code and 3,400 of the core and issues services; the recommended order puts the lowest-risk changes first and the objective and delivery changes last.

## 12. Verified findings and assumptions

**Verified:** sections 2, 3 and the class of each mapping come from code and from the owner's database at version 43 (counts above).

**Assumptions (not verified; to be closed in step 0 or before the step that needs them):**

1. The derived generation predicate covers every phase of the 32 ACTIVE objectives (D4).
2. No install other than the owner's holds un-imported browser state (D5).
3. The embedded MCP server has one process and one lifetime; verified for today's `cmd` wiring, not for any future extension (D2).
4. A fresh-start generation can be reproduced from the checkpoint `history` for all 12 abandoned objectives; counted, not replayed.
5. Savings in lines of code are not estimated; only structural counts are given.

**Limits:** no native, paid or authenticated run was made; the app was stopped during the read, so no live-app behavior was observed; the DuckDB store was read from its migrations only.

## 13. GO / NO-GO

**GO for implementation of steps 0 to 5 and 8 immediately after PR #204 merges and the Owner answers D1, D2, D5 and D6.** Steps 6, 7, 9 and 10 follow with D2 and D3. Step 11 (objectives) and step 12 (delivery) need D4 and D1 and start only after the earlier steps have shipped and their crash tests are green.

**NO-GO** for an immediate 22-table schema in one change: the delivery merge as stated breaks an invariant, and the messages and objectives merges change a crash window or add sparse columns unless the conditions in section 4 are met.
