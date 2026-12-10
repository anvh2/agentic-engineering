# Performance engineering report

Companion to the [stabilization checkpoint](stabilization-qa.md), which holds the security findings, the gate results and the exact-head CI status. This file holds only performance evidence. Branch `qa/m1-stabilization`, draft PR #168.

All figures come from one machine: MacBook Pro M2, 8 cores, 16 GB, macOS 15.7.9, Go 1.26.11. No other hardware or macOS version was tested. A figure that was not measured is written as "not measured", never as zero.

## Summary

- An idle turn no longer costs anything to checkpoint. The heartbeat used to encode about 1 MB every time, whether or not the turn had progressed.
- A chat reminder reads 2.4 MB instead of 40 MB from a long conversation.
- A native turn now has limits on time, silence, repeated failures and tool calls. Replaying 163 recorded turns through them stopped none.
- The memory growth seen in the soak is mostly DuckDB reaching its working size, not a leak. The Go heap grows by about 2 MiB over 60 executions.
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
| Idle memory including WebView below 250 MiB | Not measured | The packaged application alone idles near 145 MiB RSS; WebView was not included |
| Idle CPU below 1% | Not measured | |
| Cold startup below 3 s | Not measured | |
| Eight-hour soak | Not run | Longest so far: 24 desktop executions, 60 scripted ones |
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

## Memory

### Why RSS grew in the soak

The 24-execution desktop soak went from 254 to 310 MiB. Scripted executions with and without DuckDB separate the causes:

| 60 scripted executions | Live Go heap | RSS |
| --- | --- | --- |
| Without DuckDB | 3.2 → 5.4 MiB | 31 → 49 MiB |
| With DuckDB | 4.5 → 6.9 MiB | 72 → 209 MiB after 15, then 208 to 234 |

The number of goroutines stayed stable. The rise happens once, while DuckDB fills, and then levels off. This explains the pattern but does not rule out a slow leak over hours.

### DuckDB

- Its indexes hold 46.5 MiB against less than 3 MiB of table data. There are 70 index structures, and 57 of them enforce keys and uniqueness.
- The physical footprint is 60 to 110 MiB, so RSS overstates the cost.
- Changing `threads`, `memory_limit` or `allocator_flush_threshold` did not lower it. Dropping the 11 other indexes freed 7 MiB inside DuckDB and nothing measurable in the footprint.

No setting and no index was changed. Reducing this cost means changing the schema or opening DuckDB later, which is an architectural decision.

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

The scripted 60-execution memory run, the DuckDB index comparison and the replay of recorded turns used temporary programs that are not in the repository. The last two read the owner's databases without writing to them.

## Not tested

- Any live harness turn on this branch, and therefore any token or latency saving
- WebView memory, and harness process memory during a real turn
- Two, four or eight concurrent executions, project switching, persistent sessions on against off
- Startup time, idle CPU, the packaged application under load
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
