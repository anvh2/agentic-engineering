# AEP-07 Attempt 15–16 Audit

> **Historical** (last changed 2026-12-06). Kept as evidence; may not match `master`. Current docs: [map](../../README.md).

Scope: AEP-07 "[Chat] Fix ACP model selection for Claude and Codex", execution 14, attempts 15 and 16.
Related: PR #83, issues #125, #128, #129, #130.
Method: read-only inspection of the local runtime evidence. No native harness was run, no application was stopped,
no lock or worktree was touched, and no live database file was copied.

## 1. Evidence and limits

| Source | Access | Notes |
|---|---|---|
| `collaboration.sqlite` | read-only, `immutable=1` URI | Opened in place; nothing written. The application was running, so rows after the read are not covered. |
| `observability.duckdb` | `duckdb -readonly` | Opened; rows up to the last turn of attempt 16 were visible. Matches SQLite for every usage row. |
| Native evidence `evidence/trn_*.jsonl` | read | SHA-256 of all seven turn logs equals the `turns.log_sha256` recorded in SQLite. |
| Git | read | Snapshot `447a8b0` and its parent `393b528` are present in the canonical object store. |
| Runtime logs | not read | The activity stream in the execution checkpoint was used instead. |

Times below are UTC; the Director's clock (UTC+7) shows 01:17:34 for 18:17:34Z.

## 2. Timeline, verified

| UTC | Event | Source |
|---|---|---|
| 17:40:15 | Attempt 15: Andrew (Claude, session `d83832c0`) implements, 11 min. Bootstrap injected once: 4 documents, 13 760 bytes. | turn `trn_3lf3au6b3rxgy3fz`, `sessions.context_text` |
| 17:51:44–18:04:28 | Matthew (Codex, session `01a24755`) reviews, bootstrap 15 394 bytes. Review is blocked by `ENVIRONMENT_BLOCKER` on AC-8; no round used. Attempt 15 ends FAILED. | reviews, activity 802–806 |
| 18:06:54 | Attempt 16: Retry. Only Matthew's turns run; Andrew's implementation is not repeated. Same native session `01a24755`, `resumed=true`, 0 bootstrap bytes re-injected. | activity 807–808, turns |
| 18:09:23 / 18:10:13 | Matthew APPROVES, then completes verification (AC-8 established). `IN_REVIEW`. | `rev_dc84…`, `rev_0f80…` |
| 18:11:40 | Director sends the self-review request. | activity 844 |
| 18:12:25 | Andrew (same session `d83832c0`, `resumed=true`, 0 bootstrap bytes) changes code. Runtime: "Implementation changed; the previous review no longer applies" (approval invalidated) and requests a complete handoff. | activity 856–858 |
| 18:12:47 | Andrew's handoff reuses the persistent process. | activity 865 |
| 18:12:49–18:14:56 | Matthew re-reviews snapshot `447a8b0`, reusing his process; APPROVED `rev_f0fb…`. | activity 868–885 |
| 18:17:34 | Director asks to publish. Runtime fails before any turn: `another execution or a still running native process holds this workspace`. | activity 888–890 |

All Phase A milestones are confirmed. Observations:

- **Session continuity.** Andrew used one native session for his three turns, Matthew one for his four. Session
  identifiers never changed across attempts 15 and 16.
- **Bootstrap.** Injected exactly once per participant (turn 1 of each session). All five attempt-16 turns report
  `injectedDocuments=0`. No re-injection occurred.
- **Process route.** The runtime recorded `started` at 18:09:26 (Matthew) and 18:12:25 (Andrew) and `reused` at
  18:10:15, 18:12:47 and 18:14:56. Andrew's attempt-15 process had been released when attempt 15 failed, so his
  process in attempt 16 is a new one started inside the first continuation.
- **Review rounds.** `ReviewRounds` counts submitted reviews, approvals included. The summary at 18:14:57 reads
  "1 of 3"; the failure summary at 18:17:34 reads "0 of 3" (issue #129).
- **Snapshot identity.** `447a8b0e537e7fe4e8e68661419945a739609d65`, parent `393b528f…`, tree
  `618da971f7c432a804246e93c8c8a3a1fc9b3fd1`. The checkpoint holds this tree and `approvedReview` is
  `rev_f0fbaab1…`. The six changed files match the checkpoint list. The assignee worktree's working files are
  byte-identical to the snapshot (compared file by file).
- **Request-level cache.** Within each Claude turn the per-request `cache_read` grows monotonically and equals the
  previous request's read plus write (for example attempt-16 respond turn: 100 739 → 106 661 → 110 609 → 111 417 …),
  i.e. one growing prompt cache and no cache break after the first request of the session.

## 3. Usage coverage: 3 of 5 turns

Attempt 16 ran five turns. SQLite `usage_records` and DuckDB `usage_records` each hold the same three Codex rows and
none for the two Claude turns `trn_qcvkr5d77jnhkq5c` (respond to Director) and `trn_q5nq4uhr3r523f2a` (complete
handoff). The summary text ("reported by 3 of 5 turns; partial, so the totals are a lower bound") is therefore
accurate, and the totals are a lower bound by the two Claude turns below.

### Root cause

`claudeStream.turnScoped()` (`app/internal/external/agent/claude.go:253-274`) accepts a persistent turn's usage only
if the terminal `usage` equals the sum of the turn's own requests **and** `slices.Contains(s.modelInputs, sum)`,
where `modelInputs` are the `modelUsage` entries of the terminal event. `claudeSession.finish`
(`claude_session.go:360`) turns a rejection into `UsageUnverified`, and `Runner` then drops the usage
(`app/internal/service/collaboration/runner.go:405-409`).

In a persistent process, `modelUsage` is **cumulative over the process**, while `usage` is scoped to the turn. The
evidence shows both facts exactly:

| Turn | Request sum = terminal `usage` | `modelUsage` (cumulative) | `modelUsage` − previous |
|---|---|---|---|
| T1 implement (fresh process, recorded) | in 116 / read 3 834 032 / write 100 739 / out 29 269 | same | same |
| respond to Director | in 14 / read 768 458 / write 14 467 / out 4 490 | in 130 / read 4 602 490 / write 115 206 / out 33 759 | 14 / 768 458 / 14 467 / 4 490 |
| complete handoff | in 8 / read 349 968 / write 5 741 / out 1 925 | in 138 / read 4 952 458 / write 120 947 / out 35 684 | 8 / 349 968 / 5 741 / 1 925 |

For both missing turns the terminal `usage` equals the request sum, and the difference of consecutive cumulative
`modelUsage` values equals that sum on every counter. The usage was turn-scoped and provable; the gate compared the
turn-scoped sum with a process-cumulative counter and rejected it. T1 passed only because a fresh process has
`modelUsage == usage`. Any second or later Claude turn in a reused persistent process meets the same gate.

Derived, not recorded (recoverable from the retained raw evidence, not applied to any ledger):

| Turn | Uncached | Cache read | Cache write | Output | Thinking | API-equivalent cost (Δ cumulative `total_cost_usd`) |
|---|---:|---:|---:|---:|---:|---:|
| respond to Director | 14 | 768 458 | 14 467 | 4 490 | 857 | ≈ $0.1796 |
| complete handoff | 8 | 349 968 | 5 741 | 1 925 | 0 | ≈ $0.0772 |

Together: cache read 1 118 426, cache write 20 208, output 6 415. Against the recorded 3 turns of attempt 16 (cache
read 4 158 592) the missing Claude turns are about 21% of the attempt's cache-read volume.

### Relation to #125

Same gate, same symptom (a Claude turn's usage absent from both ledgers), different counters. In #125 (attempt 14,
T3) the terminal `usage`, the request sum and `modelUsage` diverge after auto-compaction. Here `usage` and the request
sum agree and only `modelUsage` is cumulative. The two cases are different inputs to the same `slices.Contains`
check, so a fix for #125 that only widens tolerance would not necessarily cover this one, and one that tests
`usage == request sum` and derives the turn from cumulative deltas would. **No change to `turnScoped` is made in this
audit**: the issue asks for a root-cause-first, replay-backed fix with a sanitized fixture, and the cumulative-counter
safeguard must not be weakened blindly. This report adds the second reproduction (two exact cumulative-delta turns)
to #125.

### Owner-observed quota

The owner observed about +2 percentage points of Claude quota for the self-review, fix and handoff. This is a single
uncontrolled observation. It is not a benchmark, and it is not inferred from the API-equivalent figures above, which
are list-price estimates and not quota.

## 4. Root causes of the runtime findings

### #128 Workspace ownership

A persistent Claude process inherits the worktree lease descriptors it was started with
(`claude_session.go:222`, `cmd.ExtraFiles = spec.LeaseFiles`) and keeps the `flock` until it exits. Each run of the
execution (`execute`) opened the lease files itself and closed its copies when it returned
(`workflow.go`, `defer closeLeases`). The next run, started by a Director comment on `IN_REVIEW`, opened the files
again (`leaseWorkspaces` → `agent.OpenLease`, `LOCK_EX|LOCK_NB`). A new open file description conflicts with the
inherited one, so the execution's own idle process was read as a foreign owner (`IssueWorkspaceBusy`). Verified with an
isolated `flock` experiment (a child inheriting the descriptor keeps the lock after the parent closes its copy).

Why the first continuation succeeded and the second failed: at 18:11:40 only Matthew's process existed, and it did not
block the lease; the first continuation then started Andrew's Claude process under the continuation's lease; at
18:17:34 that process still held it. This inference is consistent with the timeline and with the code; it was not
checked against the retired processes (no process held the lock files when inspected afterwards, so the claim that
Codex's process does not retain the lease is **unverified**). The regression test uses Claude for both roles, where
the first continuation already fails before the fix.

Not the cause: a stale lock file, a foreign execution, or the persistent transport itself.

### #129 Review rounds

`Comment` on an `IN_REVIEW` execution set `ReviewRounds = 0` before launching the continuation
(`service.go`, previously line 688). The reset is intended (the Director's input restarts the budget), but it ran before
the workspace was acquired, so a continuation that failed in `leaseWorkspaces` left the execution at 0 of 3 with the
runs and approved review still present.

### #130 Review summary

`readSummaryInputs` took `lastRequestedChanges(reviews)`, the latest `CHANGES_REQUESTED` review anywhere in the
history, and `executionSummary` printed it as "Unresolved findings" for every phase except `IN_REVIEW`. A later approval
did not hide it, so the failure summary at 18:17:34 quoted the attempt-15 environment-blocked request next to
"unresolved none".

## 5. Fixes and regression tests

| Issue | Change | Tests (`app/tests/execution/persistent_continuation_test.go`, `app/internal/service/issues/verification_test.go`) |
|---|---|---|
| #128 | The execution keeps its worktree leases (`execution.retained`) after a run that ends without error and reuses them for the next run, after re-verifying the workspace binding. They are closed when the execution's native processes are released: on failure or cancellation (`work`), on Stop, on fresh start, on service close, and on successful Accept. A lease nobody holds is still acquired by `leaseWorkspaces`, so a concurrent execution or a process of another owner is still refused. No process is evicted to make room. | `TestRepeatedDirectorContinuationsReuseRetainedPersistentProcesses` (two continuations after `IN_REVIEW`, processes retained, none evicted); `TestRetainedLeasesStillRefuseAForeignOwnerAndEndWithTheExecution` (foreign open refused during review, lease and processes released by Stop). |
| #129 | `Comment` sets `restartRounds`; `execute` applies the reset after the leases are held and queued comments are delivered, immediately before the first step. | `TestContinuationFailureBeforeAnyTurnKeepsReviewRounds` (2 → 2 rounds, runs preserved, failure summary says "2 of 3"). |
| #130 | `blockingReview` returns the latest review only when it requested changes; the summary uses it. History in the store is unchanged. `latestFindings` for revision prompts is not changed. | `TestFailureSummaryDoesNotPresentSupersededFindingsAsCurrent`, `TestBlockingReviewIsOnlyTheLatestReviewWhenItRequestedChanges`. |

The failure scenario of #129/#130 is reproduced deterministically: one requested change, then approval, then an
application restart while the surviving native processes hold the leases, then a Director comment. The new tests were
run against the unmodified runtime first and failed (rounds 2 → 0, `IssueWorkspaceBusy` on the first continuation,
superseded finding quoted); they pass with the change.

Not changed: `turnScoped` and usage persistence (#125), the retry-path round reset (`Start`, per attempt, by design),
persistence of `restartRounds` across an application restart (the counter then simply keeps its value).

## 6. Residual risks

- A retained lease outlives its process: a pooled process that idles out after 5 minutes leaves the execution holding
  its lease until it continues, stops, fails or the application closes. Worktrees are per execution, so nothing else
  contends for them.
- The Accept error path keeps the leases for a possible later continuation; `ErrStale` leaves them retained until a
  fresh start, stop or close, which matches the processes' own behavior.
- DuckDB visibility was a point-in-time read-only open of a database the application owns.
