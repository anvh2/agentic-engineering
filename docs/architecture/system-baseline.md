# System baseline

Status: 2026-12-12, PR #168, SQLite schema version 42. This is the authoritative description of the architecture as implemented. Decisions and their reasons are in [decisions.md](../v2/decisions.md); dated history is in [PROGRESS.md](../v2/PROGRESS.md); measurements are traced to [evidence](../v2/evidence/README.md).

## 1. Principle

Agents own judgment. Antra owns orchestration, isolation, governance, observability and delivery.

- Native Claude Code and Codex harnesses keep their own tools, sandbox, permissions, skills, sessions and context management.
- The runtime adds four MCP tools, prepares isolated worktrees and scoped knowledge, observes the native stream and enforces the human boundaries: independent review, budgets and Director acceptance.
- The runtime does not judge the work. It does not parse acceptance criteria or verify outcomes itself.

## 2. Components

One Go process (Wails UI, services, SQLite, DuckDB, embedded MCP) plus one native process per running turn and one watcher process.

```
Wails UI (React) ──bindings──▶ cmd ──▶ handler/desktop ──▶ service/* ──▶ store/sqlite (authoritative)
                                                    │                └──▶ store/duckdb (observability)
native turn ──MCP (loopback, per-turn bearer)──▶ handler/mcp ──▶ service/core
native turn ──OTLP (loopback, Claude only)──────▶ handler/otlp ──▶ service/observability/tracing
service/execution/workflow ──▶ external/agent (launch, observe, process tree) ──▶ claude -p / codex exec
service/collaboration/chat ───▶ external/acpclient (pooled ACP adapters) ──▶ Director chat
```

| Layer | Packages under `app/internal` | Owns |
|---|---|---|
| Entry | `app/main.go`, `cmd` | Composition, startup and shutdown, Wails bindings (6 objects, 68 methods), the process watcher mode |
| Handlers | `handler/desktop`, `handler/mcp`, `handler/otlp` | Adapting Wails, MCP and OTLP to services; coalesced issue notifications |
| Services (by module) | `service/execution/workflow` (Go package `issues`) | The issue workflow: phases, attempts, runs, leases, checkpoints, recovery, budgets, review rounds, delivery hand-off |
| | `service/execution/runtime` (package `collaboration`), `runtime/model` (package `coordination`) | Running one native turn: launch, stream, finish; participants, sessions, turns |
| | `service/core` | Objectives, participants, messages, reviews, turns, tokens, usage: the collaboration rules behind MCP. It still mixes three modules (runtime, collaboration, observability) and is split by the consolidation plan |
| | `service/delivery` (package `deliveries`), `delivery/model` (package `delivery`) | Delivery plans, the per-repository engine, gates, recovery |
| | `service/collaboration/chat`, `chat/model` | Director chat (ACP) and its history |
| | `service/team`, `team/model`, `team/doctor` | The Team registry and roles, their records, native capability diagnostics |
| | `service/knowledge` | Knowledge selection and materialization |
| | `service/work/model` (package `working`) | Issue and project records; the board logic is still inside the workflow package |
| | `service/observability/{tracing,tracer,model}` | Recording and reading execution telemetry (DuckDB) |
| | `service/configuration/model` (package `discovery`) | Harness discovery records |
| External | `external/agent`, `external/acpclient`, `external/acpadapter` | Native harness launch and stream decoding; ACP chat sessions |
| | `external/workspace`, `external/remote`, `external/registry`, `external/github`, `external/discovery` | Git worktrees and publishing, the hosting provider, package checks, knowledge fetch, CLI discovery |
| Store | `store`, `store/sqlite`, `store/duckdb` | Transaction contract, typed persistence, migrations |
| Utilities | `pkg/*` | Error catalog, build info, telemetry helpers. Business models live in their module (`service/<module>/model`), not in a global package |

Dependencies point inward. Handlers use service contracts. Services decide transactions through the `store` contract without SQL. Stores and adapters use shared models only. `app/tools/dependencies_test.go` enforces the package rules in the normal race suite.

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
| Delivery poll | The application | Every 15 s, for provider state that has no push channel |
| Frontend timers | While visible | Tracer refresh every 3 s for an open attempt; knowledge playback only while its preview is shown |

## 4. Entities and states

| Entity | Holds | States |
|---|---|---|
| Issue (`issues`) | Requirements and assignment (ADR-014) | `BACKLOG`, `TODO`, `IN_PROGRESS`, `IN_REVIEW`, `DONE` |
| Execution (`executions`) | The lifecycle of an issue; the checkpoint is the durable workflow state | Phases `PREPARING`, `IMPLEMENTING`, `REVIEWING`, `REVISING`, `RESPONDING`, `STOPPING`, `ACCEPTING`, `IN_REVIEW`, `ACCEPTED`, `STOPPED`, `INTERRUPTED`, `FAILED`; `QUARANTINED` is shown for an unreadable record and never stored |
| Attempt (`execution_attempts`) | One continuation of an execution | `IN_PROGRESS`, `IN_REVIEW`, `ACCEPTED`, `STOPPED`, `INTERRUPTED`, `FAILED` |
| Run (`execution_runs`) | One turn of an attempt and its immutable launch metadata | |
| Objective (`objectives`) | The authorization and collaboration scope | `ACTIVE`, `DONE`, `CANCELLED` |
| Participant (`participants`) | An agent's profile for one objective, duty `ASSIGNEE` or `REVIEWER` | |
| Session (`sessions`) | A native session and its exact bootstrap | `ACTIVE`, `CLOSED`, `FAILED` |
| Turn (`turns`) | One native run, its token and usage | `RUNNING`, `SUCCEEDED`, `FAILED`, `INTERRUPTED`; trigger `START` or `HUMAN` (`WAKE` is historical) |
| Review (`reviews`) | An independent verdict | `APPROVED`, `CHANGES_REQUESTED` |
| Delivery (`delivery_groups`, `repository_deliveries`) | Publishing an accepted change | Group `PLANNED` to `COMPLETED`, `PARTIAL_SUCCESS`, `BLOCKED`, `FAILED`; repository `PENDING` to `COMPLETED`, `BLOCKED`, `FAILED` |

Boundaries that stay enforced:

- Only the Director accepts. Acceptance requires the latest independent approval and unchanged trees.
- Agents receive a per-turn credential, scoped to the objective and revoked at the end of the turn.
- A worktree has one holder. A run takes leases and releases them on exit, and a surviving process blocks reuse.
- Budgets stop a turn. A second rejection of unchanged content escalates to the Director.
- **Escalation is not failure (ADR-016).** An escalation still ends the attempt in phase `FAILED`, but its cause is `ESCALATION`. That covers a `BLOCKED:` handoff and a reviewer who keeps a finding the assignee disputed. Such an attempt is listed in `escalatedAttempts` and is not counted toward the three-attempt retry limit. It resumes only after the Director comments to an agent, and it resumes the same worktree and native sessions with the rounds, spend and history it already had. An unchanged resubmission without a dispute, exhausted rounds and runtime errors remain failures and count.
- **Change notifications are hints.** `issues.Service` calls `Notify(issueID)` after the state is durable. The desktop coalesces the calls and emits at most one batch per 200 ms. A consumer re-reads the versioned checkpoint, so a lost, duplicated or reordered notification is harmless, and on start the consumer reconciles with `List`. A second consumer wraps `Notify` in the composition root. There is no event bus.
- **Cost accounting.** Every turn of a core objective records its usage, or is counted as unreported; unknown usage is never zero. Lead planning and any work that belongs to a delivery must run on such an objective. The Director chat records no usage yet: this is accepted temporarily and tracked separately.

## 5. Storage

- **SQLite** is the authority for all domain state: 39 tables, 18 declared indexes, migrations 001 to 042.
  - WAL with full synchronization, eight open connections, 10 s lock wait.
  - `journal_size_limit` keeps the WAL at 4 MiB after a checkpoint.
  - Migrations are forward-only, checksummed, preceded by a backup, and a build refuses a newer schema.
  - Inventory and classification: [SQLite architecture](../v2/sqlite-architecture.md).
- **DuckDB** holds observability only: traces, spans, requests, tool calls, usage copies. It is never read for a domain decision. Its optimization is deferred; the measured inputs are in section 7 of the SQLite document.
- **Files** under the data directory: process records, the watcher log, native event evidence and pre-migration backups.

## 6. Interfaces and configuration

- **MCP tools (4):** `send_message`, `read_messages`, `get_objective`, `submit_review`. Streamable HTTP on loopback, stateless JSON, per-turn bearer.
- **Wails bindings:** `AgentConnection`, `DeliveryRuntime`, `ExecutionTracer`, `HarnessConsole`, `IssueRuntime`, `KnowledgeSource`. A binding test fixes the set.
- **Environment options (14,** `app/config/config.go`**):**
  - Paths and chat: `AE_DATA_DIR`, `AE_ACP_IDLE_TIMEOUT`.
  - Turn limits: `AE_TURN_TIMEOUT`, `AE_TURN_SILENCE`, `AE_TURN_TOOL_CALLS`, `AE_TURN_REPEATED_FAILURES`.
  - Event writer: `AE_EVENT_CAPACITY`, `AE_EVENT_BATCH_SIZE`, `AE_EVENT_FLUSH_INTERVAL`.
  - Deadlines and quotas: `AE_PROBE_TIMEOUT`, `AE_MODEL_CATALOG_TIMEOUT`, `AE_WORKSPACE_COMMAND_TIMEOUT`, `AE_KNOWLEDGE_MAX_BYTES`.
- **Git:** worktrees per issue and repository (ADR-012). The merge check of an isolated change uses `git merge-tree` and needs Git 2.38 or later; with older Git the status is unknown.
- **Desktop settings** live in SQLite and are edited in the UI. The `persistentSessions` setting was removed with ADR-015.

## 7. Simplification audit, 2026-12-12

| Class | Item | Evidence |
|---|---|---|
| REMOVED | Task entity, `update_task`, `tasks` table | ADR-014, migration 040 |
| REMOVED | Persistent native processes, session pool, retained leases, `persistentSessions` setting | ADR-015 |
| REMOVED | Automatic wakes and wake budgets; the reviewer verdict reminder turn | ADR-015 |
| REMOVED | Offline verification executor, `store/memory`, `sqlite.DesktopStore`, unused Codex profile recovery | No production caller |
| REMOVED | Codex telemetry profile path (orphaned profile directories on a failed cleanup) | Never enabled in production; the leak path is gone with it |
| REMOVED | `issue_conversation_objectives` | Write-only; 67 of 67 rows derivable (migration 041) |
| SIMPLIFIED | Checkpoint: context snapshots in their own column, written when they change; heartbeat 5 s to 30 s | Migration 041; recovery from `execution_events` |
| SIMPLIFIED | Event writer, tracing recorder and knowledge playback timers run only when they have work | Nine fewer application wakeups per second at idle |
| SIMPLIFIED | Documentation: 158 Markdown files to 62, of which 14 are active, 43 are dated evidence and 5 are benchmark records; V1, superseded analyses and handoffs removed (git history keeps them); dated reports moved to `docs/v2/evidence/` | This document |
| MERGED | `agent_run_snapshots`: its readers join `turns`, `sessions`, `participants`, `agents` | Field-level equivalence on 198 of 198 rows; migration 042 refuses to change any attribution; [section 5](../v2/sqlite-architecture.md#5-agent_run_snapshots-merged-migration-042) |
| KEEP | Delivery poll (15 s), Tracer refresh (3 s, open attempts only), ACP chat pool | Provider state has no push channel; user-facing |
| KEEP | Unused columns `wake_budget`, `wakes_used`, `notified_seq`, `persistent_sessions` | Dropping them rebuilds referenced tables and saves nothing |
| REMOVED | `AE_CHAT_RUNTIME=legacy` chat path, `config.LegacyChat`, `chat.Config.Legacy`, the native JSONL parser in `stream.go`, `app/spikes/acp` and the `acp-smoke` workflow | Owner direction, 2026-12-12. The runtime was opt-in and unused by any script, CI job or benchmark, so the default ACP chat is unchanged. The gap it covered is still open: ACP chat materializes on-demand knowledge in a temporary directory outside the session working directory, and whether Claude can read it there is unverified ([#198](https://github.com/anvh2/agentic-engineering/issues/198)). |
| DEFER | DuckDB footprint (148 MiB RSS on open, 12.7 GiB default memory limit, duplicated usage) | Kept separate from SQLite by decision |
| DESIGNED, needs approval | Retention of `execution_events`, raw streams, knowledge materializations and the 13 `*.bak` backups (71.7 MiB): archive, never delete, the evidence that attribution, cost and audit need | [Retention policy](../v2/retention-policy.md); nothing deleted |

## 8. Measurements

Baseline `fbdb641` (before Task removal) against this revision. Lines exclude generated Wails bindings.

| Measure | Before | After |
|---|---:|---:|
| Go production lines | 45,429 | 39,646 (−12.7%) |
| Go test lines | 39,835 | 36,167 |
| TypeScript production / test lines | 4,689 / 546 | 4,695 / 546 |
| SQL migration lines | 1,419 | 1,506 |
| SQLite tables / indexes, owner copy at version 40 → 42 | 41 / 65 | 39 / 62 |
| SQLite tables removed since the baseline | | `tasks` (040), `issue_conversation_objectives` (041), `agent_run_snapshots` (042) |
| Execution entities with their own state | Issue, Execution, Attempt, Task, Objective, Session, Turn | Task removed |
| MCP tools | 5 | 4 |
| Environment options | 14 | 14 |
| Native processes alive between turns | None by default; with the opt-in persistent mode, up to one per active session | None |
| Checkpoint bytes, owner copy | 6.37 MB | 3.52 MB |
| Checkpoint writes per minute of progress, average / largest execution | 1.34 / 9.8 MiB | 0.12 / 1.5 MiB |
| WAL after a checkpoint | Keeps its peak (15.7 MiB observed) | At most 4 MiB |
| Idle timer wakeups per second: event writer and tracing recorder (Go) / knowledge playback (frontend) | 9 / 10 | 0 / 0 |
| Markdown files / bytes | 158 / 1.79 MB | 62 / 0.85 MB |

SQLite table counts include `schema_migrations` and `sqlite_sequence`.

**Not measured in this revision:** application memory, CPU and startup time of the full desktop build. They need the owner's app to be restarted. The SQLite open time on the owner copy is 41 ms and adds 4 MiB of RSS. DuckDB is in section 7.

## 9. Evidence and open items

- **Tests.** Hermetic: the race suite, tagged suites (integration, agentmock, duckdbintegration) and frontend checks. No native inference was run for these changes.
- **CI.** The exact-head CI result is recorded on PR #168.
- **Open, needs the owner:**
  - Retention: the 30-day hot window and the backup rule are approved in principle. Before any pruning the policy requires crash-safe archiving, exact knowledge reproducibility and an approved dry run. Nothing is pruned on PR #168 ([retention policy](../v2/retention-policy.md)).
  - Director chat usage persistence (accepted gap, [#199](https://github.com/anvh2/agentic-engineering/issues/199)).
  - Whether Claude reads on-demand knowledge in an ACP chat: a stable per-conversation directory passed as `permissions.additionalDirectories` and one native check ([#198](https://github.com/anvh2/agentic-engineering/issues/198)). The legacy chat runtime that gave the directory with `--add-dir` is removed.
  - Standards exception DB-15: the coordination tables use opaque text keys that agents see as public IDs; converting them rewrites every foreign key and issued token scope.
  - Go 1.26.12, which fixes the standard library findings of the vulnerability scan (separate branch).
  - Native verification of one-process-per-turn resume on an authenticated desktop (Benchmark V1.1, not started).
