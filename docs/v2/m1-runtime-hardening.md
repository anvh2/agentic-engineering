# M1 runtime hardening

Follow-up to merged PR #79; tracks #78. Baseline: 23df9d05c22ffec1f7ac5920b281cd7d521b4d25. Native Claude-to-Codex collaboration was observed in AEP-01, but full task acceptance was not established. See PR #79 evidence comments and issue #78.

## Remaining scope

- [ ] **P0 — Durable Execution Lifecycle & Batched Event Persistence:** implement the approved decision below and verify restart/crash behavior.

- [ ] Enforce explicit current-workspace or isolated-workspace execution and delivery policy, including no-commit constraints.
- [ ] Gate review and Director acceptance on actual acceptance criteria and verification evidence; distinguish blocked, failed, unverified and passed.
- [ ] Preflight native permissions, dependencies and test environment without permission bypass.
- [ ] Audit provider-native usage accounting, cache semantics and duplicate/cumulative events; unavailable values remain unavailable.
- [ ] Persist canonical Team Agent Registry and issue lifecycle/comments/activity in Go + SQLite; preserve immutable run snapshots.
- [ ] Verify all linked repositories, live comments/mentions, per-repository changes and test evidence.
- [ ] Verify stop, bounded retry, restart recovery and duplicate-run fencing.
- [ ] Demonstrate both native provider assignments and explicit Director acceptance on macOS; exact-head CI must pass.

Apply approved engineering-knowledge v1.0.0 rules. Reuse existing runtime and MCP; avoid unrelated UI expansion. This checklist is a proposed implementation sequence, not evidence of completion. Keep #78 open until verified.

## Approved decision — Durable Execution Lifecycle & Batched Event Persistence

### Architecture

Keep the Go monolith and existing SQLite-backed M1 runtime. The Storage layer is the authoritative persistence boundary for execution, attempts, agent runs, lifecycle transitions, activity, comments, usage and evidence metadata. SQLite is the current storage engine, not the architectural layer. Runtime and application services depend on storage contracts rather than SQLite-specific APIs. Reuse existing schema, native event journals and filesystem evidence where appropriate; do not introduce a parallel execution system. Memory holds only live process handles, connections, goroutines, cancellation contexts and bounded transient buffers. OS process handles cannot be restored from SQLite; reconcile persisted run identities and process status on restart. No Redis, Kafka or external queue.

### Storage architecture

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
