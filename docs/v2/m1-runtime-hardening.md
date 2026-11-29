# M1 runtime hardening

Follow-up to merged PR #79; tracks #78. Baseline: 23df9d05c22ffec1f7ac5920b281cd7d521b4d25. Native Claude-to-Codex collaboration was observed in AEP-01, but full task acceptance was not established. See PR #79 evidence comments and issue #78.

## Remaining scope — dependency-ordered checklist

### 1. Storage foundation (P0)
- [x] M1-01: Audit/reuse Storage contracts, SQLite adapter, migrations and transaction boundaries.
- [ ] M1-02: Persist canonical Team Agent Registry and immutable run configuration snapshots.
- [ ] M1-03: Persist issues, lifecycle, comments and activity; remove frontend localStorage as authoritative state.

### 2. Durable execution (P0)
- [ ] M1-04: Persist Execution, Attempt, Agent Run and lifecycle transitions.
- [ ] M1-05: Normalize, sequence and route native events; stream real UI updates.
- [ ] M1-06: Implement hybrid event persistence, bounded batching, backpressure and terminal flush barriers.

### 3. Workspace and context continuity (P0)
- [ ] M1-07: Enforce explicit current/isolated workspace and commit policy.
- [ ] M1-08: Resolve all Project-linked repositories and persist execution workspace bindings and per-run references.
- [ ] M1-09: Persist native session identity and compact recovery checkpoints; resume existing session/workspace on retry.
- [ ] M1-10: Deliver code to intended workspace, detect conflicts, preserve uncommitted changes and collect per-repository evidence.

### 4. Runtime reliability (P0)
- [ ] M1-11: Preflight dependencies, permissions, repository access and test environment without bypass.
- [ ] M1-12: Stop, cancellation, bounded retry, exclusive workspace leases and duplicate-run fencing.
- [ ] M1-13: Graceful shutdown and crash/restart reconciliation; verify workspace/session continuity and safe cleanup.

### 5. Acceptance and verification (P0)
- [ ] M1-14: Track AC-level verification and actual diff/test evidence.
- [ ] M1-15: Independent review gate; distinguish passed, failed, blocked and unverified.
- [ ] M1-16: Director acceptance and correct issue lifecycle transitions.

### 6. Usage accounting (P1)
- [ ] M1-17: Audit native cumulative/delta usage, cache semantics and deduplication.
- [ ] M1-18: Persist and aggregate usage per Agent, Run and Execution; unavailable stays unavailable.
- [ ] M1-19: Benchmark retry context/token overhead and persistence latency/throughput.

### 7. Live acceptance (P0)
- [ ] M1-20: Claude implementation → Codex review, actual delivery and Director acceptance.
- [ ] M1-21: Codex implementation → Claude review, actual delivery and Director acceptance.
- [ ] M1-22: Verify live comments/mentions, MCP traffic and realtime activity.
- [ ] M1-23: Verify multi-repository execution, interrupted retry with same workspace, restart, failure recovery and exact-head CI.

Apply approved engineering-knowledge v1.0.0 rules. Reuse existing runtime and MCP; avoid unrelated UI expansion. Audit existing implementation before rewriting. Checklist is remaining acceptance scope, not evidence of completion. Keep #78 open until verified.

## PR #82 evidence

The active Go layout follows the approved Engineering Knowledge pack at
`1c9d388fd8eba483b6060a5193ebd69c3ce2898a`. Existing migrations 001–005 have the
same contents as the PR baseline. The table records what was exercised and what
still gates acceptance.

| Item | Status | Evidence or remaining gate |
| --- | --- | --- |
| M1-01 | Verified locally | SQLite migration and upgrade fixtures, typed coordination adapter, transaction and import-boundary tests. |
| M1-02 | Partial | SQLite Team Registry and immutable per-turn snapshots wired into launch. Browser import is one-time. Group assignment settings and full enum alignment still need coverage. |
| M1-03 | Partial | Working issues, comments, keys and lifecycle changes persist. New comments have idempotency keys. Project repository links and default checkout persist. Prefix preferences and additional Project settings remain browser-owned. |
| M1-04 | Partial | Execution checkpoints, attempts and native run links persist. Checkpoint/issue lifecycle CAS is exercised. Standalone coordination still uses historical state names. |
| M1-05 | Partial | Sequenced command, MCP and assistant-message observations drive Working activity. Incremental usage and live desktop proof remain open. |
| M1-06 | Partial | Bounded SQLite event queue, time/size flush, backpressure and terminal barrier. Queue tests cover saturation and error propagation. Recent committed observations replay on startup. Heartbeats and full journal replay remain open. |
| M1-07 | Partial | Current and isolated checkout policies persist, and NO_COMMITS verifies branch/HEAD. A fresh current checkout must be clean. Native delivery under both policies remains unverified. |
| M1-08 | Partial | The backend resolves persisted Project links and the configured primary checkout. SQLite tests cover multi-link and shared-repository changes. All resolved repositories bind before launch. Relational workspace IDs and native multi-repository acceptance remain open. |
| M1-09 | Partial | Native ID, workspace checkpoint and bounded retry prompt persist. Idle incompatible or ID-less sessions can be replaced. Native resume and expired-session recovery remain unverified. |
| M1-10 | Partial | Reviewer refuses dirty worktrees. Snapshots retain Git refs and hashed patch files. Current mode edits the target directly. Isolated integration after acceptance still uses the displayed cherry-pick. |
| M1-11 | Partial | Both native logins, Git roots, checkout accessibility and knowledge are preflighted. Account model compatibility and project-specific test dependencies remain open. |
| M1-12 | Partial | Three-attempt limit, cancellation, app/runtime and workspace leases, durable run fencing. Inherited lock behavior during native crash recovery still needs live evidence. |
| M1-13 | Partial | A SQLite recovery test verifies an interrupted checkpoint and retains two workspace references. Shutdown drains event writers. Actual crash/restart with a live native child remains unverified. |
| M1-14 | Partial | Persisted AC outcomes, Git diff, commands and review evidence appear in Working. Non-command criteria still rely on reviewer citations and test relevance needs stronger binding. |
| M1-15 | Partial | Independent reviewer works on the exact snapshot; review does not pass with incomplete AC outcomes. Director acceptance checks the submitted task revision and latest review ID. Reviewer-requested rework needs live verification. |
| M1-16 | Partial | Trusted Director action and persisted issue lifecycle gate Done. No Director acceptance has been obtained. |
| M1-17 | Partial | Provider parsers keep cache counters and normalization provenance. Attribution across missing/mixed reports needs additional verification. |
| M1-18 | Partial | Per-turn usage persists and Working/Insights show reported values and coverage. Complete aggregate cost on unavailable providers remains unknown. |
| M1-19 | Partial | Apple M1 SQLite WAL benchmark measured 9,293 events/s at one event per transaction and 45,643 events/s at 100. Native retry token overhead was unmeasured. |
| M1-20 | Unverified | Earlier Issue #78 report records a real Claude-to-Codex handoff with delivery and verification gaps. No repeat or Director acceptance was performed here. |
| M1-21 | Blocked | The authorized Codex attempt failed with `model_not_in_accessible_catalog` for `gpt-6.2-sol` on the signed-in ChatGPT account. It produced no patch, review or usage. Claude review was not launched. |
| M1-22 | Partial | Synthetic real-socket MCP tests pass. Native collaboration produced no messages in the authorized attempt. Authenticated Working UI acceptance remains open. |
| M1-23 | Partial | Race tests, macOS package build and store-level checks are local evidence. Multi-repository native execution and crash recovery remain open. Check final CI against the PR head. |

The evidence includes one authenticated launch attempt. The owner authorized at
most one native turn per provider. The Codex turn consumed its allocation;
Claude did not launch. The restricted journal is retained locally. Its
SHA-256 is `dd7c8a0d0811966fd19466134865118832b76aef6af16d218443fbf01d7d21c0`.
No native delivery, acceptance or retry cost is inferred.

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

- [ ] Graceful shutdown stops intake safely, drains pending events and closes storage after flush.
- [ ] Abrupt termination reconciles nonterminal runs and never blindly starts duplicate native processes. Preserve completed history, usage, comments, evidence and review state across restart.
- [ ] Buffered streaming events may be lost on abrupt termination before flush; required evidence must instead use a durable journal or synchronous persistence. Make gaps visible rather than presenting incomplete history as complete.
- [ ] Test batch thresholds, ordering, idempotency, queue saturation, write failure, terminal flush, concurrent runs and restart/crash recovery.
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
