# System baseline

Status: 2026-12-13, PR #207, SQLite schema version 50. This is the authoritative description of the architecture as implemented. Decisions and their reasons are in [decisions.md](../v2/decisions.md); dated history is in [PROGRESS.md](../v2/PROGRESS.md); measurements are traced to [evidence](../v2/evidence/README.md).

## 1. Principle

Agents own judgment. Antra owns orchestration, isolation, governance, observability and delivery.

- Native Claude Code and Codex harnesses keep their own tools, sandbox, permissions, skills, sessions and context management.
- The runtime adds six MCP tools, prepares isolated worktrees and scoped knowledge, observes the native stream and enforces the human boundaries: independent review, budgets and Director acceptance.
- The runtime does not judge the work. It does not parse acceptance criteria or verify outcomes itself.

## 2. Components

One Go process (Wails UI, services, SQLite, DuckDB, embedded MCP) plus one native process per running turn and one watcher process.

```
Wails UI (React) ──bindings──▶ cmd ──▶ handler/desktop ──▶ service/* ──▶ store/sqlite (authoritative)
                                                    │                └──▶ store/duckdb (observability)
native turn ──MCP (loopback, per-turn bearer)──▶ handler/mcp ──▶ service/execution/runtime, service/collaboration
native turn ──OTLP (loopback, Claude only)──────▶ handler/otlp ──▶ service/observability/tracing
service/execution/runtime ──▶ external/agent (launch, observe, process tree) ──▶ claude -p / codex exec
service/collaboration/chat ──▶ external/acpclient (pooled ACP adapters) ──▶ Director chat
```

| Layer | Packages under `app/internal` | Owns |
|---|---|---|
| Entry | `app/main.go`, `cmd` | Composition, startup and shutdown, Wails bindings (7 objects, 108 methods), the process watcher mode |
| Handlers | `handler/desktop`, `handler/mcp`, `handler/otlp` | Adapting Wails, MCP and OTLP to services; coalesced issue notifications |
| Project | `service/project` | Projects, repositories and their configuration |
| Repository Intelligence | `service/repository` | The repository map and one-shot code navigation behind `antra repo`. It runs in the caller's shell, uses no store and keeps no index |
| Team | `service/team`, `team/doctor` | The agent registry, roles, native capability diagnostics |
| Knowledge | `service/knowledge` | The knowledge library, selection and materialization |
| Work | `service/work` | Issues, the board, assignment, comments and activity |
| Collaboration | `service/collaboration`, `collaboration/chat` | Mail, handoffs and reviews behind MCP; the issue conversation; Director chat (ACP) |
| Execution | `service/execution/workflow` | The issue workflow: phases, attempts, retry and fresh start, leases, checkpoints, recovery, review rounds, delivery activation |
| | `service/execution/runtime`, `runtime/environment` | One native turn: environment checks, context and launch preparation, participants, sessions, turns, turn credentials |
| Delivery | `service/delivery` | Delivery plans, the per-repository engine (commit, push, draft pull request), recovery |
| Observability | `service/observability`, `observability/{budget,tracing,tracer}` | Usage, the budget policy, recording and reading telemetry (DuckDB) |
| Configuration | `service/configuration` | The `settings` document: desktop settings, harness paths and the selected project |
| External | `external/agent`, `external/acpclient`, `external/acpadapter` | Native harness launch and stream decoding; ACP chat sessions |
| | `external/workspace`, `external/remote`, `external/registry`, `external/github`, `external/discovery` | Git worktrees and publishing, the hosting provider, package checks, knowledge fetch, CLI discovery |
| Store | `store`, `store/sqlite`, `store/duckdb` | Transaction contract, typed persistence, migrations |
| Shared | `pkg/*` | Error type, error catalog, IDs, build info. Contracts live in `service/<module>/api`, persisted models in `service/<module>/model`; a service reaches another domain only through them ([ADR-018](../v2/decisions.md)) |

Dependencies point inward. Handlers use service contracts. Services decide transactions through the `store` contract without SQL. Stores use the shared models and the `api` projections their contract returns, never a service; adapters use shared models only. A service imports another domain only through its `api` and `model` packages, apart from `observability/tracing` and `observability/budget`; within a domain the direction is fixed (workflow above runtime, tracer above budget). `app/tools/dependencies_test.go` enforces these rules in the normal test suite. Modules and their reasons: [ADR-018](../v2/decisions.md).

## 3. Processes and background work

| Process or worker | Lifetime | Wakes |
|---|---|---|
| Application | The desktop session | |
| Native turn (`claude -p`, `codex exec`) | One turn. Continuity is the native session ID, resumed by the next turn (ADR-015). | |
| Process watcher (same binary, watcher mode) | The application; ends native processes left by a crash (ADR-009) | Blocks on the application's exit |
| ACP adapter for Director chat | One chat conversation, ended after `AE_ACP_IDLE_TIMEOUT` of inactivity | Idle timer per conversation |
| MCP server, OTLP receiver | The application, loopback only | On request |
| Issue execution worker | One per running execution | On events |
| Heartbeat | One per running turn | Every 30 s: checkpoint if the turn made progress |
| Process tree recorder | One per native process | Periodically, while the process lives |
| Event writer, tracing recorder | The application | Only while items are pending; idle with nothing to write |
| Frontend timers | While visible | Tracer refresh every 3 s for an open attempt; knowledge playback only while its preview is shown |

## 4. Entities and states

| Entity | Holds | States |
|---|---|---|
| Issue (`issues`) | Requirements and assignment (ADR-014) | `BACKLOG`, `TODO`, `IN_PROGRESS`, `IN_REVIEW`, `DONE` |
| Execution (`executions`) | The lifecycle of an issue; the checkpoint is the durable workflow state; `generation` is the current objective and `accepted_at` closes it | Phases `PREPARING`, `IMPLEMENTING`, `REVIEWING`, `REVISING`, `RESPONDING`, `STOPPING`, `ACCEPTING`, `IN_REVIEW`, `ACCEPTED`, `STOPPED`, `INTERRUPTED`, `FAILED`; `QUARANTINED` is shown for an unreadable record and never stored |
| Attempt (`execution_attempts`) | One continuation of an execution | `IN_PROGRESS`, `IN_REVIEW`, `ACCEPTED`, `STOPPED`, `INTERRUPTED`, `FAILED` |
| Participant (`execution_participants`) | An agent's profile for one generation, duty `ASSIGNEE` or `REVIEWER` | |
| Session (`execution_sessions`) | A native session and its exact bootstrap | `ACTIVE`, `CLOSED`, `FAILED` |
| Turn (`execution_turns`) | One native run of an attempt, its launch metadata | `RUNNING`, `SUCCEEDED`, `FAILED`, `INTERRUPTED`; trigger `START` or `HUMAN` (`WAKE` is historical) |
| Conversation (`conversations`, `messages`) | One per issue across attempts and generations, one per agent or harness and project for Director chat; the mail, handoffs, review verdicts and chat transcript of its scope | `ref_source` `ISSUE`, `AGENT`, `HARNESS`; message types `MAIL`, `HANDOFF`, `REVIEW`, `DIRECTOR`, `AGENT`, `SYSTEM` |
| Delivery (`deliveries`, `delivery_repositories`, `delivery_events`) | Publishing an accepted change: a delivery, one row per changed repository with its idempotent operation ledger as JSON, and the history. It ends at the draft pull request; GitHub owns review, checks and merge | Group `PENDING` to `COMPLETED`, `PARTIAL_SUCCESS`, `BLOCKED`, `FAILED`; repository `PENDING`, `PREPARING`, `COMMITTING`, `PUSHING` to `COMPLETED`, `BLOCKED`, `FAILED` |

Boundaries that stay enforced:

- Only the Director accepts. Acceptance requires the latest independent approval and unchanged trees.
- Agents receive a per-turn credential, scoped to the generation, held in memory and revoked at the end of the turn.
- A worktree has one holder. A run takes leases and releases them on exit, and a surviving process blocks reuse.
- Budgets stop a turn. A second rejection of unchanged content escalates to the Director.
- **Escalation is not failure (ADR-016).** An escalation still ends the attempt in phase `FAILED`, but its cause is `ESCALATION`. That covers a `BLOCKED:` handoff and a reviewer who keeps a finding the assignee disputed. Such an attempt is listed in `escalatedAttempts` and is not counted toward the three-attempt retry limit. It resumes only after the Director comments to an agent, and it resumes the same worktree and native sessions with the rounds, spend and history it already had. An unchanged resubmission without a dispute, exhausted rounds and runtime errors remain failures and count.
- **Observed checks outrank reported ones (ADR-020).** The runtime derives the state of the tests (`PASSED`, `FAILED`, `STALE`, `MISSING`, `UNKNOWN`) from its own record of the commands and gives it to every review turn and to the Owner. No agent text changes it.
- **An interruption is not a failed attempt (ADR-019).** A Stop, an application exit, a provider limit (`PROVIDER_LIMIT`), a provider outage (`PROVIDER_ERROR`) and an attempt in which no turn started are listed in `uncounted_attempt_numbers` and do not use up the retry limit. The worktree, the partial work, the session and the evidence stay. Nothing resumes without the Owner.
- **Work can change hands (ADR-019).** `Continue` starts a new execution in the worktrees of a stopped one, with the agents and the text the issue has now. `continued_from` links them; the evidence, the reviews and the spend of both count for the work. An agent that stays keeps its native session, and a new one starts from a bounded checkpoint. An agent who implemented part of the work cannot review it.
- **Change notifications are hints.** `workflow.Service` calls `Notify(issueID)` after the state is durable. The desktop coalesces the calls and emits at most one batch per 200 ms. A consumer re-reads the versioned checkpoint, so a lost, duplicated or reordered notification is harmless, and on start the consumer reconciles with `List`. A second consumer wraps `Notify` in the composition root. There is no event bus.
- **Cost accounting.** Every turn records its usage, or is counted as unreported; unknown usage is never zero. Lead planning and any work that belongs to a delivery must run as such a turn. A Director chat reply and a turn record what their harness reported in the one `usage` table; DuckDB keeps the request-level telemetry.

## 5. Storage

- **SQLite** is the authority for all domain state: 28 business tables (`TestCleanInstallHasExactlyTheBusinessTables`), migrations 001 to 064. Migration 060 adds the project documents: `documents`, append-only `document_revisions` and `document_links` (ADR-022); 061 adds a plan's `follow_ups` (ADR-024); 062 adds the append-only `evidence` table, the `REPORT` document type with `documents.plan_id`, and `document_revisions.subject` (AEP-PLAN-3); 063 adds `objectives` and the append-only `objective_events`, gives issues their objective, approval and dependencies, and makes a plan a document of its objective (ADR-027). 064 adds `documents.supersedes_id` and a derived section index, `memory_sections` with the FTS5 table `memory_text`, that can be rebuilt at any time (ADR-028).
  - WAL with full synchronization, eight open connections, 10 s lock wait.
  - `journal_size_limit` keeps the WAL at 4 MiB after a checkpoint.
  - Migrations are forward-only, checksummed, preceded by a backup, and a build refuses a newer schema.
  - Inventory and classification: [SQLite architecture](../v2/sqlite-architecture.md).
- **DuckDB** holds observability only: traces, spans, requests, tool calls, usage copies. It is never read for a domain decision. Its optimization is deferred; the measured inputs are in section 7 of the SQLite document.
- **Files** under the data directory: process records, the watcher log, native event evidence and pre-migration backups.

### Persistence conventions

Owner decision, 2026-12-13. They apply to every module and to agents that change the store.

- **Query sets first.** A table is a struct in `<module>/model/record.go` marked `// gen:qs`, with its query set generated by `go generate` (`go tool goqueryset`). Never write or edit generated code by hand; `autogenerated_record.gen.go` must reproduce exactly. Use the query set for the reads, inserts, updates and deletes it expresses clearly.
- **Raw SQL when it is clearer or cheaper.** Use it for joins, CTEs and aggregates; an insert that is guarded or takes a computed value from other rows (`INSERT … SELECT`, `max(seq) + 1`); an update that computes from the stored row (`version = version + 1`, `MAX(read_seq, ?)`) or edits a JSON document in place (`json_set`); a read that must cut or project columns in the database (a chat recollection never loads a message's blocks). The statement and the function name carry the reason; comments are not used to explain it.
- **JSON columns and polymorphic references are not a reason for raw SQL.** A JSON column is a `string` field the store encodes; a polymorphic reference is two columns the query set filters on.
- **One canonical persisted model per entity, named by the entity.** `<module>/model` holds the table structs and the persisted state types (enums, typed JSON payloads) and nothing else: `collaboration.Conversation`, `collaboration.Message`, `observability.Usage`, `work.Issue`, `delivery.Delivery`. No `Record`, `Row`, `Entity` or other suffix, and no second struct that mirrors a table for the ORM, the store or a service.
- **Projections live in `<module>/api`, store commands in `store`.** A type that differs from the table in semantics or representation (a decoded JSON column, a timestamp as `time.Time` where the table keeps RFC3339 text, foreign keys resolved to public IDs, a join or aggregate) is an `api` type named after what it is (`work/api.Issue`, `collaboration/api.Message`, `runtime/api.Participant`, `observability/api.TurnUsageSummary`). A parameter object only the service and the store share (`store.MessageInsert`, `store.TurnStart`, `store.Change`, `store.ExecutionCheckpoint`) lives next to the store interface that takes it. A package-local type stays in the package that uses it.
- **No mirrors, no compatibility aliases.** A domain struct whose fields equal a table's is the table's model (`workflow/model.ExecutionEvent`, `observability/model.Usage`); the mapping layer that copied between them is gone. A store function that only converts, and an alias that re-exports a type, are removed.
- **The store owns the connection and every transaction.** GORM only builds statements (`store/sqlite/orm.go`): `s.orm` runs on the store's own connection or transaction, and `bind(tx)` binds a query set to a transaction. Transaction boundaries, atomicity, idempotency and database constraints do not change with the way a statement is written.
- **Migrations are the schema.** SQL migrations stay authoritative and checksummed. There is no `AutoMigrate`.
- **Pick by clarity, not by a quota.** The aim is consistency, maintainability and type safety, not fewer lines or a share of query-set calls.

## 6. Interfaces and configuration

- **MCP tools (6):** `send_message`, `read_messages`, `get_objective`, `submit_review`, and the read-only `search_context` and `read_context` over the Project Memory of the issue's project (ADR-028). A Codex Direct Chat gets those two only, with a credential of its conversation that ends with the native session. `AE_CONTEXT_TURN_BYTES` (default 64 KiB) caps what they return in one execution turn; a chat is only warned. Streamable HTTP on loopback, stateless JSON, per-turn bearer.
- **Wails bindings:** `AgentConnection`, `DeliveryRuntime`, `ExecutionTracer`, `HarnessConsole`, `IssueRuntime`, `KnowledgeSource`, `ProjectDocuments`, `ProjectObjectives`. A binding test fixes the set.
- **Objectives and documents in the antra CLI (ADR-027):** `antra objective list|get|status` and `antra documents list|search|get|history|create|update|templates` for every agent of the grant project; `antra objective create|update|link|attach|pause|stop|resume`, `antra issue create --objective`, `antra issue integrate`, `antra issue start --after-review` and `antra issue message` for the Lead, who resumes only what an agent halted. Approval, follow-ups and the primary conversation are the Owner's, in the desktop. `antra owner request` lets the Lead ask for closing issues and accepting objectives: the Owner approves one Decision card, and Antra does exactly that list once (ADR-030). `antra documents status|link|pause` are older forms of the objective commands. `antra guide` prints Antra's own playbooks without the application.
- **Repository Intelligence in the antra CLI:** `antra repo map` and `antra repo nav definition|references|implementations|symbols` need neither the application nor a token. The map reads `git ls-files` with uncommitted files; navigation runs one provider (first: `gopls`) from a registry held as data. Both are bounded in output and time and leave no daemon or index behind. The map leaves out the names the Workspace browser leaves out (`pkg/pathrules`). Native Grep, Read, `rg` and the harness's own LSP tool come first. An execution finds `antra` at the end of its PATH, without a credential, and its worktrees in `ANTRA_WORKTREES`; its `antra repo` commands appear in the trace's context discovery step (ADR-028).
- **Objective orchestration (ADR-027):** one worker in `internal/service/objective` starts the planned issues of a running objective whose dependencies are done, or reviewed and integrated, and resumes work that a restart or the provider interrupted. It never calls a model.
- **Evidence:** agents record the checks they ran, screenshots and notes for a plan, and Antra records the CI results it read itself (`antra evidence`); a record is never changed. The objective's Overview shows the latest ten with the commit and who observed each, through `ProjectDocuments.PlanEvidence`. A screenshot is listed there, not displayed; `antra evidence show --save` writes the image.
- **Primary conversation as coordination channel (ADR-024):** the objective service writes one keyed system note in an objective's primary conversation for each issue event the Lead must act on; while its follow-ups are on, the desktop gives the Lead a capped follow-up turn through the normal chat path. One chat turn runs per conversation (ADR-026): a conversation never runs two, and the Owner may chat with any agent while a Lead turn or follow-up runs. `AE_CHAT_CONCURRENCY` (default 3, 1 to 8) caps the turns running at once; a message over the cap waits in the desktop and is sent when a turn ends, and the runtime refuses a turn over the cap with a public message. `native-chat` events carry the conversation key, and Stop stops only its conversation (the Harness console keeps its per-harness turn and Stop).
- **Environment options (19,** `app/config/config.go`**):**
  - Paths and chat: `AE_DATA_DIR`, `AE_ACP_IDLE_TIMEOUT`, `AE_CHAT_TIMEOUT` (12 h, at most 24 h), `AE_CHAT_SILENCE` (30 min), `AE_CHAT_CONCURRENCY` (3, 1 to 8).
  - Turn limits: `AE_TURN_TIMEOUT`, `AE_TURN_SILENCE`, `AE_TURN_TOOL_CALLS`, `AE_TURN_REPEATED_FAILURES`.
  - Event writer: `AE_EVENT_CAPACITY`, `AE_EVENT_BATCH_SIZE`, `AE_EVENT_FLUSH_INTERVAL`.
  - Deadlines and quotas: `AE_PROBE_TIMEOUT`, `AE_MODEL_CATALOG_TIMEOUT`, `AE_WORKSPACE_COMMAND_TIMEOUT`, `AE_KNOWLEDGE_MAX_BYTES`.
  - SQLite pool: `AE_SQLITE_MAX_OPEN_CONNS`, `AE_SQLITE_MAX_IDLE_CONNS`, `AE_SQLITE_CONN_LIFETIME`. DuckDB keeps one writer connection, which its store enforces.
- **Git:** worktrees per issue and repository (ADR-012). The merge check of an isolated change uses `git merge-tree` and needs Git 2.38 or later; with older Git the status is unknown.
- **Desktop settings** live in SQLite and are edited in the UI. The `persistentSessions` setting was removed with ADR-015.

## 7. Simplification audit

| Class | Item | Evidence |
|---|---|---|
| REMOVED | Task entity, `update_task`, `tasks` table | ADR-014, migration 040 |
| REMOVED | Persistent native processes, session pool, retained leases, `persistentSessions` setting | ADR-015 |
| REMOVED | Automatic wakes and wake budgets; the reviewer verdict reminder turn | ADR-015 |
| REMOVED | Offline verification executor, `store/memory`, `sqlite.DesktopStore`, unused Codex profile recovery | No production caller |
| REMOVED | Codex telemetry profile path (orphaned profile directories on a failed cleanup) | Never enabled in production; the leak path is gone with it |
| REMOVED | `issue_conversation_objectives` | Write-only; 67 of 67 rows derivable (migration 041) |
| MERGED | Objectives into executions; turns with runs; `working_projects` into `projects`; an agent's profile copy into its columns; settings into one `settings` table; knowledge into one `knowledge` table; role skill preferences into `roles`; conversations, messages (with reviews and deliveries) and usage into `conversations`, `messages` and `usage`; delivery gates and operations into JSON columns of `delivery_repositories` | Migrations 044 to 055, [ADR-018](../v2/decisions.md) |
| KEPT SEPARATE | Delivery and its repositories; issue comments and activities; execution events | Different lifecycles or readers; see [the simplification audit](../v2/evidence/simplification-audit.md) |
| REMOVED | One-time browser import and its bindings; instruction authority ranking and other code without a production caller; `turn_tokens` | Migration 044, ADR-011 amendment |
| MOVED | Services and models into their owning modules; `issues`, `core`, `working` and `coordination` packages are gone | [ADR-018](../v2/decisions.md) |
| SIMPLIFIED | Checkpoint: context snapshots in their own column, written when they change; heartbeat 5 s to 30 s | Migration 041; recovery from `execution_events` |
| SIMPLIFIED | Event writer, tracing recorder and knowledge playback timers run only when they have work | Nine fewer application wakeups per second at idle |
| SIMPLIFIED | Documentation: 158 Markdown files to 62, of which 14 are active, 43 are dated evidence and 5 are benchmark records; V1, superseded analyses and handoffs removed (git history keeps them); dated reports moved to `docs/v2/evidence/` | This document |
| MERGED | `agent_run_snapshots`: its readers join `turns`, `sessions`, `participants`, `agents` | Field-level equivalence on 198 of 198 rows; migration 042 refuses to change any attribution; [section 5](../v2/sqlite-architecture.md#5-agent_run_snapshots-merged-migration-042) |
| KEEP | Tracer refresh (3 s, open attempts only), ACP chat pool | User-facing |
| REMOVED | Unused columns `wake_budget`, `wakes_used`, `notified_seq`, `persistent_sessions` | Dropped by the rebuilds of migrations 044 and 047 |
| REMOVED | `AE_CHAT_RUNTIME=legacy` chat path, `config.LegacyChat`, `chat.Config.Legacy`, the native JSONL parser in `stream.go`, `app/spikes/acp` and the `acp-smoke` workflow | Owner direction, 2026-12-12. The runtime was opt-in and unused by any script, CI job or benchmark, so the default ACP chat is unchanged. The gap it covered is still open: ACP chat materializes on-demand knowledge in a temporary directory outside the session working directory, and whether Claude can read it there is unverified ([#198](https://github.com/anvh2/agentic-engineering/issues/198)). |
| DEFER | DuckDB footprint (148 MiB RSS on open, 12.7 GiB default memory limit, duplicated usage) | Kept separate from SQLite by decision |
| DESIGNED, needs approval | Retention of `execution_events`, raw streams, knowledge materializations and the 13 `*.bak` backups (71.7 MiB): archive, never delete, the evidence that attribution, cost and audit need | [Retention policy](../v2/retention-policy.md); nothing deleted |

## 8. Measurements

`master` at `49ce21fa` against PR #207, measured the same way on both on 2026-12-13. Lines exclude generated Wails bindings.

| Measure | `master` | PR #207 |
|---|---:|---:|
| Go production / test lines, hand-written | 42,850 / 34,828 | 45,212 / 37,451 |
| Generated query set lines (files) | 0 (0) | 26,187 (10) |
| Largest hand-written Go production file, lines | 1,761 | 952 |
| Packages under `internal` / imports between them | 34 / 81 | 55 / 169 |
| Methods on `store` interfaces | 66 | 56 |
| SQLite business tables | 37 | 22 |
| SQLite declared / total indexes | 18 / 62 | 21 / 59 |
| SQL migration lines | 1,238 | 1,828 |
| Wails bound methods | 68 | 66 |

The measurements of lines, packages and methods were taken before the tables were split again and before migrations 048 to 051; the table and index rows are current. The schema and the store contract got smaller. The Go code did not: it has about 2,400 more hand-written production lines and 26,000 generated ones. About 900 of the hand-written lines are struct literals reflowed to one field per line, about 500 are the row types of the query sets, and the rest comes from splitting modules and their `api` packages.

Earlier measurements (processes, checkpoint size, idle wakeups) are unchanged by this PR; see git history of this file.

**Not measured:** application memory, CPU, startup time and query latency of the full desktop build.

## 9. Evidence and open items

- **Tests.** Hermetic: the unit and race suites, tagged suites (integration, agentmock, duckdbintegration) and frontend checks. No native inference was run.
- **CI.** The exact-head CI result is recorded on PR #207.
- **Settled:** the owner approved decisions D1 to D7 as implemented, and the removal of history from before executions, on 2026-12-13 ([ADR-018](../v2/decisions.md)). A trial upgrade of a copy of an existing database from version 37 passed, with rollback and restore checked ([upgrade safety](../v2/sqlite-architecture.md)).
- **Open, needs the owner:**
  - Retention: the 30-day hot window and the backup rule are approved in principle. Before any pruning the policy requires crash-safe archiving, exact knowledge reproducibility and an approved dry run ([retention policy](../v2/retention-policy.md)).
  - Whether Claude reads on-demand knowledge in an ACP chat: a stable per-conversation directory passed as `permissions.additionalDirectories` and one native check ([#198](https://github.com/anvh2/agentic-engineering/issues/198)).
  - Remaining text keys (DB-15), judged per entity and kept: business keys, the external `repositories.canonical_id`, and the identifiers the runtime hands to native processes and MCP calls (participants, sessions, turns, reviews, messages). Converting the latter means issuing a second identifier to every native process; the Owner can still ask for it.
  - Native verification of one-process-per-turn resume on an authenticated desktop (Benchmark V1.1, not started).
  - Differences from [engineering-knowledge](https://github.com/anvh2/engineering-knowledge), checked on 2026-12-13 at `4a278a7`: persisted types sit in each module's `model` package rather than one `internal/models` (owner convention); the GORM conflict clauses are package variables (GO-12); the values that remain lower or mixed case (DB-20) are the harness's and the protocol's own vocabulary or display labels, listed in [SQLite architecture](../v2/sqlite-architecture.md) section 6.
