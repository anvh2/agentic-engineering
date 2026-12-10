# M1 stabilization checkpoint and handover

Program branch `qa/m1-stabilization`, draft PR #168, from master `04cb3947baf4260d3699489abf96f6fc9658b303` (PR #154). Code described here ends at `c4e89da`; `git log origin/master..HEAD` lists the increments. Merging and release acceptance belong to the owner.

## Status

| Gate | Assessment | Reason |
| --- | --- | --- |
| Stabilization merge | Pending | Needs the race suite and CI green on the final revision, and a review by someone who did not write the fixes |
| Production release | NO-GO | Packaged application, native harness turns on this branch, long soak, 8 GB machine and other macOS versions are not exercised |

Codex was unavailable after the first increment. Its handover covered #163 and the draft of this file. The same engineer wrote and verified every later fix, so red/green evidence exists but independent verification does not.

## Findings and fixes

Severity reflects the effect on an owner's data, delivery or machine; for #163 to #167, #172 and #173 it is assigned here, not in the issue. "Red" means the regression test failed against the previous source through `go test -overlay`.

| Issue | Severity | Root cause | Fix | Regression evidence |
| --- | --- | --- | --- | --- |
| #163 | medium | CI named test files one by one; two were missing | `5528dbd` runs the package's discovery command | 8 of 8 files scheduled |
| #164 | high | Startup compared only the newest migration version | `6d320b2` requires the ledger to be exactly 1..current | `TestOpenRefusesMissingMigrationLedgerEntry`, red |
| #165 | low | Per-repository locks were never released from the map | `96b50f1` counts references | delivery engine tests, red |
| #166 | medium | Each streamed fragment copied the whole transcript | `9a76181` uses a builder | `TestStreamedTranscriptDoesNotCopyEveryPrefix`, red |
| #167 | high | An externally merged pull request was credited without comparing its head | `96b50f1` compares the head before crediting | `TestMergedProviderHeadMustMatchTheDelivery`, red |
| #169 | high | The turn waited for output pipes inherited by descendants, not for the harness | `c7f3fef` owns the pipe, bounds the drain, ends identified descendants on Stop | `process_test.go`; `RunProcess` cases red. The descendant test timed out on the old source before reporting its own failure |
| #170 | high | Writing to a harness that does not read had no deadline | `c7f3fef` (sessions), `c4e89da` (Chat) end the write with the context | `TestPersistentStopWhileTheHarnessIgnoresItsInput`, `TestCancelledPromptReturnsWhenTheAdapterIgnoresItsInput`, red |
| #171 | high | Delivery compared the head but not the base branch of a pull request | `96b50f1` refuses a retargeted pull request | `TestARetargetedPullRequestIsNotDelivered`, red |
| #172 | medium | Cache share divided counters from different rows | `9680a5b` uses complete pairs only and otherwise reports unavailable | `usage-totals` test |
| #173 | medium | Desktop scripts logged failures but exited 0 | `815e948` propagates failure | Passing run exits 0 (30/30 and 22/22). A failing run has not been exercised |
| #174 | high | Workspace inspection depended on configuration inside a submodule | `8086c50` records and compares submodules explicitly | `submodule_test.go`, red |
| #175 | medium | An idle heartbeat rewrote the complete checkpoint | `614e1cc` saves only when the execution changed | `TestHeartbeatSavesOnlyProgress` |

#122 (orphaned process group) is explained by the #169 mechanism. Cleanup after an application crash and restart is still open there. #148 (completed Codex turn reported as lost) was already fixed on master by `94279ff` and is covered by `TestPersistentCodexCompletedThenExitedIsNeverReportedLost`.

## Measurements

| Measure | Before | After | Conditions |
| --- | --- | --- | --- |
| Chat transcript allocation | 140,958,641 B, 2,058 allocs, 9.15 ms | 514,850 B, 22 allocs, 0.049 ms | Go benchmark, 128 KiB reply in 2,048 fragments |
| Checkpoint bytes per idle heartbeat | 822,695 | 0 | Go benchmark, checkpoint sized like the largest recorded one |
| Heartbeat windows without recorded activity | 1,131 of 2,054 (55%) | not remeasured | Read-only query of recorded executions |

Desktop, one AgentMock run on macOS arm64 with `wails dev` near `614e1cc`: application maximum RSS 269 MiB, mean CPU 27.3%, UI latency p95 9.1 ms and p99 31.7 ms, one long task. This is one short run of the development build, with no before value. It excludes WebView and harness processes, so it says nothing about total memory of a real turn.

DuckDB opened on a scratch copy adds about 145 MB RSS and 39 threads, stays flat when idle and accounts for 27 MB itself. Changing its `threads` or `memory_limit` did not lower RSS, so no setting was changed.

## Coverage by domain

| Domain | Exercised | Not exercised |
| --- | --- | --- |
| A Runtime and execution | Loop bounds read; interrupt, retry, crash and restart suites | Runaway loop inside one native turn |
| B Environment | macOS arm64, Go 1.26.11, Node 22 | Intel, other macOS versions, missing or outdated tools end to end |
| C Collaboration and review | Review gate read; snapshot and independence tests | Full cycle with real harnesses on this branch |
| D Process lifecycle | Exit, Stop, escaped descendants, stalled input, identity reuse | Descendants left when the application itself is killed |
| E Memory and resources | Transcript, checkpoint, DuckDB, one desktop run | Soak over hours, 8 GB machine, repeated project switching |
| F Token efficiency | Cache share arithmetic, prompt fixtures | Native token cost before and after |
| G Workspace isolation | Submodules, snapshots, ownership tests | Very large repositories, full disk |
| H Delivery | Retarget, external merge, crash at each step | A real GitHub pull request; the provider was a fixture |
| I Storage | Ledger gap, drift, repair, recovery | Full disk, power loss during migration |
| J Security | Loopback authentication, scope revocation, redaction and bounds read; submodule case attacked locally; `govulncheck` 0 called, `npm audit` 0 | External penetration test, signed package |
| K Desktop UI | 30 workflow and 22 navigation checks; listeners, timers and React roots read, no accumulation found | VoiceOver, packaged WebView |
| L Observability | Unavailable counters stay unavailable; telemetry suites | Telemetry loss under sustained load |

"Read" means code inspection without an attempt to break it.

## Residual risks and proposals

1. One undecodable execution checkpoint stops the whole runtime from starting. Failing closed protects data but blocks every project. Proposal: quarantine the bad execution and show it. This changes product behavior, so it needs a decision.
2. A turn may run for four hours and nothing bounds repeated commands inside it. Proposal: decide a limit and its default.
3. GitHub's merge call can pin the head but not the base. A retarget between the last check and the merge remains possible. Branch protection on the target is the effective control.
4. Processes left running by a turn that completes normally are not ended; only Stop ends them. Some are intentional, such as development servers.
5. Submodules nested inside a submodule are not compared.
6. DuckDB has no explicit memory cap.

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

For a red result, map the changed file to its `git show <fix>^:<path>` copy in a JSON overlay and pass it with `go test -overlay`. The desktop run is `app/tests/ui/run.sh`; use an isolated data directory and AgentMock.

## Next actions

1. Record the race suite, lint and CI result on the final revision.
2. Have another engineer verify the fixes, starting with #169, #170, #171 and #174.
3. Measure a soak with repeated executions: RSS, descriptors, goroutines, child processes.
4. Exercise the packaged build.
5. Obtain decisions on residual risks 1 and 2.
