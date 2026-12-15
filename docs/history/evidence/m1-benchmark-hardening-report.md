# M1 benchmark-driven runtime hardening

> **Historical** (dated 2026-12-12). Kept as evidence; may not match `master`. Current docs: [map](../../README.md).

Date: 2026-12-12. Pull request: #168. Issues: #185 to #191. Source of the findings: [Benchmark V1](../../../benchmarks/native-vs-antra/report.md).

All evidence below is deterministic: recorded native streams, fault injection and scripted agents. No native inference was run for validation. The development of F6 and F5 ran through Antra itself with real agents (see [Dogfooding](#dogfooding)).

## Findings

| Finding | Root cause | Change | Regression tests | Residual risk |
| --- | --- | --- | --- | --- |
| F7, #185: a successful Claude turn was marked failed and lost usage | Confirmed from the recorded T03-C1 stream: background work wakes the session, so one process reports several results | Continuation results count as one turn; replays change nothing; usage is added once | `claude_continuation_test.go`, `turn_continuation_test.go`, `guard_test.go` | No independent review yet |
| F6, #186: a running review ended as "stopped by the Director" | **Unresolved for the original T02-C2 incident.** The records show only that nobody pressed Stop | The first cause of a stop is kept and shown, and the Director is named only after a Stop request | `stop_cause_test.go`, `cause_test.go` | The same incident can happen again; it will now name its cause |
| F1, #187: verification the repository cannot do | Confirmed: preflight advised `npm ci` without a lockfile and for packages without dependencies | Advice follows what the package declares and where its lockfile is | `preflight_test.go` | Advice only; it does not install anything |
| F5, #188: valid evidence rejected | Confirmed: command matching on criterion text | Owner decision: Acceptance Criteria is removed; migration 038 keeps old criteria in the description | [Contract](acceptance-criteria-removal.md) and its tests | The quality of a review rests on the reviewer |
| F3, #189: processes and usage after a crash | Confirmed: macOS does not end orphans, and Claude usage was only read from the stream | Usage of the lost Claude turn is read from its transcript as a lower bound. A [watcher process](proposals/crash-process-containment.md) ends the orphans within seconds, without a restart | `claude_transcript_test.go`, `TestLostClaudeTurnDoesNotUnsettleTheNextTurn`, `orphan_watcher_test.go` | A command that left its process group after the last scan survives, as before. If the watcher is killed, the next start cleans up |
| F2, #190: a budget stop without its reason | Confirmed: Claude's budget result has an error subtype and no text | Recorded as the budget, with the cause `BUDGET` | `claude_budget_test.go`, `hard_budget_test.go` | Depends on the subtype name of the installed CLI |
| F4, #191: duplicate evidence row keys | Confirmed in the old code: two lists used the criterion ID as key | None needed: both lists were removed with #188. Other lists use a turn, review, path or position | Thirteen real executions opened in a development build, no console error | None known |

## Simplifications the owner asked for

- One worktree per issue and repository, shared by Developer and Reviewer ([ADR-012](../../architecture/decisions.md)).
- The Developer's final response is the handoff; `claim_task` and the second handoff turn are gone ([ADR-013](../../architecture/decisions.md)).
- The Execution Report page is merged into the Execution tab.

## What was checked

The result of the complete suite on the final commit is in the pull request description. It covers `go vet` and `go test -race` for all packages, every tagged suite that CI runs, and the frontend type check, tests and build.

Tests that still expected the old behavior were found late and are fixed:

- Two tests with build tags, broken by the removal of Acceptance Criteria, were found only in the CI logs.
- Five execution tests, broken by ADR-013 and #187, were found only by the complete race suite. They expected `send_message` in the Developer's prompt and install advice for a package without dependencies.

## Known limits

- With a shared worktree, files that Git ignores are visible to the Reviewer. A change that works only because of them is no longer caught by a clean checkout.
- With opt-in persistent sessions, a background command a finished turn left behind can still write. A write during a review is detected and discards the verdict, but it is not prevented.
- Reviewer worktrees of earlier versions stay on disk until someone removes them.
- `TestPersistentCodexInterruptedTurnKeepsPartialUsage` allows 300 ms for a process start and can fail on a loaded machine.

## Dogfooding

F6 (AEP-18) and F5 (AEP-20) were developed and reviewed in Antra. The rest was implemented directly, by owner decision.

| # | Observation | State |
| --- | --- | --- |
| D-01 | Issues have no dependency field, so the order is kept by hand | Open |
| D-02 | Two worktrees per issue | Fixed by ADR-012 |
| D-03 | `tests/execution` needs more than 10 minutes with the race detector, too long for one agent command | Open |
| D-04 | The Developer's sandbox cannot bind `127.0.0.1`, so MCP-backed tests did not run there | Open |
| D-05 | An agent piped a check into `head` although the instructions forbid it | Observation |
| D-06, D-07 | Valid commands were not accepted as evidence; a twice approved issue was recorded as failed | Fixed by #188 |
| D-08 | The Reviewer passed a requirement that no test covered; found by a human reading the diff | Open |
| D-09 | A flaky Codex test, see Known limits | Open |
| D-10 | The delivery commit does not name the agents that wrote it | Open |
| D-11 | A productive turn was stopped at 200 tool calls, without a handoff; the agent does not know how many are left | Open |
| D-12 | An open window does not show issues created in another one until it reloads | Open |
| D-13 | A migration would have lost data of executions active at a crash; found by a human before review. The issue text had named too few states | Fixed in AEP-20 |
| D-14 | The Developer wrote its handoff as a file in the repository | Expected to stop with ADR-013; not yet observed |

Human intervention was needed in both issues: one comment and retry for AEP-18, and a diff review, a comment and a retry for AEP-20.
