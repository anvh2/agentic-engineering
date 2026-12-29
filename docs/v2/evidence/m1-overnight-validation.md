# M1 overnight validation (2026-12-24)

Target: `hardening/m1-alpha3` after PR #240 (core stabilization, merged as
`c860bdcc`) and PR #241 (UI redesign, merged as `c1c9b931`). The native runs
used the code of PR #241's head `098af5b7`. This round validates Antra's pipeline with real
agents: Direct Chat, issue execution with an independent reviewer, Stop then
Continue (ADR-019), an application restart mid-work and human acceptance.

**Verdict: CONDITIONAL GO.** Every mandatory pipeline scenario that can run
without the Owner's app passed with real native agents. Two things were not
verified: the macOS Wails UI driven end to end with real agents, and fault
injection against a real provider (rate limit, quota, provider error). The
UI was verified against real Go handlers and against mock bindings only.

## Evidence classes

| Class | What it means here |
|---|---|
| Mock | Frontend tests and visual QA against mock Wails bindings; the `agentmock` Go suites. No provider call. |
| Build | typecheck, Vite build, gofmt, `go vet` (all build tags), `go build -tags agentmock`. |
| Integration | Go race suites with SQLite; the opt-in UI e2e (`npm run test:e2e`) that drives the real Go handlers over HTTP with a temporary data directory. |
| Authenticated native | Real Claude Code and Codex sessions on the Owner's subscription, launched by the Antra runtime in an isolated test instance (`tests/native`, build tag `nativeacceptance`). |

## Isolation

- The Owner's running Antra instance, its data directory and its agents were
  not touched. Every native run used its own QA data directory (SQLite), a
  scratch lab repository (`antralab`, baseline `e59bf3e`, packages
  `ratelimit`, `slug`, `inventory`) and hidden tests the agents could not see.
- The runtime created each issue's worktree under the lab's `.worktrees/`.
  After all runs the lab's canonical checkout was still at `e59bf3e` with a
  clean status.
- Global Claude and Codex configuration was not changed. The Claude ACP
  adapter (claude-agent-acp 0.115.0) was used read-only from the Owner's data
  directory.
- No permission request was approved automatically; none was raised by the
  lab tasks.
- Versions: Claude Code 2.1.332, codex-cli 0.179.0, knowledge pack
  `engineering-knowledge` (local checkout), Go 1.26.12.

## Native scenarios

| Scenario | Agents | Result | Elapsed | Evidence |
|---|---|---|---|---|
| Direct Chat, two turns | Claude (`claude-sonnet-5-5`) | PASS | 3.5 s, 3.1 s | Turn 1 context 9,963 tokens, $0.0405. Turn 2 reused the same native session: context 10,618, cache read 19,839, $0.0476. The 2026-12-18 baseline was about 25k context tokens. |
| T1 issue execution and review | Claude developer, Codex reviewer | PASS | 9m08s | Three review rounds. Codex requested changes twice for real defects the agent's own tests missed (four floating-point accounting bugs, then a refill boundary at exactly 290 ms), reproducing each through the public API; it approved revision `7fbe714`. Hidden tests, gofmt, vet and race PASS. One native session per agent for the whole issue (Claude `8625234a…`, Codex `01a2a5a9…`). |
| T4 Stop, then Continue | Codex developer, Claude reviewer | PASS (see note) | 4m25s (whole test) | Stopped while the developer was writing code: phase STOPPED, cause `OWNER_STOP`, attempt 1 uncounted, attempts left 2 → 3. Continue created execution 3 with `continued_from` 2, the same worktree and the same Codex native session `01a2a5b1…`; attempts left back to 2. Claude approved in round 1. Hidden tests PASS. |
| T5 application restart mid-work | Claude developer, Codex reviewer | PASS | 3m14s | The runtime was closed and reopened about 35 s into the developer's first turn. The execution became STOPPED with cause `APPLICATION_SHUTDOWN`, the interrupted run INTERRUPTED; the retry resumed the same Claude session `80f708b1…`. Codex approved in round 1. Hidden tests PASS. |
| Human acceptance | none (Owner action through the service) | PASS | — | T1, T4 and T5 ACCEPTED; issues DONE. |

Note on T4: the first run of `TestStopContinue` reported FAIL on its own
assertion that attempts left are unchanged between the stop and the
continue. That assertion was wrong: the product un-counts the stopped attempt
(2 → 3) and counts the continued one (3 → 2), as ADR-019 specifies. The
assertion now checks that the stopped attempt is listed in
`UncountedAttemptNumbers` and that attempts left after the continue equal
attempts left while the first attempt ran. Evaluated against the recorded
evidence of that run it holds (`uncounted [1]`, attempts left 2 and 2). The
corrected test has not been re-run against live agents; it needs a fresh
seed and another paid run.

### Usage

| Scenario | Harness, model | Turns | Output tokens | Reported cost |
|---|---|---|---|---|
| T1 | Claude, `claude-opus-5-5` | 3 | 42,115 | $1.652 |
| T1 | Codex, `gpt-6.2-astra` | 3 | 5,451 | not reported |
| T4 | Codex, `gpt-6.2-astra` | 2 | 3,697 | not reported |
| T4 | Claude, `claude-opus-5-5` | 1 | 17,232 | $0.707 |
| T5 | Claude, `claude-opus-5-5` | 2 | 17,354 | unknown (see P3) |
| T5 | Codex, `gpt-6.2-astra` | 1 | 959 | not reported |
| Direct Chat | Claude, `claude-sonnet-5-5` | 2 | 317 | $0.088 |

Reported cost is what Claude Code reports; it is an API-price estimate on a
subscription, not a bill. Codex reports no cost.

## Non-native verification of the UI (PR #241)

- Mock: `npm test` 63/63; visual QA in headless Chrome against mock bindings
  (overview, Direct and issue chat, conversation search, jump to latest,
  1024 px width, Agents and Harnesses, Workspace editor and diff with Monaco).
- Build: typecheck, Vite build, gofmt, `go vet ./...` and with the
  `integration`, `nativeacceptance`, `agentmock` and `duckdbintegration` tags.
- Integration: `go test -race ./...` (`tests/execution` alone with
  `-timeout 30m`: it exceeds the 10-minute default when run with all
  packages); UI e2e against the real Go handlers, both tests PASS after the
  stale project-card selector in `link-unlink.e2e.mjs` was fixed (it failed
  on the target branch before the UI change too).
- CI on PR #241: all 14 checks green. The macOS vet, scan and desktop build
  job was re-run twice after no runner was assigned within 15 minutes; its
  steps (vet and build, `govulncheck -tags desktop`, production `wails build`)
  also passed locally on macOS in the UI worktree.

## Audit findings

| Severity | Finding | Status |
|---|---|---|
| P0 | none | — |
| P1 | none | — |
| P2 | Codex code-mode batched commands are missing from the live stream; Antra recovers them from the Codex session record afterwards and marks the evidence partial. Known gap. | Open, reported honestly in the UI |
| P3 | Cost is unknown for a turn that follows an interrupted turn in the same Claude session (no cumulative baseline). Tokens are recorded as partial. By design. | Accepted |
| P3 | `tests/execution` exceeds `go test`'s 10-minute default when the whole module runs with `-race` locally; CI shards it. | Open |
| — | UI: status bar pushed below the window, a markdown `pre` rule overriding code blocks, header wrap at narrow widths, usage label, breadcrumb. | Fixed in PR #241 |
| — | Stale selector and missing rescan wait in the UI e2e. | Fixed in PR #241 |

## Not verified

- The macOS Wails app driven with real agents (the Owner's app must not be
  restarted, and no second desktop instance was started).
- Real-provider fault injection: rate limit, quota exhaustion, provider error.
  Only the mock fault suite ran.
- The corrected `TestStopContinue` against live agents (see the T4 note).
- Native menu shortcuts such as Cmd+W.

## Reproducing

```sh
export GOTOOLCHAIN=go1.26.12 AE_QA_LIVE=1 AE_QA_DATA=<qa data dir> \
  AE_QA_LAB=<lab repo> AE_QA_HIDDEN=<hidden tests> \
  AE_QA_KNOWLEDGE=<engineering-knowledge checkout> AE_QA_EVIDENCE=<evidence dir>
cd app
go test -tags nativeacceptance ./tests/native -run TestSeed
AE_QA_TASK=T1 go test -tags nativeacceptance ./tests/native -run TestTask -timeout 60m
AE_QA_TASK=T4 go test -tags nativeacceptance ./tests/native -run TestStopContinue -timeout 60m
AE_QA_TASK=T5 go test -tags nativeacceptance ./tests/native -run TestTask -timeout 60m
go test -tags nativeacceptance ./tests/native -run TestAccept
```

These start paid inference on the signed-in accounts.
