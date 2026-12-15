# M1 runtime hardening

> **Historical** (last changed 2026-12-11). Kept as evidence; may not match `master`. Current docs: [map](../../README.md).

Follow-up to merged PR #79; tracks #78. Baseline: 23df9d05c22ffec1f7ac5920b281cd7d521b4d25. Native Claude-to-Codex collaboration was observed in AEP-01, but full task acceptance was not established. See PR #79 evidence comments and issue #78.

## Remaining scope — dependency-ordered checklist

A checked item is implemented and covered by automated evidence (unit, integration, agentmock end to end, or a build). A check is **not** native acceptance; see the evidence table for what native runs still have to confirm.

### 1. Storage foundation (P0)
- [x] M1-01: Audit/reuse Storage contracts, SQLite adapter, migrations and transaction boundaries.
- [x] M1-02: Persist canonical Team Agent Registry and immutable run configuration snapshots.
- [x] M1-03: Persist issues, lifecycle, comments and activity; remove frontend localStorage as authoritative state.

### 2. Durable execution (P0)
- [x] M1-04: Persist Execution, Attempt, Agent Run and lifecycle transitions.
- [x] M1-05: Normalize, sequence and route native events; stream real UI updates.
- [x] M1-06: Implement hybrid event persistence, bounded batching, backpressure and terminal flush barriers.

### 3. Workspace and context continuity (P0)
- [x] M1-07: Enforce explicit current/isolated workspace and commit policy.
- [x] M1-08: Resolve all Project-linked repositories and persist execution workspace bindings and per-run references.
- [x] M1-09: Persist native session identity and compact recovery checkpoints; resume existing session/workspace on retry.
- [x] M1-10: Deliver code to intended workspace, detect conflicts, preserve uncommitted changes and collect per-repository evidence.

### 4. Runtime reliability (P0)
- [x] M1-11: Preflight dependencies, permissions, repository access and test environment without bypass.
- [x] M1-12: Stop, cancellation, bounded retry, exclusive workspace leases and duplicate-run fencing.
- [x] M1-13: Graceful shutdown and crash/restart reconciliation; verify workspace/session continuity and safe cleanup.

### 5. Acceptance and verification (P0)
- [x] M1-14 (revised by #188): record observed command and diff evidence; requirements live only in the description.
- [x] M1-15 (revised by #188): the independent reviewer verdict decides; verification is stored as free text.
- [x] M1-16: Director acceptance and correct issue lifecycle transitions.

### 6. Usage accounting (P1)
- [x] M1-17: Audit native cumulative/delta usage, cache semantics and deduplication.
- [x] M1-18: Persist and aggregate usage per Agent, Run and Execution; unavailable stays unavailable.
- [ ] M1-19: Benchmark retry context/token overhead and persistence latency/throughput.

### 7. Live acceptance (P0)
- [ ] M1-20: Claude implementation → Codex review, actual delivery and Director acceptance.
- [ ] M1-21: Codex implementation → Claude review, actual delivery and Director acceptance.
- [ ] M1-22: Verify live comments/mentions, MCP traffic and realtime activity.
- [ ] M1-23: Verify multi-repository execution, interrupted retry with same workspace, restart, failure recovery and exact-head CI.

Apply approved engineering-knowledge v1.0.0 rules. Reuse existing runtime and MCP; avoid unrelated UI expansion. Audit existing implementation before rewriting. Checklist is remaining acceptance scope, not evidence of completion. Keep #78 open until verified.

## PR #82 evidence

Audited on 2026-12-01 against source and tests, on top of `8043dc1`, and extended the same day on top of `cf41d57` (fresh start, start request identity, budget, global documents, redaction). Rules follow the approved pack at `anvh2/engineering-knowledge/main@4a278a7f1ee2d0ec195b18419e8b12e7e23eda75` (this supersedes the earlier `1c9d388` reference). The exact commit and CI result are recorded on PR #82.

"Mock" means `agentmock` replaced the native CLI while SQLite, Git worktrees, the turn runner and the issue service were real. "Socket" means the mock agent also used the authenticated loopback MCP endpoint.

| Item | Status | Evidence | Still needs native confirmation |
| --- | --- | --- | --- |
| M1-01 | Done | Migrations 001–023, upgrade fixtures (including 021 to 023), transaction and import-boundary tests. A database written by the previous build (schema 18, issue in review) upgraded to 21, kept its history and was accepted. | — |
| M1-02 | Done | SQLite Team Registry. Per-run snapshot includes the launched model, knowledge groups and instruction digest; asserted end to end. | — |
| M1-03 | Done | Issues, lifecycle, comments, activity, projects, roles, knowledge source, settings, harness paths, chat history and the selected project are in SQLite. The frontend writes no browser storage and ships no sample data; legacy storage is read once as import input. | — |
| M1-04 | Done | Execution, attempt, run and transition persistence with compare-and-swap checkpoints (mock, restart). | — |
| M1-05 | Done | Ordered native observations, UI change events, message visible while its turn is still running (socket). Usage arrives only in the terminal event. | Live stream shape of both CLIs. |
| M1-06 | Done | Bounded queue, size and time batching, backpressure, terminal flush, write-failure test, five-second heartbeat checkpoint. Restart replays the latest 1000 events into the view. | — |
| M1-07 | Done | Isolated and current policies; dirty start, agent commit and branch change are refused (mock). Current mode now works in repositories that ignore `.worktrees/`. | Delivery by a native agent. |
| M1-08 | Done | All project repositories bind before launch (two repositories, mock). Runs record exact worktree paths; there is no separate relational workspace ID. | Native multi-repository run. |
| M1-09 | Done | Stop, shutdown and crash retries resume the same session and worktree; a changed or expired session is replaced in the same worktree; retry prompt carries changed files and review results (mock). | Native resume and expired-session behaviour. |
| M1-10 | Done | Per-repository snapshot, patch and digest. Delivery status: in place, applies, conflicts or local changes; the checkout is never modified. Isolated changes are applied by the Director. | — |
| M1-11 | Done | Login, Codex model catalog (including the configured default), Git roots, checkout cleanliness and knowledge before any turn; toolchain and `node_modules` warnings. Claude models cannot be checked without inference. | — |
| M1-12 | Done | Stop, three native attempts per set of worktrees, leases, concurrent starts launch one turn, a repeated start request returns the first result across a restart, preflight failures never use up retries. **Start fresh** abandons the worktrees and sessions and keeps them with their runs, usage and evidence. A surviving child process keeps the lease (process test). | Native fresh start. |
| M1-13 | Done | Shutdown drains writers. A `SIGKILL`ed application instance recovers as Interrupted with replayed events, revoked token, preserved partial work, no automatic launch (mock). | Crash with a live native child. |
| M1-14 | Removed by #188 | No per-criterion outcomes, implicit criterion or evidence matcher. Observed command events remain in Evidence, and review verification remains text. | [Current contract](acceptance-criteria-removal.md). |
| M1-15 | Done | Independent review of the exact snapshot; rework, missing verdict, unverified and failed commands, exhausted rounds (mock, socket). | Native rework. |
| M1-16 | Done | Only Director acceptance moves an issue to Done; stale or edited work is refused; UI offers no manual route to In Review or Done. Amended by owner decision (F08, 2026-12-07): the Director may move an issue that **never ran**, or whose execution **failed, stopped or was interrupted**, to Done through a confirmation with a required reason, by dragging the card or from the Status control. Active, reviewed and accepted executions are refused, and an existing execution is refused while a process still holds its workspace lease. It is not a successful execution or an accepted review: execution, review, usage, telemetry and delivery records are unchanged, nothing is delivered, the issue can be reopened, and every other route to Done keeps this gate. The agent-facing MCP tools have no path to this action. | A real Director verdict. |
| M1-17 | Done | Cumulative session totals become per-run shares; one row per run, provider and model; unreported values stay unknown (mock, unit). | Real provider reports on resume. |
| M1-18 | Done | Usage per run, with per-agent and per-execution totals showing run coverage. | — |
| M1-19 | Partial | Apple M2, SQLite WAL, `synchronous=FULL`: about 14,600 events/s one per transaction and 64,200 at 100. A synchronous write stays at p50 35 µs and p99 85 µs while four runs stream through the batch writer (p99 83 µs idle). A resumed retry adds 279 prompt bytes in the fixture and resends no instructions. | UI responsiveness under load; provider token overhead of a native resume. |
| M1-20 | Unverified | Earlier Issue #78 report records a real Claude-to-Codex handoff with delivery and verification gaps. Not repeated. | Whole item. |
| M1-21 | Unverified | The earlier Codex attempt failed with `model_not_in_accessible_catalog` for `gpt-6.2-sol`, which this account does not list. Preflight now rejects it before launch and lists the available models. Both live scenarios were dry-run up to preflight with zero native turns. | Whole item. |
| M1-22 | Partial | Both directions over the real loopback MCP endpoint, including a mid-turn message visible in the view (socket). | Authenticated agents and the live Working UI. |
| M1-23 | Partial | Mock multi-repository, retry, restart and crash recovery. Native desktop smoke: the real app rejected an unavailable model with zero native turns and kept the result across a restart; chat history survived a restart with a script as the CLI. CI status is on PR #82. | Native multi-repository, interrupted retry and crash. |

### Findings fixed by this audit

| Finding | Effect before the fix |
| --- | --- |
| `codex app-server` answers nothing after its input ends | Every explicit Codex model override failed preflight, listed or not. |
| Claude reports no exit code for a successful command | A Claude reviewer could never satisfy a build or test criterion. |
| Resolved model overwrote the configured one | Retrying any agent that used `Default` was refused. |
| Preflight failures counted as attempts and froze configuration | An unavailable model could leave an issue permanently unrunnable. |
| Approval required at least one written criterion | An issue without acceptance criteria could never be approved. |
| `git add` exclude pathspec named an ignored path | Current-checkout mode failed in repositories ignoring `.worktrees/`. |
| Turn finish rejected a different native session ID | The turn stayed `running` with a live credential until restart. |
| Failures were all reported as "issue execution failed" | The Director could not tell what to fix. |
| Chat and console history lived only in memory | Every conversation was lost when the app quit. |
| Sample agents, projects, documents and a simulated knowledge playback | Fabricated data could be shown as real, or injected into agents. |
| Overview compared run state in the wrong case | "Working agents" was always zero. |
| Native acceptance test saved an issue before its project | The live scenario failed before launching anything. |
| Eleven Go files were not gofmt-formatted | GO-01; CI now checks formatting. |
| An issue with three failed attempts had no way forward | The Director could not continue it, although the approved retry design makes a fresh execution explicit. |
| Start had no request identity | DB-05; a repeated action could be taken as another attempt. |
| Imported global documents had no editor | Text the Director could not see or remove kept reaching agents. |
| The budget was stored twice, once as a float, beside an unread approval flag | Two representations of one amount, labelled per objective, with no use. |
| Only the turn token was redacted from native events | Credentials printed by a command reached evidence, storage and the UI. |

### 2026-12-02 acceptance pass (agentmock, no native inference)

| Change | Evidence |
| --- | --- |
| A01. Roles are imported from the manifest `kind: roles` entries into SQLite in the same transaction that records the knowledge source (migration 024). Imported roles keep source id, entry ID, version, revision and checksum, update in place by entry ID, are read-only, never overwrite a custom role (a name clash is reported and skipped), and are retired instead of deleted while an agent uses them. A failed or invalid source changes nothing. | `tests/knowledge` (initial import, repeat, update, collision, custom role, referenced removal, broken source, restart); `TestUpgradeFromVersion023KeepsCustomRoles`; the real engineering-knowledge checkout imported four roles; a real `wails dev` app with an empty data directory showed them read-only in Team > Roles. |
| The execution context takes role text from SQLite only and skips the role document the manifest also marks as bootstrap. | The same tests count the role text once; every role and language mix of the real pack stays under the 24 KB bootstrap budget (largest: Reviewer with Go and TypeScript, 24,220 of 24,576 bytes). |
| DB-05. A repeated Accept of an accepted issue returns the first result, also after a restart, and records nothing new. | `TestReworkAcceptanceAndRestartInBothDirections` (both harness directions). |
| E2E-11. Four issues run at once with the real MCP endpoint; a duplicate Start is refused; objectives, worktrees, turns and runs stay separate and survive a restart. | `tests/acceptance` `TestE2E11ConcurrentExecutions`, three repeated race runs. |
| E2E-01. A new database has no sample agents, projects, issues, roles, documents or source; team, source and global document edits and removals survive restarts. | `tests/acceptance` `TestE2E01CleanInstallBootstrapAndRestart`. |
| M1-19. Eight concurrent streams of 3,000 events each: all 24,000 events persisted once and in order, about 47,500 events/s, enqueue latency p50 250 ns, p99 2.4 ms (backpressure), flush 75 ms, 147% of one core, no goroutine leak. Apple M2, no race detector. | `TestStreamingLoadKeepsEveryEventInOrder`. |

#### Second pass: desktop UI, deadlines, quota, redaction and names

Run on the exact HEAD recorded on PR #82, against engineering-knowledge `main` at 4a278a7 (44 entries). An earlier local checkout was stale (40 entries); with `main` the bootstrap context is **8,141 bytes** for every role and language mix, 33% of the 24 KB budget. The earlier measurement of 24,220 bytes came from the stale checkout. Overflow is now handled, not failed: a full budget defers the lowest-priority bootstrap documents (never Engineering DNA or the role) to the on-demand index and reports each one (`Deferred`, reason `bootstrap budget`).

| Area | Result | Evidence |
| --- | --- | --- |
| Wails build | `wails build` succeeded in an isolated copy (10.7 s); generated bindings identical to the committed ones; the packaged app started with an empty data directory, migrated to schema 24, restarted cleanly and wrote no error. The release binary contains no scripted-agent code. | Isolated copy, own data directory; the packaged window itself was not driven. |
| Desktop UI under scripted agents | 24/24 scenario checks (`ui-e2e.mjs`): drag-to-start, live activity without reload, autonomous rework, concurrent executions, Accept, Insights usage, budget warning, reload from SQLite. 22/22 screen checks (`walk.mjs`): every page and tab renders real content, Agent Properties, Roles synchronization, Execution Context Preview, simulated Knowledge Graph with working Replay, no console errors. | `tests/ui/run.sh`; screenshots and JSON kept outside Git. |
| UI under load | Two executions streaming together: timer drift p50 0.1 ms, p95 2.2 ms, p99 14.4 ms, max 35 ms, one long task in 19.6 s; tab switches at most 20 ms; the app process peaked at 103 MiB RSS and 26% of one core (mean 7%). | Chrome headless on the same machine as the app. |
| E2E-06/07/12 | A Go backend and a JavaScript frontend in two repositories: real code, real `go test` and `node --test` in worktrees, review decided by what the Reviewer finds, rework through MCP feedback, accepted patches applied to the checkouts and tested there. | `TestE2E06HealthServiceLifecycle`, `TestE2E07...` |
| E2E-14 | Login failure, quota, timeout, a credential in native output and an unavailable harness are reported with a reason, never as success, with bounded retries and no secret in SQLite, its write-ahead log or evidence. The test found that the mock bypassed adapter redaction; the runner now redacts every event, error and final text itself. | `TestE2E14...` |
| GO-15, SEC-09 | Probe, model catalog and workspace Git deadlines are configurable; knowledge sync omits blobs over 2 MiB and refuses a checkout above the quota. | `config`, `internal/external/github` tests. |
| DB-14, DB-21 | Migration 025 renames five indexes and two columns; upgrade from schema 24 keeps data and single flight. | `TestUpgradeFromVersion024...` |

#### Scenario traceability

Every scenario of the acceptance assignment, with the automated test that exercises it. "Mock" means agentmock replaced only the native CLI.

| Scenario | Automated evidence | Gap |
| --- | --- | --- |
| E2E-01 clean install | `TestE2E01CleanInstallBootstrapAndRestart`; empty-data-directory `wails dev` smoke | Packaged DMG not exercised |
| E2E-02 knowledge lifecycle | `tests/knowledge`, E2E-01 test (global documents) | Download failure of a Git source is covered only by `internal/service/knowledge` source tests |
| E2E-03 team | E2E-01 test, `tests/team`, preview tests | — |
| E2E-04 multi-repository project | `TestAgentMockFullHappyPathAndContextBuilder`, `TestE2E11ConcurrentExecutions` (two repositories each) | — |
| E2E-05 chat continuity | `tests/chat` | Real ACP adapters are not installed |
| E2E-06 lifecycle | `tests/execution` happy path, `TestWorkflowOverRealMCPInBothDirections` | Generic files, not the health-service sample |
| E2E-07 rework | `TestReworkAcceptanceAndRestartInBothDirections`, `TestDirectorCommentsAndStaleApproval` | — |
| E2E-08 realtime | `TestWorkflowOverRealMCPInBothDirections`, `tests/collaboration` | Live Working UI is native-only |
| E2E-09 stop, retry, fresh | `TestStopKeepsPartialWorkAndRetryResumes`, `TestChangedNativeSessionIsReplacedOnRetry`, `TestRetryKeepsScopeAndIsBounded`, `tests/execution/fresh_test.go` | — |
| E2E-10 restart and crash | `tests/recovery`, `TestShutdownStopsTheRunningTurn`, `TestFreshStartWaitsForASurvivingProcess` | Native child surviving a crash |
| E2E-11 concurrency | `TestE2E11ConcurrentExecutions`, `TestConcurrentStartsRunOnce` | — |
| E2E-12 acceptance and delivery | `TestCurrentCheckoutDeliveryPolicy`, `TestDeliveryReportsConflicts`, stale and unreviewed refusals, repeated Accept | — |
| E2E-13 usage and budget | rework test (per-run shares, unavailable stays unavailable), `TestUsageRecordedOnceWithUnknownsPreserved`, `TestBudgetValidationAndGlobalDocumentRemoval` | Insights page not driven |
| E2E-14 security and failure | `TestRealSocketAuthenticationSingleFlightAndRevocation`, `TestTokenLifecycle`, `TestForeignObjectiveTaskIsNotFound`, `TestUnavailableModelCanBeReplaced`, `TestEventPersistenceFailureFailsTheExecution` | Native login, timeout and quota failures |
| E2E-15 upgrade | `TestMigrationFromReleasedSchema`, `TestUpgradeFromVersion011ToLatest`, `TestUpgradeFromVersion023KeepsCustomRoles` | — |

### Storage outside SQLite

By design these stay on disk: native JSONL evidence and patch files (SQLite records their paths, and digests for evidence), the knowledge pack checkout, Git worktrees and ACP chat working directories. The owner-approved persistence decision keeps filesystem journals for evidence.

Chat memory belongs to the harness. After a restart or the idle timeout, a new ACP adapter continues the stored native session with `session/resume`, so the harness keeps and compacts its own context; the provider re-reads that history, which costs more as it grows. When the session cannot be resumed (the adapter does not offer it, the session is gone, or the knowledge, role or repository changed), the new session receives a recap of the stored exchanges within 4,000 bytes plus the opening request. A resumed session that fails is not resumed again. The JSONL chat mode (`AE_CHAT_RUNTIME=legacy`) always uses the recap. Console prompts stay independent. Verified with a fake adapter speaking ACP; real agents are unverified. There is no action to delete history.

The default chat runtime needs `claude-agent-acp` and `codex-acp` on the search path. Neither was installed on the development machine on 2026-12-01.

### Open items for the owner

- Native acceptance (M1-20 to M1-23) and the sandbox posture decision D1.
- The budget is an estimate per issue that warns and never stops a run. Codex reports no cost, so a blocking limit would only see part of the spend.
- A fresh start keeps earlier messages, tasks and reviews in storage but shows only the current objective's; earlier runs, usage, commands and activity stay in the view.
- In current-checkout mode a fresh start is refused until the Director resolves the partial changes in that checkout.
- Coordination tables keep their earlier lowercase enum values and text IDs (existing contracts, DB-20 and GEN-06).
- Standards findings still listed in `app/ARCHITECTURE.md`: two native event parsers (needs provider replay fixtures for both output contracts), configured deadlines and download quotas, redaction of unrecognizable secrets, tracing.

## Approved decision — Durable Execution Lifecycle & Batched Event Persistence

### Architecture

Keep the Go monolith and existing SQLite-backed M1 runtime. The Storage layer is the authoritative persistence boundary for execution, attempts, agent runs, lifecycle transitions, activity, comments, usage and evidence metadata. SQLite is the current storage engine, not the architectural layer. Runtime and application services depend on storage contracts rather than SQLite-specific APIs. Reuse existing schema, native event journals and filesystem evidence where appropriate; do not introduce a parallel execution system. Memory holds only live process handles, connections, goroutines, cancellation contexts and bounded transient buffers. OS process handles cannot be restored from SQLite; reconcile persisted run identities and process status on restart. No Redis, Kafka or external queue.

### Storage architecture

<img width="600" height="608" alt="image" src="https://github.com/user-attachments/assets/517e0aa8-e3f6-438a-8832-6cc2174e24c1" />

```mermaid
flowchart TD
    A[Native Agent Runtime] --> B[Execution Event Dispatcher]
    B --> C[Critical events: synchronous]
    B --> D[Streaming events: bounded Go channel]
    subgraph S[Storage Layer]
        E[Storage Contracts]
        F[Transactional Writer]
        G[Batch Writer: 250ms or 100 events]
        H[Storage Adapter / Coordinated Writer]
        E --> F
        E --> G
        F --> H
        G --> H
    end
    C --> E
    D --> E
    H --> I[(SQLite: WAL mode)]
    B --> J[Realtime UI]
```

- Storage contracts expose domain-oriented persistence operations without leaking SQL, SQLite types or driver details into runtime/application services.
- The Storage layer owns transaction boundaries, batching, flush barriers, ordering, idempotency and persistence error handling. The dispatcher owns event normalization, sequencing and routing.
- Transactional and batch writers are logical paths sharing one coordinated database writer, not independent concurrent SQLite writers.
- The SQLite adapter implements storage contracts and encapsulates SQL, migrations, engine configuration and physical persistence. Existing filesystem/native journals remain available for required evidence.
- Critical success notifications reach the UI only after durable commit; streaming UI updates may precede persistence.
- Reuse existing storage packages and contracts where possible. Do not introduce a generic database framework or another engine without a concrete requirement. Exact package and interface names remain implementation decisions subject to engineering-knowledge.

### Persistence policy

| Data | Strategy |
| --- | --- |
| Execution creation/status, run start/end, MCP messages/handoffs, Director verdict | Synchronous durable transaction |
| Streaming text, tool logs, intermediate usage updates | Asynchronous bounded batching |
| Final usage and required evidence | Durable before terminal state commit |
| Heartbeat | Periodic checkpoint |
| Live process handles and cancellation contexts | Memory only |

Normalize and sequence events in a dispatcher. Deliver streaming events to the UI without waiting for batch persistence; publish successful critical transitions only after commit. Use a bounded Go channel and a single coordinated SQLite writer, with WAL mode. Critical writes must not overtake required preceding evidence; flush/barrier before terminal transitions. Preserve per-run ordering, stable event IDs and idempotent writes. Do not silently drop events; apply backpressure and surface persistence failures. Retain provider-native usage semantics and avoid summing cumulative snapshots as deltas.

### Initial configurable defaults (not benchmark results)

| Setting | Default |
| --- | --- |
| Batch flush interval | 250 ms |
| Batch size threshold | 100 events |
| Channel capacity | 4096 events |
| Heartbeat interval | 5 s |
| SQLite journal mode | WAL |
| SQLite busy timeout | 5 s |
| Coordinated database writers | 1 |

Flush on either time or size threshold. Select and document SQLite synchronous settings according to required durability; WAL alone does not guarantee power-loss durability. Benchmark on macOS before tuning defaults.

### Recovery and acceptance

- [x] Graceful shutdown stops intake safely, drains pending events and closes storage after flush.
- [x] Abrupt termination reconciles nonterminal runs and never blindly starts duplicate native processes. Preserve completed history, usage, comments, evidence and review state across restart.
- [x] Buffered streaming events may be lost on abrupt termination before flush; required evidence must instead use a durable journal or synchronous persistence. Make gaps visible rather than presenting incomplete history as complete.
- [x] Test batch thresholds, ordering, idempotency, queue saturation, write failure, terminal flush, concurrent runs and restart/crash recovery.
- [ ] Live macOS acceptance: execute an issue, restart the app, verify persisted history and evidence, and reconcile interrupted execution without duplicate runs. Verify UI responsiveness and measure persistence latency/throughput under representative load.

Owner approved the hybrid persistence architecture. Defaults are initial tuning proposals; implementation and benchmark evidence remain pending.

## Workspace binding and context continuity — required retry behavior

Persist execution-owned workspace bindings per repository and participant/duty as needed by existing isolation policy. Every run references the exact workspace IDs used. Store canonical repository identity, worktree path, branch/ref, base SHA, last observed HEAD and evidence/checkpoint references. Persist binding before launching a native process. Do not assume implementation and reviewer share writable worktrees; independent review may use a separate read-only or isolated review workspace bound to the submitted evidence.

Persist native provider/session ID scoped to execution, agent, workspace and compatible configuration. Retry creates a new run record, not a fresh workspace by default. Resume the native session if valid; otherwise start a new session in the same workspace with a compact checkpoint (objective/AC, progress, changed files, verification results, pending work and evidence references). Do not replay the entire transcript or diff by default. Checkpoint claims must be reconciled against actual Git/worktree state. Preserve dirty and untracked work; never reset, clean, commit or recreate silently. Missing or unexpectedly modified workspaces block recovery pending explicit resolution. Fresh execution is explicit. Preserve workspaces until terminal acceptance/explicit cleanup under retention policy; never delete an active or recoverable workspace.

Use exclusive writable workspace leases and reconcile prior process termination before retry. Persist checkpoints at meaningful progress/handoff boundaries and before terminal transitions; interrupted work may be newer than the last checkpoint. Test interruption after partial edits, native session expiration, restart, reviewer-requested rework, missing workspace and duplicate retry. Measure token savings rather than promise zero reprocessing. Exact schema/interface names and checkpoint format are implementation decisions.


## Owner decision — Issue-first execution and deferred Objectives (2026-11-29)

**Accepted product direction:** Build autonomous execution first, then autonomous planning.

- M1 uses Issue as the primary user-facing work entity: Project → Issue → Run → Session.
- Home and Working must focus on Issues, not Objectives as a parallel work entity.
- Objective is deferred, not permanently removed. Future autonomous planning will use Project → Objective → Issues, with an Objective representing a desired outcome and agents decomposing it into Issues, managing dependencies, assignments, execution and outcome verification.
- Issues may remain standalone within a Project; Objective membership must not become mandatory.
- Do not introduce new Objective abstractions or planning scope into M1. Existing Objective runtime dependencies must be audited before any removal or migration; preserve execution behavior and existing data.
- This decision does not authorize a schema migration or implementation change by itself.

## PR #82 incremental audit — 2026-11-29

This section records implementation changes only; it does **not** certify M1 acceptance.

### Changes made on the runtime-hardening branch

- Project repository updates now reconcile links without deleting and recreating unchanged relationships. Shared repository identities and existing creation timestamps are preserved. Removed links are deleted only when explicitly absent from the submitted project.
- Browser Project import no longer overwrites an existing SQLite Project's name or description. The import marker is not consumed when there are no Project records to import.
- Desktop mode no longer writes updated business snapshots to localStorage. The historical browser snapshot remains intact as one-time migration source; only explicit UI preferences are written under a separate key.
- Desktop startup without a historical snapshot no longer seeds fixture Projects, Objectives, Sessions, Messages or Decisions. Project render state now derives from SQLite without browser-field fallback.
- Usage & Cost only shows native issue-run observations. Illustrative demo session token/cost totals no longer appear as measured runtime usage.
- Failed Project creation reverts its provisional in-memory record.

### Verification boundaries

- **Code changes committed:** see the PR commit history for exact SHAs. Changes above have been reviewed against the source files through the GitHub connector.
- **No direct local build or native E2E:** this execution environment cannot resolve github.com for git clone and does not contain the owner's macOS checkout, native authenticated Claude/Codex sessions or project dependencies. No local verification or authenticated native E2E pass is claimed here.
- **CI:** verify the latest PR HEAD's CI and ACP smoke workflow runs separately; successful checks on an earlier commit do not certify a later commit.
- **Outstanding M1 gates:** issue lifecycle in both provider directions, rework and Director acceptance, restart/workspace preservation, per-repository native execution, MCP collaboration and accurate provider usage remain unverified until authenticated end-to-end evidence is supplied. The existing acceptance checklist remains open.


## Incremental implementation and evidence — 2026-11-29 (issue relationship integrity)

**Scope:** This increment corrects the existing SQLite issue update path; it does not certify M1 completion or native acceptance.

- Issue updates now synchronize authoritative `project_id` and `repository_id` columns with the submitted issue configuration, rather than changing only the JSON compatibility record.
- Non-import issue writes reject missing Project records and repository assignments that are not linked to the selected Project. Historical browser imports retain the compatibility path for earlier incomplete records.
- Clearing the optional Issue repository selection persists a SQL NULL; it does not leave an obsolete repository binding.
- The accepted lifecycle and UI layouts are unchanged.

**Verification:** GitHub source inspection and branch commits only. The baseline handover commit `4396ac4b0a7a5d92331d699b510e1c20f755737d` has a successful CI workflow; that result does not validate the new commits. A local checkout and native macOS CLI authorization are unavailable in this environment. Exact-head CI, Go frontend builds, migrations against representative existing databases, and authenticated Claude↔Codex E2E remain unverified until their own evidence is recorded.

**Acceptance tracking:** SQLite Issue update integrity — implemented, verification pending. Full Project/Issue/Agent/Knowledge migration, Start/Stop/Retry/rework, both native assignment directions, MCP monitoring, usage attribution and Director DONE — not accepted as end-to-end verified. Preserve Issue #78 open and PR #82 unmerged.
