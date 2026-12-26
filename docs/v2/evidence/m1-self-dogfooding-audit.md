# M1 self-dogfooding audit (started 2026-12-23)

Status words: **PASS** (ran, with evidence), **FAIL**, **BLOCKED** (could not run, reason given), **NOT RUN**. Nothing here claims a result that was not observed. Metrics that Antra does not expose to the Lead are marked NOT OBSERVED.

- **Repository / branch / PR:** `anvh2/agentic-engineering`, `hardening/m1-alpha3`, PR #220. Code under audit: `d2d6fb14` (docs-only on top of `76253c3d`).
- **Lead:** alex (Claude), working through the Antra CLI (`antra unknown (go1.26.12)`, see DG-03).
- **State of this document:** planning phase complete; no issue execution has started yet. Sections 4 to 6 are filled when the Owner starts executions.

## 1. Antra inventory (from the CLI, 2026-12-23)

| Item | Observed |
|---|---|
| Project | `AEP` Agentic Engineering (id 1), repositories `agentic-engineering`, `agent-dock` |
| Agents | alex Lead CLAUDE, andrew Developer CLAUDE, henry Developer CODEX, matthew Reviewer CODEX, edward Reviewer CLAUDE (all ACTIVE) |
| Roles | Architect, Developer, Lead, Reviewer |
| Existing related issues | AEP-21 (Claude crash usage), AEP-22 (budget stop display), AEP-23 (evidence row identity), AEP-24..27 (simplification, AEP-27 shared worktree), AEP-19 (verification scope) |
| Knowledge for Lead | engineering-knowledge 1.0.0, revision `4a278a7f1ee2`, 5 required documents, all approved |

## 2. Issues created

All issues: project AEP, repository `agentic-engineering` only, base branch `hardening/m1-alpha3`, `ISOLATED` worktree, `NO_COMMITS` (CLI default, `app/internal/handler/cli/create.go:120-121`). Each description carries the objective, the source to start from, a numbered scope, acceptance criteria, the files that may change and a shared rules block (no native inference, no full suites, `qarepro` build tag for unfixed reproductions, finding format, handoff contents).

| Issue | Id | Title | Priority | Developer | Reviewer | Wave | Depends on | Finding prefix |
|---|---|---|---|---|---|---|---|---|
| AEP-32 | 76 | [QA][01] Runtime Safety & Execution Lifecycle | URGENT | andrew (Claude) | matthew (Codex) | 1 | none | QA1- |
| AEP-33 | 77 | [QA][02] Data Integrity & Crash Recovery | URGENT | henry (Codex) | edward (Claude) | 1 | none | QA2- |
| AEP-36 | 80 | [QA][05] Workspace & Resource Efficiency | HIGH | andrew (Claude) | edward (Claude) | 1 | none | QA5- |
| AEP-34 | 78 | [QA][03] Agent Collaboration & Delivery | HIGH | andrew (Claude) | matthew (Codex) | 2 | AEP-32 in review (shared `app/tests/execution`) | QA3- |
| AEP-35 | 79 | [QA][04] Context Efficiency & Engineering Knowledge | MEDIUM | henry (Codex) | edward (Claude) | 2 | none (low risk, measurement only) | QA4- |

Plan comments: AEP-32 #31, AEP-33 #32, AEP-36 #33, AEP-34 #34, AEP-35 #35. These are **not delivered** to the executions (DG-10), so the coordination rules were moved into the descriptions before any start (AEP-32 v3, AEP-33 v3, AEP-36 v3, AEP-34 v4, AEP-35 v3). AEP-32 gained scope point 9 (DG-09).

Assignment rationale: process, PTY and signal tests (AEP-32, AEP-36) go to the Claude developer because earlier benchmarks (AEP-12..15) showed Codex sandbox limits around Git and processes; store tests (AEP-33) are sandbox-friendly and go to Codex. Every review is by a different agent from the developer. andrew runs two executions at once in wave 1 (AEP-32 and AEP-36), which also tests per-execution isolation for one agent identity (leases are per participant, `app/internal/service/execution/runtime/turns.go:45-118`).

File-scope separation in wave 1: AEP-32 tests execution, chat and ACP packages; AEP-33 store, stress and recovery; AEP-36 project, terminal, desktop handler and workspace. Shared only through `app/tests/qa`, where each adds new files named by finding ID.

## 3. Execution plan and Owner actions

1. **Pre-start checks, answered by the Lead from a read-only settings read:** budget `WARN`, 300 cents USD per issue (so Codex turns are not refused; HARD would refuse them, A-06); native profile `NATIVE`; knowledge loading `MANIFEST_FIRST`. Per-agent concurrency: leases are per participant per execution, so andrew can run AEP-32 and AEP-36 at once.
2. **Owner starts wave 1**: AEP-32, AEP-33, AEP-36 (the CLI has no start command, DG-01).
3. Lead monitors through `antra issue get` (status and comments only) and asks the Owner for execution IDs, usage, turns and worktree paths from Session Monitor / Executions.
4. When wave 1 is stable (no uncontrolled inference, corruption or resource violation): Owner starts AEP-35, then AEP-34 once AEP-32 is IN_REVIEW.
5. Before any delivery: the Lead runs one serial `go test -race ./...` in `app` after the frontend build, on the integrated result.
6. Human acceptance and any push or PR stay with the Owner.

Stop conditions: any uncontrolled inference, data corruption, resource safety violation, or quota below 20 % when it can be observed. No automatic resume after a quota reset.

### 3.1 Lead monitoring method

- Official interfaces checked: the CLI socket routes mirror the client exactly (`app/internal/handler/cli/server.go:184-195`); the embedded MCP server accepts only per-turn tokens of executing agents (`app/internal/handler/mcp/server.go:49-56`); `StartIssue` and `StopIssue` exist only as Wails desktop bindings (`app/internal/handler/desktop/issues.go:67`, `app/frontend/src/services/issue-runtime.ts:79`). None is usable by the Lead to start, stop or read executions.
- Evidence is therefore collected read-only: `sqlite3 -readonly "file:<data dir>/collaboration.sqlite?mode=ro"` for execution, attempt, participant, turn and usage rows (identifiers and aggregates only; no prompts, final text or settings values other than budget, profile and knowledge mode), `antra.log`, `git worktree list`, and the process tree under the Antra app. Nothing is written. Scripts: `status.sh` (snapshot) and `watch.sh` (change feed, 15 s poll); their queries are reproduced in the appendix when the audit closes.
- Baseline before wave 1 (21:50 +07:00): Antra PID 45276 (under `wails dev`), process watcher 45295, and one ACP adapter pair (49425 `claude-agent-acp`, 49429 `claude`) that is the Lead's own chat session.

## 4. Execution records

| Issue | Execution id | Start / end | Duration | Turns | Tokens (reported) | Cost (reported) | Retries | Worktree | Review verdict | Owner interventions |
|---|---|---|---|---|---|---|---|---|---|---|
| AEP-32 | NOT RUN | | | | | | | | | |
| AEP-33 | NOT RUN | | | | | | | | | |
| AEP-36 | NOT RUN | | | | | | | | | |
| AEP-34 | NOT RUN | | | | | | | | | |
| AEP-35 | NOT RUN | | | | | | | | | |

## 5. Findings

### 5.1 Antra bugs

None confirmed yet.

### 5.2 Bugs found while testing Antra (QA1- to QA5-)

NOT RUN.

### 5.3 Dogfooding observations so far (agent workflow, usability, architecture)

| ID | Sev | Class | Observation | Evidence |
|---|---|---|---|---|
| DG-01 | P1 | Architecture / usability gap | The Lead cannot start, stop, list or inspect executions. The CLI has `issue`, `project`, `agent`, `role`, `knowledge`, `version` only; `issue assign` says "starting work stays a separate step". So the Lead cannot collect execution IDs, turns, tokens, cost, retries or worktree paths, and every Start and Stop needs the Owner. Starting being an Owner action is a deliberate governance boundary; the missing **read-only** execution view is the gap. | `antra --help`, `antra issue --help`, `antra issue assign --help` (2026-12-23) |
| DG-02 | P2 | Usability gap | `issue create` and `issue update` cannot set workspace, commit or delivery policy; CLI-created issues are always `ISOLATED` + `NO_COMMITS`. Safe default; an issue that tests a delivery policy needs the Owner's UI. | `app/internal/handler/cli/create.go:120-121`, `antra issue create --help` |
| DG-03 | P3 | Build observation | `antra version` prints `unknown`: the CLI on PATH links to the unstamped `wails dev` build `app/build/bin/Antra.app`. Hypothesis: dev builds skip `tools/ldflags.sh`. Not a release-artifact defect. | `which antra`, `ls -la` of the link, `antra version` |
| DG-04 | P2 | Workflow limitation | Open issues AEP-21 and AEP-27 cite `app/internal/service/issues/workflow.go`, `.../issues/checkpoint.go`, `app/internal/service/core/turns.go`, `.../core/usage.go`, all removed by the service-module refactor. Nothing flags stale source references in issue text, and an executing agent gets them as its brief. | `antra issue get AEP-21`, `antra issue get AEP-27`; path check on `d2d6fb14` |
| DG-05 | Info | Context efficiency | With `--json`, `issue create` returns the full issue including the description: 37.5 KB for five creates, all already known to the caller. The Lead chose `--json`; the plain output was not tried, so this is a note for agent prompts (prefer plain output), not a defect. | CLI output of the create calls |
| DG-06 | Info | PASS | Create, update with optimistic `--version`, assign with reviewer, and idempotent comments worked on the first try. Five issues created and assigned in four CLI calls. | AEP-32..36; AEP-34 version 1 to 2 |
| DG-07 | Info | Known limit C-05 | Executing agents have no Antra CLI, so cross-issue coordination (AEP-32 and AEP-34) depends on Lead comments delivered as unread comments. | Decision C-05 |
| DG-09 | P2 | Possible Antra bug (HYPOTHESIS) | `antra issue update --status IN_PROGRESS` on a TODO issue appears allowed (`store/sqlite/issues.go:19-25` permits TODO to IN_PROGRESS; only IN_REVIEW and DONE are runtime-owned, `issues.go:297-299`; CLI help says the runtime owns IN_PROGRESS), but only `StartIssue` creates an execution. The board could show In Progress with no execution. Not tried on a real issue; verification is AEP-32 point 9. | Code reading at `d2d6fb14` |
| DG-10 | P1 | Workflow limitation (CONFIRMED in code) | Lead comments made through the CLI are recorded but never delivered to the execution's agents (`workflow/comment.go:93-97`: only `ActorHuman` comments are delivered). With DG-01 this means a Lead agent has no channel into a running execution: it cannot unblock, redirect or answer a Developer or Reviewer. Only the description, read at start, carries the Lead's brief. The governance intent (agents never speak as the Director) is sound; a separate, clearly labelled Lead-to-execution channel is missing. | `app/internal/service/execution/workflow/comment.go:93-97` |
| DG-11 | P3 | Observability | CLI request log lines carry `agent=""` while `agent_id=1`: the username is not resolved into the log field. | `antra.log` lines 21:37-21:41 on 2026-12-23 |
| DG-12 | P1 | Safety / control gap | The Lead cannot stop an execution. Every stop condition of this campaign (uncontrolled inference, corruption, resource violation) needs the Owner to press Stop. The Lead can only detect and ask. | Same as DG-01 |
| DG-08 | Info | Resource observation | `git worktree list` shows five prunable worktree entries from earlier executions (`ae-aep-29`, `ae-aep-30` x2, `ae-aep-31`, `pr203-handbook-review`). Left untouched; input for AEP-36 point 2. | `git worktree list` on 2026-12-23 |

### 5.4 Resource and context efficiency findings

NOT RUN (AEP-35, AEP-36).

## 6. Status matrix

| Area | Status | Evidence |
|---|---|---|
| Issue creation and assignment through Antra | PASS | Section 2, DG-06 |
| Agent receives enough context | NOT RUN | |
| Parallel execution stability | NOT RUN | |
| Correct repository and worktree per agent | NOT RUN | |
| Reviewer receives handoff and test evidence | NOT RUN | |
| Token and cost attribution | NOT RUN | |
| Session Monitor reflects real state | NOT RUN | |
| Owner can observe, control and stop each execution | NOT RUN | |
| Delivery after review | NOT RUN | |
| Steps that force leaving Antra | Partial: execution start, stop and metrics need the Owner's UI (DG-01) | |

## 7. Prioritized backlog (preliminary)

1. DG-01, DG-10, DG-12: a read-only `antra execution list|get` (status, turns, reported usage, worktree, verdict) for the Lead's grant. Needs Owner design approval; no Start from the CLI unless the Owner decides otherwise. Decide whether a Lead may Stop an execution it coordinates and whether a labelled Lead message (not the Director's) may reach an execution.
2. DG-04: flag issue descriptions whose cited paths no longer exist at the base branch (or have the Lead refresh AEP-21 and AEP-27).
3. DG-02: policy flags on `issue create`/`update`, limited to what the UI already allows (`service/work/issues.go` `allows`).

QA backlog items will be added from the AEP-32..36 findings.
