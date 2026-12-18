# Performance engineering report

> **Historical** (last changed 2026-12-10). Kept as evidence; may not match `master`. Current docs: [map](../../README.md).

Companion to the [stabilization checkpoint](stabilization-qa.md), which holds the security findings, the gate results and the exact-head CI status. This file holds only performance evidence. Branch `qa/m1-stabilization`, draft PR #168.

All figures come from one machine: MacBook Pro M2, 8 cores, 16 GB, macOS 15.7.9, Go 1.26.11. No other hardware or macOS version was tested. A figure that was not measured is written as "not measured", never as zero.

## Summary

- An idle turn no longer costs anything to checkpoint. The heartbeat used to encode about 1 MB every time, whether or not the turn had progressed.
- A chat reminder reads 2.4 MB instead of 40 MB from a long conversation.
- A native turn now has limits on time, silence, repeated failures and tool calls. Replaying 163 recorded turns through them stopped none.
- Most of the resident memory added during a soak is freed memory that macOS has not taken back. A slow leak is not excluded: the page's own heap grew from 11.5 to 37.9 MiB over 150 executions, and the cause is not known yet.
- Token use follows the number of requests multiplied by the context size: 95% of processed tokens are cache reads. No token saving is claimed, because no comparable native run was authorized.

## Targets

The targets are provisional budgets, not acceptance results.

| Target | Status | Evidence |
| --- | --- | --- |
| Unchanged heartbeat serialization: zero | Met | 0 allocations per idle heartbeat |
| Uncontrolled loops: zero in covered scenarios | Met with AgentMock and replay | Turn limits, #178. Not shown with a live harness |
| UI latency p95 below 100 ms | Met in the development build | 9.0 ms p95, 27.1 ms p99, one AgentMock workflow at `14cae17` |
| Unbounded collections: zero | Not met | Finished executions stay in memory until restart, about 0.1 MiB each |
| Idle native processes with persistence off: zero | Met in the soak | 0 children after every round |
| Idle memory including WebView below 250 MiB | Met with an empty data directory | 228 MiB RSS over four processes, 98 MiB physical footprint. Not measured with real data |
| Idle CPU below 1% | Met with an empty data directory | 0.3% of one core, application and WebView together |
| Cold startup below 3 s | Met for a warm disk cache | Settled after 1.3 to 1.5 s. A start right after a reboot was not measured |
| Eight-hour soak | Not run | Longest so far: 150 desktop executions in about 17 minutes |
| 8 GB machine | Not available | |

## Bottlenecks and changes

| Issue | Root cause | Change | Before | After |
| --- | --- | --- | --- | --- |
| #166 | Each streamed fragment copied the whole transcript | `9a76181` | 141 MB, 9.15 ms per 128 KiB reply | 0.51 MB, 0.049 ms |
| #175 | The heartbeat encoded and hashed the checkpoint to learn that it had not changed, while holding the lock every execution shares | `614e1cc` stopped the write, `25b04b6` the encoding | 1.3 ms, about 1 MB | 4 ns, 0 allocations |
| #179 | A chat reminder loaded the tool output of the whole conversation and then dropped it | `e8b0d90` | 40 MB, 61 ms | 2.4 MB, 5 ms |
| #178 | Nothing bounded a turn that repeats itself, goes silent or runs on | `867c00c` | 4 h turn limit only | See below |

Conditions: #175 uses an 823 KB checkpoint, close to the largest recorded one (857 KB). #179 uses 500 messages with 16 KB of tool output each.

A changed checkpoint is still encoded under the shared lock, about 1 ms at that size. It happens only when there is progress to save, so it was left alone.

### Turn limits

| Limit | Default | Setting |
| --- | --- | --- |
| Turn duration | 60 min | `AE_TURN_TIMEOUT` |
| Silence with no tool running | 10 min | `AE_TURN_SILENCE` |
| Equivalent failed commands | 3 | `AE_TURN_REPEATED_FAILURES` |
| Tool calls per turn | 200 | `AE_TURN_TOOL_CALLS` |

Three automatic revision rounds, a stop at the second equivalent rejection and no automatic retry after an environment failure were already in place.

Two failures are equivalent when the command, exit code and output match and no file was edited between them. A failure without output does not count, because it gives no evidence of repetition. The silence clock pauses while a command runs, so a long build or test is not mistaken for a stall. It is not applied to Codex, whose event stream can leave out a running command.

Validation replayed 163 of 167 recorded turns (5,001 events) with their original timing, and no limit was reached. Four turns have no log, including one interrupted turn with 14.4 minutes of silence, so that case is unverified. The longest recorded turn took 26.8 minutes and the most tool calls in one turn was 90.

## Startup and idle

Production build (unsigned), four starts on its own empty data directory, each watched for 30 s once it was quiet. WebView processes were counted only if they appeared after the start, had the same responsible process and were gone after the exit.

| Process | RSS | Physical footprint | Idle CPU |
| --- | --- | --- | --- |
| Application | 139 to 143 MiB | 48 to 50 MiB | 0.10 to 0.13% |
| WebKit content | 41 to 42 MiB | 34 MiB | 0.17 to 0.20% |
| WebKit GPU | 28 to 30 MiB | 11 MiB | 0.0% |
| WebKit networking | 14 to 15 MiB | 5 to 6 MiB | 0.0% |

The window's content process appeared after 0.2 to 0.4 s. "Settled" means all four processes together used under 2% of a core for one second. No harness process was running, and every process was gone two seconds after SIGTERM. RSS counts shared pages once per process, so the sum overstates real use.

One interface timer runs ten times a second on every page although only one Team tab uses it. It is part of the 0.2% above, so it was not changed.

## Concurrent executions

Scripted executions in separate repositories, started together. Each has two turns of 150 commands, without pauses, so this is a burst and not a realistic pace. Ranges cover three runs.

| Executions | Wall time | CPU time | Status read p95 | Slowest read | Live heap after |
| --- | --- | --- | --- | --- | --- |
| 1 | 0.90 to 0.92 s | 0.18 s | 0.8 to 1.0 ms | 6.7 ms | 4 MiB |
| 2 | 0.90 to 0.94 s | 0.34 s | 1.0 to 1.3 ms | 4.1 ms | 4 MiB |
| 4 | 1.15 to 1.18 s | 0.9 s | 1.9 to 2.3 ms | 9.3 ms | 5 MiB |
| 8 | 1.93 to 1.96 s | 2.1 s | 2.1 to 2.4 ms | 26.8 ms | 6 MiB |

No goroutine remained afterwards. 84% of the time spent waiting for locks was for the one lock that creates worktrees one at a time across all repositories. The lock every execution shares, including checkpoint encoding, was a small part. The worktree lock prevents Git's own locking errors and costs under a second here, so it stays. It would matter when several executions start at once in very large repositories.

These runs measure the application. Harness processes were scripted, so their memory and CPU are not included.

## Memory

### Why RSS grew in the soak

The 24-execution desktop soak went from 254 to 310 MiB. Scripted executions with and without DuckDB separate the causes:

| 60 scripted executions | Live Go heap | RSS |
| --- | --- | --- |
| Without DuckDB | 3.2 → 5.4 MiB | 31 → 49 MiB |
| With DuckDB | 4.5 → 6.9 MiB | 72 → 209 MiB after 15, then 208 to 234 |

The number of goroutines stayed stable. The rise happens once, while DuckDB fills, and then levels off. This explains the pattern but does not rule out a slow leak over hours.

### The 150-execution soak

One desktop session with AgentMock at `6723311`, development build, all 150 issues left in review until the end.

| After | RSS | Page heap | Page nodes | Open files without worktree locks |
| --- | --- | --- | --- | --- |
| Round 1 | 264 MiB | 11.5 MiB | 2,026 | 74 |
| Round 50 | 351 MiB | 12.8 MiB | 2,124 | 78 |
| Round 100 | 401 MiB | 19.3 MiB | 2,224 | 78 |
| Round 150 | 452 MiB | 37.9 MiB | 2,324 | 81 |
| All stopped | 433 MiB | not sampled | not sampled | 83 |

Threads stayed near 60, listeners at 332 and child processes at 0. Stopping the issues released all 600 worktree locks.

The physical footprint of the application was sampled from round 65 on. It moved between 135 and 238 MB, and the last sample was the highest. Another 92 to 186 MB of allocator memory was marked reclaimable: freed, but still counted in RSS. `soak.mjs` now reports the footprint too, because RSS alone cannot show a leak.

The page heap is an open finding. It stayed near 13 MiB for 60 rounds and then grew faster than the number of issues, while the number of nodes grew by two per issue. Whether this is data the board needs or something kept by mistake was not investigated.

### DuckDB

- Its indexes hold 46.5 MiB against less than 3 MiB of table data. There are 70 index structures, and 57 of them enforce keys and uniqueness.
- The physical footprint is 60 to 110 MiB, so RSS overstates the cost.
- Changing `threads`, `memory_limit` or `allocator_flush_threshold` did not lower it. Dropping the 11 other indexes freed 7 MiB inside DuckDB and nothing measurable in the footprint.

No setting and no index was changed. Reducing this cost means changing the schema or opening DuckDB later, which is an architectural decision.

### Conversations

Opening a chat loads its last 500 messages with all tool output. The largest recorded conversation has 44 messages and 48 KB, so paging would gain nothing measurable and was not added.

### Finished executions

Executions are never dropped from memory while the application runs. The 47 recorded ones retain 5.0 MiB. That is slow growth and does not explain the soak, but it has no bound.

## Tokens

From 151 recorded turns that report usage. Another 16 do not, and are excluded rather than counted as zero.

| Kind | Tokens | Share |
| --- | --- | --- |
| Cache reads | 74.8 M | 95.4% |
| Cache writes | 1.93 M | 2.5% |
| Fresh input | 1.26 M | 1.6% |
| Output | 0.41 M | 0.5% |

- The largest execution processed 52.6 M tokens in 19 turns. Its reported cost is 11.04 USD, but 11 of those turns report no cost, so the real figure is unknown.
- Codex review is the largest consumer: 47 turns and 32.9 M cache reads.
- Agents ran into `tsc: command not found` eight times. The preflight had already detected missing dependencies of this kind, but wrote them only to the owner's log. No golangci-lint failure appears in the recorded events.

## Reproduce

Run from `app/`:

```sh
go test -run '^$' -bench IdleHeartbeat -benchmem ./internal/service/issues
go test -run '^$' -bench 'ChatMemory|CriticalWriteUnderStreaming|ExecutionEventPersistence' -benchmem ./internal/store/sqlite
go test -run '^$' -bench TranscriptTextDeltas -benchmem ./internal/service/chat
```

For a figure before a change, map the changed file to its `git show <fix>^:<path>` copy in a JSON overlay and pass it with `-overlay`. `tests/ui/run.sh` with `soak.mjs` and `SOAK_ROUNDS` runs the desktop soak with AgentMock and an isolated data directory.

The scripted 60-execution memory run, the DuckDB index comparison, the replay of recorded turns, the concurrency run and the startup measurement used temporary programs that are not in the repository. Owner data was only read.

## Not tested

- Any live harness turn on this branch, and therefore any token or latency saving
- Harness process memory during a real turn
- Concurrent executions with real harnesses, in one repository, or in very large ones
- Project switching, persistent sessions on against off
- Startup and idle with a large database, the packaged application under load
- Frontend rendering of very long traces, boards and conversations
- Git latency in large repositories
- Telemetry ingestion under sustained overload
- Intel Macs, 8 GB machines, other macOS versions

## Assessment

| Decision | Status |
| --- | --- |
| Merge | NO-GO until CI is green on the exact head and someone else has reviewed the changes |
| Production | NO-GO. The untested scenarios above include the main memory, startup and endurance targets |

One engineer made and verified these changes. No independent verification has taken place.
