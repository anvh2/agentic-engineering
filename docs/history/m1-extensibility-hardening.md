# M1 runtime extensibility hardening: proposal

> **Historical.** Decided proposal of 2026-12-12 (PR #168). H1 became [ADR-016](../architecture/decisions.md#adr-016--an-escalation-waits-for-the-director-without-using-up-an-attempt); package names and line references predate the PR #207 module split.

Status: **decided on 2026-12-12.**

- H1 was approved with conditions and is implemented ([ADR-016](../architecture/decisions.md)).
- H2 is accepted temporarily: chat usage persistence goes to a separate issue.
- Selective review is deferred to M2 #195. Its verification policy (section 3) is **not approved**.
- Module boundaries, the objective scope, the mutexes, the notification mechanism and the separate stores stay as they are.

Date: 2026-12-12, PR #168.

The [M2 readiness audit](evidence/m2-readiness-audit-2026-12-12.md) is the baseline and is not repeated here. This document covers the eight constraints the Director named. For each one it gives:

- the code and persistence boundary;
- the mechanisms that can be reused;
- the smallest backward-compatible change;
- invariants and deterministic tests;
- the M2 scenarios the change enables;
- whether the change is **M1** (needed before M2 starts) or **M2** (can wait for its M2 issue).

Paths are under `app/internal/` unless stated otherwise.

## Summary

Only two changes are proposed for M1. Each is small, keeps current behaviour for existing data, and needs Director approval because it changes runtime semantics.

| # | Constraint | Decision | Why |
|---|---|---|---|
| H1 | Escalation cannot wait without failing | **M1**: an escalation cause that does not use up an attempt | Today an escalation ends the attempt as `FAILED` and uses up one of the 3 attempts. Benchmark V1.1 would record escalations as failures. |
| H2 | Non-issue execution cost | **M1, decision only**: Lead turns run on core objectives, which already record cost. Chat cost stays unrecorded, as an accepted risk. | Already measurable through core turns. Only the chat path loses cost. |
| — | Exactly two participants | **No change** | Delegation means one issue per member. The Lead sits outside the execution. |
| — | Fixed workflow | **No change in M1.** The review policy goes into M2 #195. | `SaveIssue` → `Start` is the delegation contract. Only `next` and `handOff` read the reviewer. |
| — | Closed verdicts and policies | **M2** (#195), one migration | Depends on the escalation semantics in H1. |
| — | Reassignment | **No change**; now tested | A fresh start keeps history, evidence and cost (`tests/execution/reassignment_test.go`). |
| — | Notification callback | **No change**; contract documented below | The callback is an idempotent invalidation hint. The durable state carries versions and sequences. |
| — | Global mutex | **No change**; measured below | `Service.mu` caused 3.9% of lock waiting. The deliberate `worktreeMu` caused 96%. |

## Independent review of ccd4ea9 (migration 042)

| Finding | Classification | Evidence |
|---|---|---|
| Run history must keep identity, model, harness, effort and configuration after an agent changes | **Disproven concern** | Participants, sessions and `execution_runs.launch` are written once and never updated. History views read the checkpoint's runs and never join `agents`. `TestRunHistoryKeepsItsConfigurationWhenTheAgentChanges` renames, re-roles and re-models both agents and swaps their harnesses. The run records, the view and Team activity stay identical, also after a restart. |
| Referential integrity: participant creation, `BeginTurn`, deletion races, orphans | **Confirmed gap, fixed in b46b869.** No production path could create an orphan: issues hold a FK RESTRICT on agents, `SaveIssue` is refused while running, and `Start` re-checks the issue revision under `Service.mu`. The store itself, however, accepted a participant naming any UID. | `InsertParticipant` now refuses an unknown non-empty agent in the same write transaction (`store/sqlite/coord_objectives.go`). The delete guard counts participants in its own transaction. `TestConcurrentAgentDeletionNeverOrphansAParticipant`: 40 concurrent insert/delete rounds, always exactly one winner, 0 orphans. `BeginTurn` is a single transaction, so a failed begin leaves no turn. |
| Team activity semantics, old query against the new one | **Disproven concern; one intended difference** | Identical result on the owner copy (14 agents). Interrupted and running turns are counted in both; turns of participants without an agent are excluded in both. `TestTeamActivityCountsEveryTurnOfAnAgentsParticipants` covers these cases. Legacy-imported runs keep their attribution through the 042 backfill, and the migration refuses to run if attribution would change. Difference: turns from before snapshots existed (migrations 002 to 004) are now counted. The owner database has none. |
| Deletion guard is stricter: an agent with participants but no turns cannot be deleted | **Accepted** | Intended. A participant is history (messages, reviews), even without a run. |

## 1. Exactly two participants

- **Boundary.**
  - `execution.assignee` and `execution.reviewer` are fields (`service/issues/service.go:267`), and the checkpoint has fixed `Assignee` and `Reviewer` fields.
  - `assignment` requires both agents (`service/issues/service.go:1289`, `:1303`).
  - Core allows at most one assignee and one reviewer (`service/core/objectives.go:192-202`).
  - The database enforces the duties with `chk_participants_duty` (migration 026).
- **Reusable.**
  - Core objectives already hold any number of participants. Duty `""` is a generic participant.
  - Sessions, turns and usage are per participant.
- **Remediation: none.**
  - Concurrent members are concurrent issues, each with its own assignee and reviewer pair (`TestE2E11ConcurrentExecutions`).
  - A Lead plans on its own core objective, with one generic participant. It does not join the execution.
  - Generalizing to N participants would add a role model to the workflow. No listed scenario needs that.
- **Invariant.** An execution has exactly one assignee and at most one reviewer.
  - The "at most one" part matters for H3 in M2.
  - Tested by `tests/team/team_test.go` (duplicates refused) and core `validateDuties`.
- **Enables.** Concurrent members, delegation (one issue per member) and reassignment.
- **Classification.** Accepted constraint. Not M1 work.

## 2. Assignment, next step and handoff coupled to a fixed workflow

- **Boundary.**
  - `Start` reads the assignment from the issue record (`service/issues/service.go:416`, line 441).
  - `next` is the state machine (`service/issues/workflow.go:131`).
  - `handOff` addresses the reviewer (`service/issues/workflow.go:498`).
- **Reusable.**
  - `SaveIssue` followed by `Start` is the only way to assign and launch work.
  - A human and a Lead would use the same call. Nothing in the execution knows who called it.
  - `next` is a pure function of the checkpoint, so recovery is deterministic.
- **Remediation: none in M1.** No workflow engine.
  - The only workflow variation M2 needs is "no AI reviewer". That needs `assignment`, `next` and `handOff` to read one policy value (row 3).
- **Invariants.**
  - Assignment is read from the issue at `Start`.
  - A changed assignment after preparation is refused for a retry (`retryError`, `service/issues/service.go:1399`).
- **Tests.**
  - `tests/execution/reassignment_test.go` (new) for the refused retry.
  - The acceptance suites for direct assignment.
- **Enables.** Direct human assignment (now), Lead delegation (M2 #193, above the service).
- **Classification.** No M1 change.

## 3. Closed review policies and verdicts

- **Boundary.**
  - The verdict enum (`models/coordination/reviews.go:15`).
  - The `chk_reviews_verdict` CHECK (migration 026).
  - The `submit_review` MCP schema (`handler/mcp/server.go:239`).
  - `next` exits only on `APPROVED`.
- **Reusable.**
  - Core already accepts an objective without a reviewer: `requireReviewApproval` passes when there is none (`service/core/reviews.go:132`).
  - Human acceptance stays mandatory in every case (`service/core/handoff.go:79`).
  - Observed test commands are recorded per run (`Command.Test`, `service/issues/workflow.go:1257`).
- **Smallest remediation (M2 #195).** No new verdicts are needed before M2.
  1. Add `review` to the issue record and to `StartRequest`. Values: `REQUIRED` (the default, and what every existing record reads as) or `NONE`.
  2. With `NONE`:
     - `assignment` accepts an empty reviewer;
     - `handOff` records the handoff without an addressee;
     - `next` moves to `IN_REVIEW`;
     - acceptance requires an observed passing test command of the assignee.
  3. Add `ESCALATION_REQUIRED` and `INSUFFICIENT_EVIDENCE` in one migration (rebuilding the CHECK), together with core and the MCP schema. They should use the escalation cause from H1, so they come after it.
- **Invariants.**
  - With `REQUIRED`, acceptance needs the latest approved verdict on the reviewed snapshot (already tested).
  - With `NONE`, acceptance still needs the human and the observed verification.
  - No issue moves to `NONE` silently: the default stays `REQUIRED`.
- **Tests (M2).**
  - A `NONE` issue reaches `IN_REVIEW` with one run.
  - Acceptance without a passing test command is refused.
  - A `REQUIRED` issue is unchanged (existing suites).
  - Old checkpoints read as `REQUIRED` (recovery suite).
- **Enables.** Mandatory verification with selective AI review; reviewer escalation verdicts.
- **Classification.** **M2** (#195). It changes the workflow in three bounded places, so it should ship with the risk classification that chooses the policy.

## 4. Escalation cannot wait durably without failing the attempt (H1)

- **Boundary.** Each of these fails the attempt:
  - `BLOCKED:` in a final response (`service/issues/workflow.go:500`);
  - a repeated rejection, `IssueReviewUnresolved` (`:730`);
  - round exhaustion (`:738`).

  Phase `FAILED` maps to attempt status `FAILED` (`store/sqlite/executions.go:128`). A resume is a retry, and a retry counts against `maxAttempts = 3` (`service/issues/service.go:101`, `:1422`). After 3 attempts, only a fresh start remains, which means new worktrees and new native sessions.
- **Confirmed effects.**
  - A human decision requested by an agent uses up an attempt.
  - Three escalations force a fresh start, which loses native-session continuity.
  - Benchmark and insight metrics count escalations as failures.
- **Reusable.**
  - The escalation record already exists and is durable: `rejection` (`Escalated`, `Since`, `Evidence`) in the checkpoint, and the trace event `review.escalated`.
  - The `Cause` field already distinguishes how a run ended (`service/issues/types.go:52`). Its first value is never overwritten.
  - A retry with a Director comment already resumes the same sessions and keeps the accounting.
- **Smallest remediation (M1, no migration).**
  1. Add `CauseEscalation = "ESCALATION"`. Set it where the three errors above end the attempt.
  2. In the attempt count of `retryError`, do not count attempts whose cause is `ESCALATION`. The phase stays `FAILED`, so the database CHECKs and the UI are unchanged.
  3. Expose the cause in insights and benchmark exports, so that escalations are reported separately from failures.

  A distinct `WAITING` phase would need a migration that rebuilds `chk_executions_phase` and `chk_execution_attempts_status`, plus UI labels. It is deferred to M2 #196 and is needed only if the board must show waiting differently.
- **Invariants.**
  - An escalated attempt keeps its worktrees, its native sessions and its spend.
  - Its resume continues the same native sessions and does not count toward `maxAttempts`.
  - Other failures still count.
  - The first cause is never overwritten.
- **Deterministic tests (agentmock).**
  - **Escalation loop:** 4 consecutive `BLOCKED:` responses, each resumed with a comment. All resume the same native session, and none returns `IssueAttemptsExhausted`.
  - **Mixed:** 2 native errors plus 1 escalation leave one more retry.
  - **Recovery:** a restart while escalated keeps the cause.
  - **Export:** insights report the escalation separately.
- **Enables.** Durable wait and resume; reviewer escalation; technical escalation to the Lead and authority conflicts to the human (M2 adds the routing).
- **Classification.** **M1.** It fixes attempt accounting that Benchmark V1.1 would otherwise record, and it is the contract M2 #196 extends.

## 5. Reassignment preserving history, evidence and cost

- **Boundary.**
  - `retryError` refuses another agent after preparation.
  - A fresh start abandons the objective, keeps it in `history`, and creates new worktrees (`service/issues/service.go:614`).
- **Reusable.**
  - Participants and launches are immutable (review finding 1 below).
  - `issueSpend` sums every objective of the issue, abandoned ones included (`service/issues/budget.go:115`).
  - Evidence files are per run.
- **Remediation: none.** Within-attempt reassignment would carry one agent's native session to another, which no harness supports. A fresh start with the previous worktree preserved is the correct contract.
- **Invariants.**
  - The first agent's runs keep their identity, evidence and spend.
  - The issue total includes them.
  - Both agents become undeletable.
  - The retry is refused and the fresh start succeeds.
- **Tests.** `TestReassignmentKeepsTheFirstAgentsHistoryAndSpend` (new, passes under `-race`) also checks these after a restart.
- **Enables.** Reassignment, and objective acceptance with whole-delivery cost.
- **Classification.** Done, tests only.

## 6. Non-issue execution cost (H2)

- **Boundary.**
  - `usage_records` key on `turns`.
  - `LinkExecutionRun` binds a turn to an issue attempt only (`store/sqlite/executions.go:156`).
  - The chat path (`service/chat`) returns usage to the UI and persists none: `chat_messages` has no usage column.
- **Reusable.**
  - Core turns record usage at `FinishTurn` whether or not they are bound to an issue (`service/core/usage.go:72`, `service/collaboration/runner.go:364`).
  - `ObjectiveSpend` aggregates any core objective (`store/sqlite/coord_insights.go:137`).
- **Smallest remediation (M1, decision and documentation).**
  1. Lead and planning work runs on a core objective through `collaboration.Runner`, never through chat. Its cost is recorded already; M2 links that objective to its goal.
  2. Chat cost stays unrecorded and is reported as an accepted risk. Recording it needs a schema change (a usage column or a chat-turn table). That is a separate decision.
- **Invariants.**
  - Every turn of a core objective has a usage record or is counted as unreported. Unknown is never zero (ADR-006).
  - Issue spend includes abandoned attempts.
- **Tests.**
  - Existing: the usage suites in `tests/core` and the budget tests.
  - M2: a planning objective's spend is attributed to its goal.
- **Enables.** Lead decomposition cost; whole-delivery cost.
- **Classification.** **M1 decision**, no code.

## 7. Notification callback

Evaluated before any proposal, as the Director required.

- **Path.**
  - `issues.Service` calls `notify(issueID)` after each successful checkpoint (`service/issues/checkpoint.go:134`), on board changes (`board.go:132`) and on worker end (`service.go:1579`, `:1642`).
  - The desktop coalesces the calls into a set of changed issue IDs. It emits at most one batch per 200 ms (`handler/desktop/issue_events.go`).
  - The UI re-reads `GetIssueExecution` for each ID, and reads `ListIssueExecutions` once at start.
- **Durability.** Notifications are not durable, and do not need to be. The state they point to is: a checkpoint is committed before its notification is sent.
- **Ordering.** No order is promised. The consumer re-reads the latest checkpoint, whose `version` increases monotonically. A reader cannot see an older state after a newer one.
- **Idempotency.** A notification is level-triggered. Duplicates and coalescing are harmless, because the consumer re-reads the state.
- **Recovery.** A missed notification is repaired by the initial list or by the next change. After a crash, the checkpoint and the event journal rebuild the execution (`service/issues/checkpoint.go:288`).
- **Durable cursors that already exist:**
  - checkpoint `version` per execution;
  - `issue_activities.seq` per issue;
  - `messages` seq, with a `read_seq` per participant;
  - `execution_events.sequence` per run.

  The event writer flushes its bounded queue at a barrier before a run's outcome is committed (`store/events.go`). A crash can lose at most the last 250 ms of a run that is then marked interrupted.
- **Remediation: none.** The contract is: *a notification is a hint; consumers reconcile from durable state by version or sequence.*
  - An M2 orchestrator can add itself by wrapping the `Notify` function in the composition root. No core change is needed.
  - On start, it reconciles with `List`.
  - No event bus.
- **Classification.** No change. Document the contract in the system baseline.

## 8. Global mutex

Measured before any proposal.

**Method.**

- A Go mutex profile (`-mutexprofilefraction 1`) of `TestE2E11ConcurrentExecutions`: 4 concurrent issues with the real MCP endpoint and 2 repositories each.
- Timing of a checkpoint save (encode plus `SaveExecution`, which is what `persistLocked` holds `Service.mu` for). It used the owner's real checkpoints, on a copy of the database, with `synchronous=FULL`.
- The scratch measurement test was not committed.

**Results.**

| Measurement | Value |
|---|---|
| Total lock wait in `issues.Service`, E2E-11 | 706 ms |
| … of which `worktreeMu` (serialized `git worktree add`) | 678 ms (96%) |
| … of which `Service.mu` | 28 ms (3.9%): `progress` 15 ms, `handOff` 9 ms, others under 2 ms |
| Hold for an 802 KB checkpoint (largest on the owner DB) | encode 1.0 ms, save 2.4 ms p50 and 3.7 ms p95 |
| Hold for a 6 to 22 KB checkpoint (median-sized) | 0.2 to 0.3 ms |
| 16 checkpoints saved at the same moment | worst wait 25 ms |
| Native stream events (`observed`) | in memory only, no I/O under the lock |

**Assessment.**

- Persisting is the only I/O done under `Service.mu`. Heartbeats run every 30 s.
- Sixteen concurrent executions with the largest checkpoint would hold the lock about 0.3% of the time.
- SQLite admits one writer, so a finer lock would not increase write throughput.

**Remediation: none.**

- Revisit if a design writes under the lock on the stream path, or if more than about 50 concurrent executions are expected.
- `worktreeMu` is global across repositories. Making it per-repository is a possible later optimization; preparation is not on the critical path today.

**Classification.** No change.

## 9. Scenario validation

Status after H1 and H2, without M2 work:

| Scenario | Status | Evidence or gap |
|---|---|---|
| Direct human assignment | **READY** | `SaveIssue` → `Start`; acceptance suites |
| Lead decomposition and delegation | **PARTIAL** | The runtime contract is ready: a Lead turn on a core objective with recorded cost; delegation through `SaveIssue`/`Start`. Missing (M2): a goal entity, the Lead principal and tools (#193). |
| Concurrent members | **READY** | E2E-11; lock measured (row 8) |
| Mandatory verification with selective AI review | **BLOCKED** until M2 #195 | Needs the review policy (row 3). Core already supports it. |
| Reviewer escalation | **PARTIAL** → **READY** with H1 | Classified and recorded; H1 stops it from using up attempts |
| Technical escalation to the Lead | **PARTIAL** | H1 gives the durable wait. Routing to a Lead is M2 #196. |
| Objective, business or authority conflict to the human | **PARTIAL** → **READY** with H1 | `BLOCKED:` plus a Director comment resumes the same sessions |
| Durable wait and resume | **PARTIAL** → **READY** with H1 | Stop/Start and crash recovery are ready. H1 makes an escalation wait a non-failure. |
| Reassignment preserving history | **READY** | `TestReassignmentKeepsTheFirstAgentsHistoryAndSpend` |
| Objective acceptance with whole-delivery cost | **PARTIAL** | Issue spend includes failed, abandoned and review turns. Goal aggregation is M2. Chat cost is not recorded (H2 risk). |

## 10. Implementation sequence (after approval)

1. **H1.**
   - Add `CauseEscalation`, set it in the three places, and exclude it from the attempt count.
   - Expose the cause in the insights and benchmark export.
   - Add the four agentmock tests from row 4.
   - About 40 lines of production code, no migration.
2. **H2 and the notification contract.** Add a paragraph each to `docs/architecture/system-baseline.md`. No code.
3. Full verification:
   - gofmt, vet, lint and race;
   - the integration, agentmock and DuckDB-integration suites;
   - the frontend checks;
   - exact-head CI on both branches.
4. Then native acceptance and Benchmark V1.1, with the owner's approval for paid inference.

M2 order after that: #193 (goal entity and the Lead principal), #195 (review policy, then verdicts), #196 (routing; a `WAITING` phase only if needed), #197 (goal cost).

## 11. Decisions for the Director

1. **H1.** Approve the escalation cause without a migration. The alternative is a `WAITING` phase now.
2. **H2.** Accept that chat cost stays unrecorded until a separate change. The alternative is to add chat usage persistence to M1.
3. **Selective review.** Confirm that it waits for M2 #195. Confirm also that "verification" without an AI reviewer means an observed passing test command of the assignee plus human acceptance.
