# Findings during the comparison

F1 to F5 are in [gate.md](gate.md). Nothing was fixed; the baseline is frozen.

- **F6, a running review was ended and reported as "stopped by the Director" (T02-C2).** 43 seconds into the review the turn was interrupted. Nobody pressed Stop: the history has no "Stop requested" entry, the benchmark's stop limit did not trigger, the application kept running and no file below `app/` changed. In the source only two places cancel a single execution: the Stop action, which always writes that entry, and a checkpoint that could not be stored (`checkpoint.go`, `persistLocked`). A later checkpoint that succeeds clears the stored error, and the execution is then reported as stopped. **That cause is inferred by elimination.** The application writes the original error only to its terminal, which the benchmark cannot read. The implementation turn had finished and its solution passes the hidden tests, so the run counts for the task comparison. The workflow counts as not completed. It was not repeated.
- **F7, a successful Claude turn is marked as failed when background work wakes the session again (T03-C1).** Cause confirmed from the stored evidence and the source. The developer left a long test run in the background and scheduled a wake-up with Claude Code's own `ScheduleWakeup` tool. Claude Code 2.1.332 then continued in the same process and wrote three `result` events, all `success` and `is_error: false`, and ended with exit code 0. The application accepts only one `result` event per turn: a second one that differs sets "duplicate Claude terminal event" (`internal/external/agent/claude.go`), and the execution fails. Consequences in this run:
  - The execution is `FAILED`, although the agent had submitted its work and the handoff had been sent. The solution passes all 3 hidden tests with no regression. No review, acceptance or delivery took place.
  - The owner sees only "the native turn failed; see the run evidence". The real reason is not shown.
  - Usage after the first `result` is not counted: the application reports 2,990,496 tokens and $0.7381, the harness 3,621,517 tokens and $0.8573. That is 631,021 tokens and $0.1192 too little.
  - The run was not repeated. Any Claude turn that uses background tasks with a wake-up can be affected.

## Effects of the benchmark's own limits

These are not defects of the application. They are reported because they change what a run can show.

- **L1, the 4M stop cut the review of T03-C2.** The limit covers the developer and the reviewer together. The developer finished with 2,941,412 tokens and a solution that passes all 3 hidden tests with no regression. The review had used 1,126,398 tokens when the benchmark's limiter requested the stop (4,067,810 in total). The application recorded "Stop requested" and "Execution stopped" correctly. The run counts for the task comparison. The workflow counts as `STOPPED_AT_LIMIT`: no verdict, no acceptance and no delivery. It was not repeated.
- **L2, the 4M stop cut T01-A1 before it wrote its document** (4,026,536 tokens). The remaining T01 runs are deferred until the owner decides.

## Reading the T03 durations

T03-C1 took 3,829.8 s and T03-A1 792.7 s, but most of both is waiting for the repository's own race tests. Claude reports 168 s of model time for T03-C1 and 104 s for T03-A1. The agent of T03-C1 chose to run the complete `tests/execution` suite several times, hit Go's 10-minute timeout and then waited about 20 minutes for a wake-up. The difference in duration must not be read as overhead of the application.

## Order of the runs

T05-A2 was moved before T03-B1, because the Codex five-hour window was above the 60 % start limit and T05-A2 uses Claude only.

## Quality difference in T05 that the hidden tests do not show

This check was added after the runs. The Codex reviewer of C3 raised the case, so it was not planned in advance and does not change the hidden-test score. All six T05 results pass 13 of 13 hidden tests.

A degraded answer whose only unhealthy dependency has a blank name was passed to the final code of every run:

| Run | Developer + reviewer | Blank name | Write error of the response |
|---|---|---|---|
| A2 | Claude + Claude, native | shows "Degraded: " without a name | ignored |
| C1 | Claude + Claude, Antra | shows "Degraded: " without a name | ignored |
| A3 | Claude + Codex, native | "Unknown" (found in review round 1, then fixed) | handled (same review) |
| C3 | Claude + Codex, Antra | "Unknown" (found in review round 1, then fixed) | handled (same review) |
| B2 | Codex + Codex, native | "Unknown" | handled |
| C2 | Codex + Codex, Antra | "Unknown" | handled |

In this sample the difference follows the reviewer's harness, not the orchestration: the same Codex review finding appeared with and without the application. One run per configuration, so this is an observation and not a rate.

T05-B2 has no commit because the Codex sandbox keeps `.git` read-only. The task allows this when it is reported, and the agent reported it. Through the application the Codex result was delivered as a commit.
