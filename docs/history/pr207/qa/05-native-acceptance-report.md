# 5. Native acceptance report

> **Historical** (dated 2026-12-14, PR #207 head `035bff08`). Kept as evidence; may not match `master`. Current docs: [map](../../../README.md).

Runtime under test: the working tree that was committed as `035bff08199a` (the T1 usage-limit failure led to defect D-4; the tasks ran while that fix was being made, so the exact build of each run is the working tree of that time, not a recorded SHA). The fix itself is covered by hermetic tests, not by a native rerun. Evidence class: **native**, authenticated Claude Code and Codex through the real Antra runtime (`cmd.StartAcceptanceRuntime`, `app/tests/native`). Data directory, lab repository, hidden tests and run evidence are on the QA machine, outside this repository; the application's own data directory is never used.

## Setup

- Lab: a small Go module with five packages, each with a README specification. Hidden tests, never visible to the agents, live outside the lab and are added to a copy of each worktree at verification time.
- Four agents (Claude developer, Codex developer, Claude reviewer, Codex reviewer), one project with five issues, isolated worktrees, no-commit policy, engineering knowledge pack with a bootstrap standard for Go.
- The lab and its hidden tests were validated against reference solutions under `-race -count=3` before any paid run. That validation found mistakes in the QA's own specifications (bulk rounding rule, slug limit order, sweep test), corrected before use.
- Independent verification per task: copy of the worktree, hidden test added, `gofmt`, `go vet`, `go test -race ./...` of the whole lab, structure check for T3, confirmation that the canonical repository stayed unchanged.

## Results

| Task | Kind | Developer / Reviewer | Outcome | Turns | Time | Hidden tests and checks | Canonical repo |
|---|---|---|---|---|---|---|---|
| T1 rate limiter | feature | Claude / Codex | IN_REVIEW, approved on attempt 2 after one genuine change request | 4 succeeded + 1 provider failure | 7 min then 2.5 min retry | PASS | unchanged |
| T2 invoice | bug fix | Codex / Claude | IN_REVIEW, approved | 2 | 2 min 46 s | PASS; the agent's regression test fails on baseline code | unchanged |
| T3 report | refactor | Claude / Codex | IN_REVIEW, approved | 2 | 5 min 5 s | PASS; no function over 40 lines; diff +112 -52 | unchanged |
| T4 slug | strict criteria | Codex / Claude | IN_REVIEW, approved | 2 | 6 min 21 s | PASS after a corrected hidden test (see below) | unchanged |
| T5 inventory | interruption and recovery | Claude / Codex | IN_REVIEW, approved after restart | 3 (1 interrupted) | 3 min 55 s | PASS | unchanged |

Both harnesses acted as developer (Claude T1, T3, T5; Codex T2, T4) and as reviewer (Codex T1, T3, T5; Claude T2, T4). No task needed human intervention except the one retry of T1 after the provider limit.

## Tokens, cost, time

Input includes cache reads. Cost is what the harness reported; Codex reports none, so Codex cost is **unknown**, not zero.

| Task | Turn | Input + cache | Output | Reported cost (USD) |
|---|---|---|---|---|
| T1 | Claude developer | 408,507 | 11,589 | 0.345 |
| T1 | Codex review (found a defect) | 721,995 | 11,224 | unknown |
| T1 | Claude revision | 493,136 | 10,499 | 0.222 |
| T1 | Codex review, failed on usage limit | 0 | 0 | unknown |
| T1 | Codex review after reset (approved) | 567,571 | 6,976 | unknown |
| T2 | Codex developer | 244,124 | 4,389 | unknown |
| T2 | Claude review | 400,527 | 3,324 | 0.240 |
| T3 | Claude developer | 1,713,820 | 26,228 | 0.696 |
| T3 | Codex review | 291,149 | 4,480 | unknown |
| T4 | Codex developer | 755,089 | 12,861 | unknown |
| T4 | Claude review | 741,140 | 11,503 | 0.405 |
| T5 | Claude developer (interrupted) | 188,916 | 2,530 | 0.195 |
| T5 | Claude developer (resumed) | 551,950 | 13,538 | 0.269 |
| T5 | Codex review | 235,099 | 4,668 | unknown |

Reported Claude cost across the five tasks: about USD 2.37. The true total is higher by the unreported Codex turns. Earlier light rounds before this programme (two, 88 s and 47 s) are not included.

## Observations

1. **Review caught a real defect (T1).** The Codex reviewer returned CHANGES_REQUESTED on a genuine `RetryAfter` precision defect; the Claude developer fixed it in the same execution with no human input. This is the only natural rejection in five tasks. No rejection was staged: in T4 the reviewer approved, and the report says so.
2. **T4 first verification failed, then the specification was found ambiguous.** The hidden test `Unique("ab-cd", 4, taken)` with only `ab-cd` taken expected `ab-2`. The agent returned `ab-c`, which is a valid unused 4-character cut of the base and consistent with "return the base when not taken" for a base that must be cut to fit. The QA's test was wrong: it should also mark the cut form `ab-c` taken to exercise the dash rule. The test was corrected and validated against the reference solution (pass) and the agent's code (pass). Both results are kept here, not only the second. The reviewer's approval was therefore not a missed defect; it remains true that the developer's tests did not cover this edge.
3. **Provider usage limit (T1, external).** The Codex reviewer failed with the provider's usage limit. Antra showed only a generic native failure (defect D-4, fixed: the failure now names the usage or rate limit). The Director retry re-ran only the reviewer turn, not the developer, and the review completed.
4. **Interruption and recovery (T5).** The application was stopped 28 s into the developer turn. After reopening, the execution was STOPPED with the shutdown cause and the turn INTERRUPTED (partial usage kept); the retry became attempt 2, the developer resumed and finished, and the reviewer approved. Work product, conversation and usage were intact, and the canonical repository was unchanged.
5. **Code quality.** T1 implemented `RetryAfter` with an over-engineered binary search (176 lines plus about 600 lines of tests); the others were proportionate. T5 is small, correct and tested in six files.
6. **Codex reviewer notes** that command evidence is partial appear in conversations; the reviewers still reached verdicts from the snapshot.

## Limits

One run per task per role pair, so no variance estimate. Five tasks on a small Go repository say nothing about large codebases or other languages. The tasks were not repeated on a bare native harness, so the comparison with native alone is not measured (see the value assessment). Accepting the issues was left to the Owner: they remain in review in the QA project.
