# 4. AgentMock stress and fault injection report

> **Historical** (dated 2026-12-14, PR #207 head `035bff08`). Kept as evidence; may not match `master`. Current docs: [map](../../../README.md).

Revision verified: `035bff08199a2ca92a49149083bfc189f43a6c7a`. Evidence class: **mock**. AgentMock replaces only the external harness; the store, workflow service, MCP server, workspaces and recovery are the production code. All runs use `-race`. Code under test: `app/tests/stress` (tag `stress`), invariants in `app/tests/helpers/execfixture/invariants.go`.

## Results on the final code

| Group | Iterations | Result | Issues | Executions | Attempts | Turns | Usage rows | Reviews | Time |
|---|---|---|---|---|---|---|---|---|---|
| 1 Core lifecycle | 100 | 100 passed | 100 | 112 | 161 | 339 | 278 | 139 | 674 s |
| 2 Failure and recovery | 100 | 100 passed | 100 | 100 | 183 | 256 | 173 | 82 | 627 s |
| 3 Concurrent randomized | 30 x 4 issues | 30 passed | 120 | 152 | 330 | 501 | 330 | 162 | 375 s |
| Store contention | 8 writers, 8 readers | passed | | | | | | | 11 s |

Totals: 364 executions and 1,096 turns driven through the real workflow, 230 scenario iterations, every one followed by the full invariant check. Groups 2, 3 and the contention test ran on the committed tree after the last fix; group 1 was re-run on the final committed tree. Group 3 is seeded (`AE_STRESS_SEED`, default 1, seed per iteration is logged), so any failure reproduces.

Resources after each group: goroutines 3 to 3 (group 1: 2 to 3, inside the +8 limit), open file descriptors 4 to 4, child processes 0.

## Scenarios

- **Core lifecycle:** approve and accept with usage accounting; one or two rework rounds with changed content; stop then retry; failure then retry; start replayed by key; exhausted attempts then a fresh start (old execution cancelled, attempt numbers continue); comment replayed by key.
- **Failure and recovery:** spawn error; provider rate limit; interrupted turn; tool failures; reviewer error then reviewer-only retry; reviewer idle without verdict; restart mid-turn (execution stops with the shutdown cause, turn interrupted, retry is attempt 2); double stop race; hard budget stop then raise and resume; duplicate and reordered events; empty response.
- **Concurrent randomized:** four issues at once with random developer and reviewer response queues, concurrent start, duplicate start, stop, comment and fresh start, a recovery loop, then an isolation check (no conversation marker or working directory crosses issues).

## What the stress found

Three data races, all in the production workflow, none visible to the existing suites at the time:

| Defect | Where | Found by | Fix |
|---|---|---|---|
| D-1 | `execute` and `work` read the execution row while `Stop` wrote it | group 2 iteration 007; `TestStopRightAfterStartDoesNotRaceTheWorker` (red before, green after) | read under the lock |
| D-2 | `persistLocked` overwrote the whole row and attempt while the worker read fields unlocked | group 3, 6 of 30 iterations in the first run | update only the fields the store changes |
| D-3 | snapshot copied a member while preflight wrote it (found earlier by the acceptance suite, committed in `24637e41`) | `go test -race ./...` | the snapshot reads only what it needs |

First run (before the fixes): group 1 passed 100 of 100, group 2 99 of 100, group 3 24 of 30; every failure was a race report. No invariant violation, deadlock, leak or lost state was reported in any run. After the fixes the same groups passed completely, so the difference between the runs is the fixes, not flakiness.

## QA tooling defects found and fixed

- The first file descriptor counter read `/dev/fd` and returned -1 on macOS; it now probes descriptors directly.
- Several scenario expectations were wrong and were corrected against product behaviour that is by design (identical rework content is refused as no progress; a fresh start from review is refused; sessions stay active while an execution is stopped; graceful shutdown stops rather than interrupts; Codex cost is unknown so its hard budget fails closed; same-harness roles share one mock queue).

## Not covered

AgentMock does not exercise real harness behaviour (token accounting formats, native sessions, provider outages); that is the native report. No fault injection at the filesystem or disk-full level. Stress runs were serial per group on one machine; throughput numbers are not a performance claim.

## Re-run

All three groups after any change under `app/internal` or `app/tests/helpers`:
`AE_STRESS_REPORT=<file> go test -race -tags stress -count=1 -timeout 90m -v ./app/tests/stress`.
