# Runtime: how an issue is executed

Status: **Current**, checked against the code at `51554ae5` (2026-12-15). Code: `app/internal/service/execution/{workflow,runtime}`, `app/internal/external/agent`, `app/internal/handler/mcp`.

## 1. Vocabulary

| Term | Meaning | Stored in |
|---|---|---|
| Issue | The Director's requirements and assignment (an assignee and a reviewer) | `issues` |
| Execution | One run of an issue toward acceptance. An issue has many executions over time; at most one is active (not `ACCEPTED` or `CANCELLED`) | `executions` |
| Attempt | One continuation of an execution. Retry adds an attempt to the same execution | `execution_attempts` |
| Participant | An agent's frozen profile and context for one execution, duty `ASSIGNEE` or `REVIEWER` | `execution_participants` |
| Session | A native Claude or Codex session, created at native launch | `execution_sessions` |
| Turn | One native process run inside an attempt | `execution_turns` |
| Objective | The agent-facing name of the execution (MCP `get_objective`) | — |

The Developer role is the assignee, the Reviewer role is the reviewer, and the human is the Director. Roles are configurable and independent of the harness (ADR-002).

## 2. Lifecycle

```
Director: Start ─▶ PREPARING ─▶ RUNNING ──(assignee turn, final response = handoff)──▶ reviewer turn
                                  ▲                                                       │
                                  └──────── CHANGES_REQUESTED (up to 3 review rounds) ────┤
                                                                                          ▼ APPROVED
                                                         IN_REVIEW ─▶ Director: Accept ─▶ ACCEPTING ─▶ ACCEPTED ─▶ delivery
```

- **Phases** (`models.ExecutionPhase`, 10): `PREPARING`, `RUNNING`, `STOPPING`, `IN_REVIEW`, `ACCEPTING`, `ACCEPTED`, `STOPPED`, `INTERRUPTED`, `FAILED`, `CANCELLED`. Allowed transitions are the `transitions` table in `workflow/state.go`.
- **Attempt statuses** (7): `IN_PROGRESS`, `IN_REVIEW`, `ACCEPTED`, `STOPPED`, `INTERRUPTED`, `FAILED`, `CANCELLED`.
- **Issue statuses** (5): `BACKLOG`, `TODO`, `IN_PROGRESS`, `IN_REVIEW`, `DONE`. The store derives issue and attempt status when it saves an execution; the Director can also move an issue to Done by override (ADR-017).
- **Start** requires a titled issue with an assignee and a reviewer that are two different active agents.
- **Prepare** resolves the agents, checks the environment, prepares one worktree per issue and repository (shared by assignee and reviewer, ADR-012), builds each participant's context and freezes it on the participant row.
- **Handoff.** The assignee's final response is the handoff (ADR-013). A final response that starts with `BLOCKED:` is an escalation, not a handoff.
- **Review.** The reviewer inspects the snapshot in its own turn and records `APPROVED` or `CHANGES_REQUESTED` with free-text verification through `submit_review`. The runtime does not parse the verification text. A second rejection of unchanged content escalates to the Director. The default limit is 3 review rounds (`defaultMaxReviewRounds`).
- **Turn purposes** are derived from the trigger and duty: implement (`START`), review and revise (`WAKE`), respond to the Director (`HUMAN`).
- **Acceptance** requires the latest independent approval and unchanged trees, and is committed atomically; recovery returns an interrupted `ACCEPTING` to `IN_REVIEW`.
- **Retry** adds an attempt to the same execution, keeps the worktrees and resumes the native sessions; a changed model is applied, while a changed username, role, knowledge root, languages or assigned groups is refused. At most **3 attempts** count (`maxAttempts`); escalated attempts are not counted (ADR-016).
- **Start fresh** creates a new execution and, in the same transaction, cancels the old active one and its attempts. Undelivered Director messages are carried over.
- **Stop** moves a running execution through `STOPPING` to `STOPPED`.

Failure causes recorded on an execution include `OWNER_STOP`, `APPLICATION_SHUTDOWN`, `TURN_LIMIT`, `BUDGET`, `CHECKPOINT_FAILURE` and `ESCALATION`.

## 3. One native process per turn

Each turn starts a new CLI process and ends with it; continuity is the native session ID, resumed by the next turn (ADR-015). There is no session pool, no automatic wake and no reminder turn.

| Harness | Command (from `external/agent`) | Permissions |
|---|---|---|
| Claude Code | `claude -p --output-format stream-json --verbose --mcp-config <file> --allowedTools …`, `--resume <session>` for later turns, `--add-dir` for extra directories | Claude's own sandbox through `--settings` with `allowUnsandboxedCommands: false`; `--permission-mode acceptEdits` for the assignee only |
| Codex | `codex exec --json --sandbox workspace-write --cd <worktree> …`, `resume <session>` for later turns, `--add-dir` for extra directories | Codex's workspace-write sandbox |

No bypass flag is used; user hooks and deny rules still apply. Each turn gets a fresh bearer credential for the MCP endpoint (`AE_TOKEN` in its environment), held in memory and revoked at the end of the turn. Claude turns also export OTLP telemetry to the loopback receiver.

**Turn limits** (`workflow/guard.go`, overridable through `AE_TURN_*`): 60 minutes per turn, 10 minutes of silence, 200 tool calls, 3 repeated identical failures. A limit stops the turn with cause `TURN_LIMIT`; a budget stops it with `BUDGET`.

**MCP tools** (`handler/mcp/server.go`):

| Tool | Purpose |
|---|---|
| `send_message` | Persist a scoped message; returns a receipt without the body |
| `read_messages` | Read a bounded page; reading does not acknowledge or consume |
| `get_objective` | Read the objective and its participants |
| `submit_review` | Reviewer only: record the verdict and send it to the assignee |

## 4. Recovery and crash containment

- On startup, executions in `PREPARING`, `RUNNING` or `STOPPING` become `INTERRUPTED` and lose any approval; nothing is relaunched automatically. Lost usage of interrupted turns is recovered from the Claude transcript or the Codex rollout, and missing Codex commands from the rollout.
- A **process watcher** (the same binary in watcher mode, `cmd/process_watcher.go`, `external/agent/orphan_watcher.go`) ends native processes left behind when the application dies, using the records under `<data dir>/processes`.
- `runtime.lock` in the data directory keeps a second application instance off the same data.
- A surviving native process keeps its worktree lease; another run is refused until it exits.

## 5. Background work

| Worker | Lifetime | Wakes |
|---|---|---|
| Issue execution worker | One per running execution | On events |
| Native turn process | One turn | — |
| Process tree recorder | One per native process | Periodically while the process lives |
| Process watcher | The application | Blocks on the application's exit |
| ACP adapter (Director chat) | One conversation, ended after `AE_ACP_IDLE_TIMEOUT` (10 min) idle | Idle timer |
| MCP server, OTLP receiver | The application, loopback only | On request |
| Event writer (`store/events.go`), tracing recorder | The application | Only while items are pending |
| Delivery retry | Per delivery | Scheduled kick after a failure |
| Frontend timers | While visible | Tracer refresh every 3 s for an open attempt; knowledge playback only while its preview is shown |

There is no heartbeat: the execution is saved (`SaveExecution`, a version compare-and-swap) when its state changes.

## 6. Director chat

Director chat talks to the agents through ACP adapters (`claude-agent-acp` 0.115.0, pointed at the user's own `claude`; `codex-acp` 2.13.0 with Node 22.23.5), pinned in `external/acpadapter/manifest.go` and installed into `<data dir>/adapters` after the user consents in **Team > Harnesses**. Nothing is installed globally. Chat messages are stored as messages in `AGENT` or `HARNESS` conversations, and each reply records its own usage, separate from issue spend.

Harness compatibility, from the same manifest:

| Harness | Minimum CLI | Tested CLI |
|---|---|---|
| Claude Code | 2.1.328 | 2.1.332 |
| Codex | 0.172.0 | 0.174.0 |

Licensing of the adapters: [ACP adapter licences](../engineering/acp-adapter-licenses.md).

## 7. Delivery

When accepting, the Director chooses the delivery policy (the project's `delivery_policy` is the default) and whether a push is authorized: `KEEP_ISOLATED` (nothing to deliver), `EXPORT_PATCHES`, `LOCAL_COMMITS` or `PULL_REQUESTS`. The engine works per repository from an idempotent operation ledger (local commit, authorized push, draft pull request through the `gh` CLI) and can be retried without rerunning agents. A delivery ends at the draft pull request; GitHub owns review, checks and merge (ADR-018, D1).

## 8. Costs and budgets

Every turn records its usage in SQLite `usage`, or is counted as unreported; unknown usage and cost stay unknown, never zero (ADR-006). Budget enforcement reads SQLite only; DuckDB keeps request-level telemetry for the Tracer.
