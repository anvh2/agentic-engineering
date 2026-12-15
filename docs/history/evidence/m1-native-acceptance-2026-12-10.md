# M1 native acceptance exercises — delegated Engineering Lead, 2026-12-10

> **Historical** (dated 2026-12-10). Kept as evidence; may not match `master`. Current docs: [map](../../README.md).

Branch `fix/m0.1-usage-reliability` (PR #154), exercised through the owner's app (`wails dev`, one instance) with real Claude and Codex turns. This is **delegated-Lead evidence, not the owner's acceptance**: the owner's own P1 to P7 run, independent human code review, `wails build` on macOS and the OTLP smoke (#149) remain the owner's.

Evidence labels: **native** = a real harness turn through the app; **hermetic** = unit, fixture or AgentMock test; **observed** = read from the owner database (read-only copies) or the harness's own record.

## Checklist status

| ID | Item | Status | Evidence |
| --- | --- | --- | --- |
| P1 | Codex role exclusions | observed (UI), removal path not exercisable live | Codex view shows no exclusions and no Exclude control |
| P2 | Codex Developer → Claude Reviewer | **native PASS** | AEP-12 to AEP-14: both turns, usage rows COMPLETE, accepted by the Lead; AEP-15 ran the same pair through Stop, Retry and Start fresh |
| P3 | Direct Chat, Claude and Codex, follow-ups | **native PASS** | Claude (Alex): `READY`, follow-up recalled `READY`; `/usage` 29,042 tokens, reported cost $0.0062. Codex Developer: the same; `/usage` 26,241 tokens, **"Cost unavailable"** (not zero) |
| P4 | Stop, Retry, Start fresh, Request changes → revise → re-review | **native PASS** | below |
| P5 | HARD budget | **native PASS** | below |
| P6 | Local commits and draft PR delivery | **local commits: native PASS; push and draft PR: not exercised** | below; a push and a draft PR need a throwaway GitHub repository, which the Lead does not create |
| P7 | Human acceptance | delegated Lead accepted AEP-12 to AEP-14 and AEP-16 (Keep isolated); the owner's own acceptance remains | |

### P4 in detail (AEP-15 Codex → Claude, AEP-16 Claude → Claude)

- **Stop** mid-turn: the Codex turn went `INTERRUPTED` in under a second ("Stopped before completion"); Retry and Start fresh appeared.
- **Retry** after Stop resumed the **same** session and native thread (`ses_ci7m…`, thread `01a25bb6…`); the Developer kept the work done before the stop. After the HARD-budget failure on AEP-16, Retry also resumed the same Claude session (`d8438295…`).
- **Start fresh** created a **new** objective, session (`ses_wvjq…`) and worktree; the earlier sessions were closed and the earlier worktrees kept.
- **Request changes → revise → re-review** (AEP-16): the change request was answered, handed off and re-reviewed (APPROVED twice), then accepted by the Lead.
- No app-owned native process remained after the two Stops, the Retry and the Start fresh (`ps`: no children of the app).

### P5 in detail

Budget changed to $0.05 HARD, then restored to $3.00 WARN (recorded in the Lead's session notes; the live row is `300, WARN, NATIVE, MANIFEST_FIRST, OFF`).

- **Claude-only (AEP-16):** the first request cost $0.1004 against the $0.05 cap; Claude stopped natively (`error_max_budget_usd`, "Reached maximum budget ($0.05)"), the turn failed, **no Reviewer turn ran**, and the UI showed "Over budget: $0.1004 of $0.0500". The cap is checked after a request, so one cold-cache request can overshoot a very small cap.
- **Codex (AEP-17):** refused before the first turn, **0 turns**: "the budget could not be verified before the next turn, so a hard budget cannot be promised; retry, or switch the budget to warn only".

### P6 in detail (local commits)

A throwaway local repository (with a bare local remote, never pushed to) was added as its own project, `BM-P6 Delivery (throwaway)`; the owner's repositories were not touched. Issue BPDT-01: Codex Developer → Claude Reviewer, one CHANGELOG entry, 2 turns in 45 s (Codex 113k processed, Claude 97k, $0.1107 reported, Codex cost unreported).

- Accepted with **Local commits**. The runtime made one commit, `3bd51f8` (author `Agentic Engineering <runtime@localhost>`, body "Delivered … from the reviewed snapshot 458f1c0…"), on `delivery/bpdt-01-a1-repo`. `main` stayed at the initial commit, and `git ls-remote origin` listed nothing: no push happened.
- The Codex Developer made no commit (its sandbox cannot): the runtime captured the worktree change as snapshot `458f1c0` and delivered exactly that content (`CHANGELOG.md`, +2 lines).
- The issue became Done only through the Lead's acceptance.

## Defects found by these exercises and fixed

| Commit | Finding | Fix | Test |
| --- | --- | --- | --- |
| `3aa4c1d` | An issue with no assignee and no reviewer chosen was refused by the form as "one agent as both assignee and reviewer" (both hidden fields carry the `Unassigned` sentinel the store already reads as none); a headless driver hung on the alert | compare normalised slots | `review-independence.test.mjs` (mutation-checked) |
| `4302d9b` | A **stopped** Codex turn was never reconciled, and the Retry read only its own turn, so the Developer's refused `git add` / `git commit` (exit 128) never reached Evidence while its report cited them | an interrupted run is reconciled from the turn Codex recorded starting after the run began; UNAVAILABLE when no such turn exists; PARTIAL when the record shows no stop; an in-flight call is never reported (ADR-009 amendment) | `codex_interrupt_test.go` (mutation-checked); run against the real AEP-15 rollout it recovered both exit-128 results |
| `fcc88ce` | **Start fresh** re-queued the Request-changes note about the abandoned attempt as the new Developer's whole task; the fresh worktree had no report, the Developer correctly refused to invent one, the execution failed with "no change" | board comments written before a fresh start are delivered under a "carried over" notice; the dialog now says so | `TestFreshStartKeepsOneConversationWithoutDuplicates`, `TestCarriedBody…` |
| `0d70369` | A change request after the handoff cost a separate "complete handoff" turn that re-read the whole session just to be told to submit | the respond prompt after a handoff carries the submit step, conditional on the answer changing files | `TestAnswerAfterHandoffCarriesTheResubmitStepAndNeedsNoReminderTurn` (mutation-checked) |

Native before/after for the last fix (same task, single samples, Claude Developer and Reviewer):

| | Turns | Processed input | Output | Cost (reported) |
| --- | --- | --- | --- | --- |
| Before (`complete handoff` turn) | 3 | 452,303 | 3,126 | $0.1790 |
| After | 2 | 434,632 | 2,384 | $0.1414 |

Turns fell by a third and cost by 21%; processed input fell only 4%, because the answering turn itself ran longer. Single samples are indicative, not a statistical result.

## Observations that need no change

- #148 (completed turn misreported as lost) is already fixed on this branch with a test; the issue is still open.
- Turns with no usage row are counted as unmeasured, not free, in budgets and Insights (`budget.go`, `insights.go`). Interrupted turns have no row; that is reported, not hidden.
- A Claude Developer in the Native profile called a deferred collaboration tool with a wrong field name once (one wasted request); the Lean profile loads those tools up front. Not changed.
- Codex rollouts name the abort in `turn_aborted`; Codex reported no cost for any turn.

## Spend since the benchmark (observed)

| Provider | Usage rows | Processed input | Output | Reported cost |
| --- | --- | --- | --- | --- |
| Claude | 9 (all COMPLETE) | 1,425,261 | 10,267 | $0.782 |
| Codex | 2 (all COMPLETE) | 560,879 | 5,294 | **unreported** (never zero) |

The Codex figures omit its stopped turns, which have no usage row. Together with the two benchmark runs ($0.32 Claude) and the Direct Chats, native Claude spend stays well inside the $5 ceiling.

## Configuration changes made through the app (all recorded)

| When (UTC) | Change | State now |
| --- | --- | --- |
| 17:13 | Budget $3.00 WARN → $0.05 HARD, for P5 | restored 17:16 to $3.00 WARN |
| 17:32 | New project `BM-P6 Delivery (throwaway)`, linked to a disposable repository under the Lead's scratch directory, for P6 | **still present**; the owner may delete the project (its path is temporary) |
| earlier | Persistent sessions OFF → ON for AEP-14 | restored OFF |

Persistent sessions are OFF, the native profile is NATIVE and knowledge loading is MANIFEST_FIRST.

## Adversarial reliability cycle 1 (2026-12-10, owner-authorized restarts)

Issue BPDT-02 in the throwaway project (Codex Developer, Claude Reviewer, Keep isolated). Evidence labels as above.

| Scenario | Result | Evidence |
| --- | --- | --- |
| SIGKILL of the app during a live Codex turn | **native PASS** | Restart recovered the issue as `Interrupted by restart`; the turn is `INTERRUPTED` ("application stopped during the turn"); the activity before the kill (4 commands, 2 edits) was replayed; all three turn credentials are revoked; the partial `NOTES.md` was kept; recovery started no native turn |
| Orphan native process after the kill | **observed, no defect** | The Codex child outlived the app (parent became 1) and aborted itself about 5 s later (`turn_aborted`, reason `interrupted`, in its rollout). No process remained. macOS has no parent-death signal, so the app cannot end it sooner |
| Retry after the restart | **native PASS** | Same Claude/Codex session and native thread resumed; the issue reached In Review with the Claude review (3 turns: the interrupted one, the retry and the review; the retry is execution attempt 2) |
| Usage after an interrupted turn | **native PASS** | The interrupted turn has no row (unmeasured, not free). The retry's Codex row is the thread total, 297,076 input, equal to the last `token_count` in the Codex rollout, so no token is lost or doubled; per-turn attribution shifts to the retry turn, as ADR-009 documents |
| Concurrent Retry, Start fresh and comment on a stopped execution | **hermetic PASS** | `TestConcurrentControlsLaunchOneTurn` (-race, 6 runs): exactly one native turn, no deadlock, still stoppable. Removing single guards did not fail it because Start has several independent guards; it checks the combined behaviour |
| Concurrent `AcceptWithDelivery` with two policies | **no defect** | A hermetic probe first looked like a defect; the final state equals one call winning and the other returning the first result, which is the documented repeat-accept contract. The probe and a speculative per-issue gate were reverted |
| Production build and start on macOS | **build PASS; unauthenticated probe only** | `wails build` exit 0 in 23.7 s (linker warnings from DuckDB only); the binary started against the owner database, reported its revision, opened two loopback listeners, answered 401 to unauthenticated OTLP (`/v1/logs`, `/v1/traces`, `/v1/metrics`) and MCP requests, and exited on SIGTERM. No window was driven, so this is not an owner native E2E |

Observations, not changed:

- A turn closed by a restart gets `ended_at` = the recovery time, not the time the app died (the BPDT-02 turn shows 95 s; the Codex record shows 26 s). A long downtime would show as a long turn. Only the per-turn display reads it.
- The orphaned Codex child ran one more tool call after the kill (5 s window). It is in the Codex rollout but not in Evidence (4 of 5 calls observed); the interrupt note says native activity may need reconciliation, and nothing reconciles a restart-interrupted turn from the rollout. Reported, not fixed: a restart-time reconcile would need the native thread and start time of the dead turn.
- Not exercised: positive OTLP ingestion on the production binary (needs a GUI-driven turn, and #149 requires the owner's approval for paid inference). The dev build of the same revision showed model requests and tools in the Tracer for BPDT-02.

Configuration and operations: the app was killed and restarted twice with the owner's authorization (SIGKILL test; production build), `wails dev` was restarted afterwards, nothing in settings changed, and the owner database was backed up before the kill (`pre-crash-backup.sqlite`, scratchpad).

## Adversarial reliability cycle 2 (2026-12-10, owner-authorized restarts and native inference)

The cycle-1 observations were treated as correctness gaps. Evidence labels as above.

| Finding | Evidence of the defect | Fix | Test |
| --- | --- | --- | --- |
| A turn closed by a restart got `ended_at` = recovery time, so a long downtime showed as a long turn | observed (BPDT-02: 95 s shown, 26 s in the Codex record) | the turn ends at its last recorded execution event, or its start when it recorded none | `tests/recovery` `assertTurnEndsAtLastActivity` |
| A trace left unfinished by a crash ended at reconcile time | observed | the trace ends at its last activity (`Trace.ActiveUntil`) | tracing and DuckDB integration tests (downtime case) |
| Commands of a Codex turn lost to a restart never reached Evidence | observed (cycle 1: 4 of 5 calls) | `reconcileLostTurns` reads the Codex rollout for each `INTERRUPTED` turn of a restored run, once per run, and appends the commands it can prove | `codex_interrupt_test.go`, `tests/recovery/codex_record_test.go` |
| Tokens of an interrupted or lost Codex turn were absorbed into the next turn's row | observed (cycle 1: usage shifted to the retry) | the last `token_count` of the turn's own span is recorded as a PARTIAL (lower-bound) row for that turn; the next row subtracts it | same tests; `RecordLostTurnUsage` |
| OTLP: Claude's export was rejected with 401 | **native**: production-style run with a sink | the receiver accepted `Bearer <token>` only; the header Claude sends carries `Bearer%20<token>` (the env value is URL-encoded); both forms are accepted, compared in constant time | `TestReceiverAcceptsBothBearerForms` |
| OTLP: a trace was dropped whole when its issue title contained a credential marker | **native** | the telemetry validator and the trace name share one text rule (`observability.ValidateText`); an offending title is replaced by a neutral name | `trace_name_test.go`, `text_test.go` |

Positive OTLP ingestion (#149) on the dev build of the fixed revision, one native Claude turn: the receiver admitted 9 records and rejected 0, the recorder persisted all with 0 failed, the trace is COMPLETE, and the Tracer's 8 requests and 11 tools match the stream; token and cost totals match the usage rows. Codex is not offered OTLP by design (reported as NOT_CONFIGURED, never as complete). The production binary was not driven through its window, so this is not the owner's native E2E.

Verification: `gofmt`, `go vet ./...` (also with `-tags duckdbintegration`), `go test -race ./...` and the DuckDB-tagged tests (results in the commit message and CI).

Limitations, not claimed fixed: a Codex child can run for up to about 5 s after the app is killed, so a Retry started inside that window could overlap it (not reproduced); interrupted turns of the persistent app-server path are not reconciled from the rollout.

## Adversarial reliability cycle 3 (2026-12-10): project isolation and delivery failure

No inference was needed; both scenarios ran against the owner app and the throwaway project. Evidence labels as above.

| Scenario | Result | Evidence |
| --- | --- | --- |
| Project switching and board isolation | **native PASS, no defect** | Through the real UI, each of five projects showed exactly its own issues (counts and keys equal the read-only database copy: BPDT 6, AEP 2 and 14, M1F 5, QA-16 alone); "All" shows "No project selected". Projects that share an issue prefix (`AEP`) never share a key, because the number is allocated globally. The saved selection persists, and a stale saved selection is ignored at startup (`main.ts` checks it against the project list). The saved selection was restored to the throwaway project afterwards |
| Delivery to a repository that cannot take the commit (partial failure) | **native PASS, no defect** | BPDT-03 accepted with Local commits while the delivery branch name already held other content in the throwaway repository. The delivery went `FAILED` with a sanitized reason, a next action and `retryAllowed`; the issue stayed accepted; the checkout and `main` were untouched; nothing was committed |
| Retry safety and idempotency | **native PASS** | A retry with the conflict still present failed the same way and added no commit. After the conflicting branch was removed, one retry produced exactly one commit (`main..delivery/bpdt-03-a1-repo` = 1, author `Agentic Engineering <runtime@localhost>`); a second retry with the now-stale revision was refused ("cannot be retried in its current state") and changed nothing |
| Delivery after project configuration changes | **code read, hermetic coverage** | A delivery keeps the repository paths of its plan and never re-reads the project, so unlinking or re-pointing a repository later cannot redirect it |

Observation, not a defect: a card reads "Delivery: Unavailable" until the page loads that issue's delivery. The probe accepted through the bridge, bypassing the UI's own load, and a reload showed "Completed, 1/1 repositories".

CI on `bddbe65` found one defect of the cycle-2 change: the lint job rejected the now-unused helper `nowUTC`; it is removed and `golangci-lint` v2.15.0 reports 0 issues over `./...`.

Not exercised natively: a two-repository partial delivery (hermetic: `TestChangedSnapshotFailsOnlyItsRepositoryAndNeedsANewReview`, `TestFailedUpstreamBlocksDownstreamAndRecoveryResumesIt`, `TestRestartAfterACommitCrashReconcilesWithoutDuplicates`); an application kill inside the commit window; push and pull-request failure, which need a remote.

## Adversarial reliability cycle 4 (2026-12-10): the cycle-2 restart reconcile, natively

Issue BPDT-07 in the throwaway project (Codex Developer, Claude Reviewer): eight spaced shell steps. The app was SIGKILLed after step 3 on the build that carries the cycle-2 fixes, then `wails dev` was restarted and the issue retried.

| Check | Result | Evidence (native) |
| --- | --- | --- |
| Turn end time | **PASS** | The turn ended at `01:40:42.5`, its last recorded activity; the kill was at `01:40:43` and recovery at `01:41:35`. Before the fix the recovery time would have been used |
| Orphan | **PASS** | The Codex child aborted itself within seconds; no process remained |
| Late tool events | **PASS** | The orphan began `step-4` at `01:40:44.3`, after the kill, and Codex aborted before it finished. Evidence holds the four completed calls and marks the turn PARTIAL ("a code-mode call has no readable results"). The in-flight call is not reported as a result (ADR-009) |
| Usage of the interrupted turn | **PASS** | A PARTIAL row, 224,300 input and 463 output, equal to the last `token_count` of the turn's span in the Codex record; cost null, not zero |
| Attribution after the retry | **PASS** | Retry resumed the same session and thread. Its row is the difference: uncached 30,124 + 8,506, cache read 194,176 + 422,272 = 616,448, output 463 + 1,418 = 1,881. The sums equal the thread total in the rollout (input 655,078, output 1,881) exactly; nothing lost or counted twice |
| Review | Claude Reviewer turn, COMPLETE, 98,651 processed input, $0.1160 reported | the issue reached In Review |

Spend this cycle: Codex 655,078 processed input (cost unreported, never zero), Claude $0.1160. Spend across the whole exercise stays inside the $5 ceiling.

A persistent-session child: `codex app-server` exits about 0.2 s after its stdin closes (probe with the initialize handshake only, no inference), which is what a killed parent causes, so a persistent session leaves no long-lived orphan. Whether an in-flight persistent turn continues after the close was not measured.

## Not claimed

Push and draft pull-request delivery to GitHub, the owner's own acceptance, `wails build` and native E2E on macOS by the owner, independent human code review, #149 OTLP smoke, and the M2 scope decision.
