# M1 stabilization checkpoint and handover

> **Historical** (last changed 2026-12-10). Kept as evidence; may not match `master`. Current docs: [map](../../README.md).

Program branch `qa/m1-stabilization`, draft PR #168, from master `04cb3947baf4260d3699489abf96f6fc9658b303` (PR #154). Code described here ends at `310aa5d`; `git log origin/master..HEAD` lists the increments. Merging and release acceptance belong to the owner. Performance evidence is in [performance-engineering.md](performance-engineering.md).

## Status

| Gate | Assessment | Reason |
| --- | --- | --- |
| Stabilization merge | NO-GO until two conditions are met | Every local gate below passes. Missing: a green CI run on macOS, and a review by someone who did not write the fixes |
| Production release | NO-GO | No native harness turn on this branch, no signed or notarized package, no soak over hours, no 8 GB machine, no other macOS version or Intel |

Codex was unavailable after the first increment. Its handover covered #163 and the draft of this file. The same engineer wrote and verified every later fix, so red/green evidence exists but independent verification does not.

### Verification on `54af4d8`

The three commits after it (`6723311`, `6fe7a8f`, `310aa5d`) passed their own race tests. The complete suite for `310aa5d` had not finished when this was written.

| Gate | Result |
| --- | --- |
| `go vet ./...` and `go test -race ./...` | Pass, 46 packages; `tests/execution` takes 638 s |
| Tagged suites from CI: agentmock isolation, DuckDB integration, execution on DuckDB, collaboration, recovery and agent integration | Pass |
| golangci-lint 2.15.0, gofmt, tagged `go vet` | Clean |
| Frontend typecheck and tests | Pass, 12 tests |
| govulncheck | 0 vulnerabilities called; 3 in imported packages and 1 in required modules are not called |
| Desktop workflow and navigation (AgentMock, at `6723311`) | 30/30 and 22/22 |
| Soak of 150 executions (at `6723311`) | Pass |
| Production build (`wails build`, unsigned, at `287f43c`) | Builds, 80 MB. Starts on an empty data directory, applies 37 migrations, idles near 145 MiB RSS with no child process, exits within a second of SIGTERM |
| Loopback endpoints of that build | No route answers without a credential; a foreign Host or Origin is refused |
| GitHub CI | No result. The macOS jobs of `05fc786` and of two earlier heads were cancelled before any step because no hosted runner was available; the Ubuntu DuckDB job passed. The last macOS run that executed, on `815e948`, failed on the launch guard described below |

## Findings and fixes

Severity reflects the effect on an owner's data, delivery or machine; for #163 to #167, #172 and #173 it is assigned here, not in the issue. "Red" means the regression test failed against the previous source through `go test -overlay`.

| Issue | Severity | Root cause | Fix | Regression evidence |
| --- | --- | --- | --- | --- |
| #148 | low | Waiting on a reply and on the process exit at once chose at random | `f2bac17` takes a reply that was already read | `TestCodexReplyReadBeforeTheExitIsKept`, red |
| #163 | medium | CI named test files one by one; two were missing | `5528dbd` runs the package's discovery command | 8 of 8 files scheduled |
| #164 | high | Startup compared only the newest migration version | `6d320b2` requires the ledger to be exactly 1..current | `TestOpenRefusesMissingMigrationLedgerEntry`, red |
| #165 | low | Per-repository locks were never released from the map | `96b50f1` counts references | delivery engine tests, red |
| #166 | medium | Each streamed fragment copied the whole transcript | `9a76181` uses a builder | `TestStreamedTranscriptDoesNotCopyEveryPrefix`, red |
| #167 | high | An externally merged pull request was credited without comparing its head | `96b50f1` compares the head before crediting | `TestMergedProviderHeadMustMatchTheDelivery`, red |
| #169 | high | The turn waited for output pipes inherited by descendants, not for the harness | `c7f3fef` owns the pipe, bounds the drain, ends identified descendants on Stop; `d7455ed` lists them through the kernel | `process_test.go`; `RunProcess` cases red. The descendant test timed out on the old source before reporting its own failure |
| #170 | high | Writing to a harness that does not read had no deadline | `c7f3fef` (sessions), `c4e89da` (Chat) end the write with the context | `TestPersistentStopWhileTheHarnessIgnoresItsInput`, `TestCancelledPromptReturnsWhenTheAdapterIgnoresItsInput`, red |
| #171 | high | Delivery compared the head but not the base branch of a pull request | `96b50f1` refuses a retargeted pull request | `TestARetargetedPullRequestIsNotDelivered`, red |
| #172 | medium | Cache share divided counters from different rows | `9680a5b` uses complete pairs only and otherwise reports unavailable | `usage-totals` test |
| #173 | medium | Desktop scripts logged failures but exited 0 | `815e948` propagates failure | A navigation run forced to read blank pages exits 1; a passing run exits 0 |
| #174 | high | Workspace inspection depended on configuration inside a submodule | `8086c50` records and compares submodules explicitly | `submodule_test.go`, red |
| #175 | medium | An idle heartbeat rewrote the complete checkpoint | `614e1cc` saves only when the execution changed | `TestHeartbeatSavesOnlyProgress`; `TestStopKeepsPartialWorkAndRetryResumes` fails with the heartbeat off |
| #175 (second part) | medium | The heartbeat still encoded the checkpoint to learn that nothing had changed | `25b04b6` marks an execution when it changes | `heartbeat_progress_test.go`, red when a mark is removed |
| #122 | high | Processes of a harness that ended normally, or of an application that crashed, kept running | `df2a5e2` ends what a finished harness left; `9484b92` records each process tree and ends the recorded, positively identified ones at the next start | `leftovers_test.go`, red; `orphans_test.go` |
| #176 | low | Chat reported a missing working folder or an unverified login as a harness failure | `960e0de` names the cause | `target_test.go`, `login_test.go`, red |
| #177 | high | One unreadable execution record stopped every project from starting | `cfd8a2b` sets that execution aside with its original bytes; it cannot resume, retry or deliver. Damage to the database or its migrations still stops startup | `quarantine_test.go`, four kinds of damage, red |
| #178 | high | Nothing inside a turn bounded repetition, silence or duration below four hours | `867c00c` adds limits, see the performance report | `guard_test.go`, `turn_limits_test.go` |
| #179 | medium | A chat reminder loaded all tool output of the conversation | `e8b0d90` reads only what the reminder uses | `BenchmarkChatMemory` |
| #180 | high | The files of a submodule inside a submodule were not compared, and an unreadable submodule was recorded as unchanged | `3c63fa3` compares at every depth and fails when it cannot read | `TestNestedSubmodulesAreVerified`, `TestUnreadableSubmoduleIsNotCaptured`, red |
| #181 | high | A pull request retargeted while it was being merged was credited as delivered | `aaf4730` checks the pull request as it was merged | `TestARetargetedPullRequestIsNotDelivered`, red |
| #182 | medium | Agents were not told which tools the preflight found missing | `54af4d8` names them in each turn | `TestAgentsAreToldWhatTheirWorktreesLack`, red |
| #183 | medium | The preflight read repository manifests without a size limit and followed links out of the worktree | `6723311` reads only regular files inside the worktree, up to 4 MiB | `TestManifestsAreReadOnlyFromRegularFilesOfTheWorktree`, red |
| #184 | high | Settings stored in a repository could make a reviewed patch show other content than the snapshot holds | `6fe7a8f` makes the application and both agents read stored objects only | `TestSnapshotsShowWhatIsStored`, red |

Without an issue: `298a49b` makes an existing data directory private (0700) at startup, which also protects the telemetry files DuckDB recreates with wider permissions.

The original #148 race was fixed on master by `94279ff`.

#177 and #178 follow decisions the Engineering Director recorded on PR #168.

### Regressions this program introduced and caught

The first complete race run, on `c4e89da`, failed two tests that the earlier filtered runs had left out:

- `TestEveryHarnessLaunchSiteIsGuarded` (also red in CI on `815e948`): `c7f3fef` started `/bin/ps` outside the launch guard. `d7455ed` reads the process table from the kernel, so nothing is started and the guard is unchanged.
- `TestStopKeepsPartialWorkAndRetryResumes`: it waited for an idle turn to rewrite its checkpoint, which #175 stopped on purpose. Crash recovery does not read that time, so the test now requires the turn's own progress in the stored checkpoint.

## Measurements

| Measure | Before | After | Conditions |
| --- | --- | --- | --- |
| Chat transcript allocation | 140,958,641 B, 2,058 allocs, 9.15 ms | 514,850 B, 22 allocs, 0.049 ms | Go benchmark, 128 KiB reply in 2,048 fragments |
| Checkpoint bytes per idle heartbeat | 822,695 | 0 | Go benchmark, checkpoint sized like the largest recorded one |
| Heartbeat windows without recorded activity | 1,131 of 2,054 (55%) | not remeasured | Read-only query of recorded executions |

A longer soak of 150 executions, startup, idle and concurrency figures are in the [performance report](performance-engineering.md).

Desktop workflow, one AgentMock run on macOS arm64 with `wails dev` at `14cae17`: application maximum RSS 276 MiB, mean CPU 26.3%, UI latency p95 9.0 ms and p99 27.1 ms, one long task.

Soak of 24 consecutive executions in one application session (`tests/ui/soak.mjs`):

| After | RSS | Threads | Open files | of which worktree locks | Children | Page heap | Listeners |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Round 1 | 254 MiB | 61 | 78 | 4 | 0 | 8.3 MiB | 332 |
| Round 12 | 264 MiB | 59 | 122 | 48 | 0 | 9.2 MiB | 332 |
| Round 24 | 309 MiB | 60 | 174 | 96 | 0 | 9.5 MiB | 332 |
| All stopped | 310 MiB | 60 | 78 | 0 | 0 | not sampled | not sampled |

An issue in review keeps its worktrees locked on purpose (#128), one open file per worktree. RSS moved between 254 and 310 MiB without a steady slope; a previous 24-round run ended at 279 MiB. Minutes of mock executions cannot exclude a slow leak over hours. All desktop figures are for the development build, have no before value and exclude WebView and harness processes, so they say nothing about the memory of a real turn.

DuckDB opened on a scratch copy adds about 145 MB RSS and 39 threads, stays flat when idle and accounts for 27 MB itself. Changing its `threads` or `memory_limit` did not lower RSS, so no setting was changed.

## Coverage by domain

| Domain | Exercised | Not exercised |
| --- | --- | --- |
| A Runtime and execution | Turn limits with AgentMock and a replay of 163 recorded turns; interrupt, retry, crash and restart suites | Turn limits with a live harness |
| B Environment | macOS arm64, Go 1.26.11, Node 22 | Intel, other macOS versions, missing or outdated tools end to end |
| C Collaboration and review | Review gate read; snapshot and independence tests | Full cycle with real harnesses on this branch |
| D Process lifecycle | Exit, Stop, escaped descendants, stalled input, identity reuse, leftovers of a normal exit, orphans of a crash | The recovery of orphans in the packaged application |
| E Memory and resources | Transcript, checkpoint, DuckDB, startup, idle, up to eight concurrent executions, 150-execution soak | Hours of use, 8 GB machine, repeated project switching, persistent sessions |
| F Token efficiency | Cache share arithmetic, prompt fixtures | Native token cost before and after |
| G Workspace isolation | Submodules at every depth; 45 attempts to run code from repositories planted in a worktree, none ran; snapshots and ownership tests | Very large repositories, full disk during capture |
| H Delivery | Retarget before and during the merge, external merge, crash at each step | A real GitHub pull request; the provider was a fixture |
| I Storage | Ledger gap, drift, repair, recovery; upgrade on a full disk image at 22 free-space levels, no rows lost and every database opened once space returned; kill and restart of the desktop application | Power loss |
| J Security | Loopback authentication, turn credentials from issue to revocation, redaction and bounds read; submodule case attacked locally; arguments of every process launch read, none reaches a shell unquoted; `govulncheck` 0 called, `npm audit` 0 | External penetration test, signed package |
| K Desktop UI | 30 workflow and 22 navigation checks; listeners, timers and React roots read, no accumulation found | VoiceOver, packaged WebView |
| L Observability | Unavailable counters stay unavailable; telemetry suites | Telemetry loss under sustained load |

"Read" means code inspection without an attempt to break it.

## Residual risks

1. GitHub's merge call can pin the head but not the base. A pull request retargeted at that moment is still merged into the other branch; it is now reported as "review required" and not credited. Branch protection on the target is the effective control.
2. A process started less than five seconds before the application crashes may not be recorded, and a daemon that detaches completely before it is listed is not ended.
3. With persistent sessions, commands an agent leaves in the background live until the session closes.
4. The silence limit does not apply to Codex, because its stream can leave out a running command. The other limits do.
5. The turn limits were validated against recorded turns, not against a live harness.
6. All harnesses share one credential for sending telemetry, so an agent could attach false telemetry to another execution's trace. Telemetry is marked as provider evidence and does not feed the usage ledger, budgets or delivery.
7. Finished executions stay in memory until the application restarts, about 0.1 MiB each.
8. The memory of the interface page grew from 11.5 to 37.9 MiB over 150 executions in one session, and the cause is not known.
9. An agent allowed to change a repository's own Git configuration can influence how files are checked out. The stored patch still shows the real content.
10. DuckDB has no explicit memory cap. See the performance report for why none was set.

## Threat model

The desktop owner controls acceptance and delivery policy. Agents receive a scoped turn identity. Repository content, tool results and remote Git providers are external inputs. The desktop bridge, loopback MCP and OTLP handlers, native child processes, Git adapter and database each cross a trust boundary. Protect worktree contents, reviewed snapshot identity, execution credentials, evidence integrity and the usage ledger. Review host and bearer validation, scope revocation, redaction, input limits, worktree isolation and policy gates. Check existing defensive assertions using synthetic credentials and fixtures.

## Cycle 1 · CI discovery

Source `04cb394`. Comparing the macOS workflow with the package test directory showed 6 of 8 frontend files scheduled. Reviewer independence and saved skill exclusions were missing (#163). CI now uses the package's existing discovery command. Locked install, typecheck, all eight files, production frontend build, Go vet and both Python efficiency tests passed locally. Vite emitted its existing bundle-size warning (692.66 kB raw JS). These checks exercised a macOS arm64 development host. Packaged interaction, the Go race suite and remote CI are separate gates.

## Reproduce

```sh
cd app/frontend && npm ci && npm run typecheck && npm test && npm run build
cd .. && gofmt -l . && go vet ./... && go test -race -timeout 90m -p 2 ./...
go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0 run ./...
go test -race ./internal/external/agent ./internal/external/acpclient ./internal/external/workspace ./internal/service/deliveries ./internal/service/issues
```

For a red result, map the changed file to its `git show <fix>^:<path>` copy in a JSON overlay and pass it with `go test -overlay`. The desktop run is `app/tests/ui/run.sh`; it uses an isolated data directory and AgentMock. Add `soak.mjs` with `SOAK_ROUNDS` for the soak.

## Next actions

1. Obtain a green macOS CI run on the branch head.
2. Have another engineer verify the fixes, starting with #169, #170, #171, #174, #177, #178, #180, #181 and #184.
3. Run one full collaboration cycle with real harnesses, after the owner authorizes the inference.
4. Run `tests/ui/soak.mjs` for hours, and the signed package on an 8 GB machine.
5. Measure the items listed as not tested in the performance report, starting with startup, idle CPU and the process tree with WebView.
