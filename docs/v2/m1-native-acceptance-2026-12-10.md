# M1 native acceptance exercises — delegated Engineering Lead, 2026-12-10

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
| P6 | Local commits and draft PR delivery | **not exercised** | needs a throwaway GitHub repository, and delivery branches are new branches (owner approval) |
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

## Not claimed

Local-commit and pull-request delivery, the owner's own acceptance, `wails build` and native E2E on macOS by the owner, independent human code review, #149 OTLP smoke, and the M2 scope decision.
