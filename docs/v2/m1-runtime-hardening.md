# M1 runtime hardening

Follow-up to merged PR #79; tracks #78. Baseline: 23df9d05c22ffec1f7ac5920b281cd7d521b4d25. Native Claude-to-Codex collaboration was observed in AEP-01, but full task acceptance was not established. See PR #79 evidence comments and issue #78.

## Remaining scope — dependency-ordered checklist

### 1. Storage foundation (P0)
- [ ] M1-01: Audit/reuse Storage contracts, SQLite adapter, migrations and transaction boundaries.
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
