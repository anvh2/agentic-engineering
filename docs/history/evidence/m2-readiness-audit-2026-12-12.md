# Runtime stability and M2 extensibility readiness audit

> **Historical** (dated 2026-12-12). Kept as evidence; may not match `master`. Current docs: [map](../../README.md).

Date: 2026-12-12. Revision: PR #168 after migration 042. Scope: the M2 management epic [#192](https://github.com/anvh2/agentic-engineering/issues/192) and issues #193 to #197.

Follow-up: the [M1 extensibility hardening proposal](../m1-extensibility-hardening.md) measures the lock and the change callback that this audit left unmeasured, and decides what M1 changes.

The audit read the code and the tests; nothing was run natively. Paths are under `app/internal/` unless they say otherwise. It proposes no M2 implementation, only the smallest changes each capability would need.

**M1 is not complete.** Runtime stability rests on hermetic evidence only: race, integration and tagged suites, recovery tests and migration checks on copies. Native acceptance of the simplified runtime and Benchmark V1.1 have not run. Both need an independent reviewer and the owner's approval for paid inference.

## 1. Readiness matrix

- **READY**: the architecture supports it now, without changes inside the execution.
- **PARTIAL**: reusable parts exist. Something can be built on top of `issues.Service`'s public API, but a contract is missing.
- **BLOCKED**: it needs a change to the core contract or the database schema first.

| Capability | Status | Reusable now | Missing contract | Changes the execution internals? |
|---|---|---|---|---|
| Human direct assignment (#193) | **READY** | `Start` reads the assignee and reviewer from the issue record (`service/issues/service.go:416`, line 441). `SaveIssue` sets them (`service/issues/board.go:60`). No Lead call is involved. | None | No |
| Lead assignment through the same contract (#193) | **PARTIAL** | The same `SaveIssue` → `Start` path. A Lead turn can run through `collaboration.Runner.RunTurn` (`service/collaboration/runner.go:113`) on a core objective with one generic participant; core allows `Duty ""` (`service/core/objectives.go:192`). | A principal and tool surface for the Lead. MCP tools are global and authorize by objective and duty (`handler/mcp/server.go:239`); there is no project-scoped principal that may assign or start issues. | No: it sits above `issues.Service` |
| Objective-level orchestration, dynamic planning | **PARTIAL** | `issues.Service`'s public API: `SaveIssue`, `Start`, `Stop`, `Get`, `List`, `Accept`. The change callback `notify func(string)` (`service/issues/service.go:216`) gives an event-driven, non-polling hook. | An M2 goal entity that groups issues. `working.Issue` has no parent or dependency (`models/working/issue.go:67`). The callback has a single subscriber, the desktop. | No |
| Parallel member execution | **READY** | One worker per execution (`service/issues/service.go:1512`) and one worktree per issue and repository (ADR-012). `TestE2E11ConcurrentExecutions` (`tests/acceptance/concurrency_test.go:27`). | No cap on concurrent executions or per agent. | No |
| Dependency scheduling | **PARTIAL** | Repository delivery order exists (`models/working/project.go:49`, `DeliveryDependencies`). An orchestrator can start an issue when another reaches `ACCEPTED`, through the callback. | Issue-to-issue dependencies on the M2 goal entity | No |
| Dynamic risk classification (#194) | **PARTIAL** | The history it needs is kept per agent and model: participants, turns, usage, reviews, attempts (see the [retention policy](../../planned/retention-policy.md)). The authority ranking is in `service/issues/authority.go`. | A risk or policy input on `StartRequest` (`service/issues/types.go:72`), and recording of the decision | Only to consume the class (next row) |
| Selective review, low risk without AI review (#195) | **PARTIAL** | Core already accepts an objective without a reviewer: `requireReviewApproval` passes when there are none (`service/core/reviews.go:132`). | The issue layer always requires a reviewer. `assignment` refuses an empty reviewer (`service/issues/service.go:1303`). `next` loops until `VerdictApproved` (`service/issues/workflow.go:131`). `handOff` addresses the reviewer (`service/issues/workflow.go:498`). | **Yes**: `assignment`, `next` and `handOff` would read the review policy |
| New verdicts `ESCALATION_REQUIRED`, `INSUFFICIENT_EVIDENCE` (#195) | **BLOCKED** | Review rounds and escalation after a repeated rejection (`service/issues/workflow.go:725`) | Verdicts are an enum (`models/coordination/reviews.go:15`) with a database CHECK (migration 026, `chk_reviews_verdict`), plus the `submit_review` schema | **Yes**: core, MCP and a migration |
| Durable escalation (#196) | **PARTIAL** | Exceptions are durable and classified. `BLOCKED:` in a final response fails the attempt with `IssueHandoffIncomplete` (`service/issues/workflow.go:499`). An unresolved review ends with `IssueReviewUnresolved`, and round exhaustion with `IssueReviewRounds` (`pkg/erp/errors.go:128` to `132`). Each has an execution summary, and the Director's retry with a comment resumes the sessions and keeps the accounting. | A structured escalation record (evidence, actions tried, decision requested) and a route to the Lead or the human. Today every exception ends the attempt as `FAILED` and only the Director resolves it. | **Yes**: an escalation needs a waiting state, or a record that is not a failure |
| Reassignment | **PARTIAL** | Between attempts: `SaveIssue`, then a fresh `Start`, which keeps the spend of abandoned objectives (`service/issues/budget.go:115`). | Reassignment within an attempt. `retryError` refuses a changed agent once preparation is done (`service/issues/service.go:1399`), so a new agent always starts a new native session. | Only if context must carry over to the new agent |
| Pause and resume | **READY** | `Stop`, then `Start`, resumes the native sessions. Recovery after a crash rebuilds from the event journal (`TestAbruptTerminationRecovery`). | A pause that waits for a human decision without failing (see escalation) | No |
| Objective-level evidence and acceptance | **PARTIAL** | Acceptance per issue, with snapshot integrity and the latest approved review (`service/core/handoff.go:79`). Delivery per repository group. | Acceptance of a goal made of several issues | No: it would aggregate per-issue acceptances |
| Total cost accounting (#197) | **PARTIAL** | Usage per turn, unknown never zero (ADR-006). Spend per issue includes failed attempts, reviews, rework and abandoned objectives (`service/issues/budget.go:112`). | Cost of Lead turns. `LinkExecutionRun` binds a turn only to an in-progress issue attempt (`store/sqlite/executions.go:156`), so a planning turn has no attribution, and nothing aggregates over a goal. | No: it needs a binding for a non-issue turn |
| Scoped context | **READY** | Knowledge selection by role, language and assignment within the 24 KB bootstrap. A Lead is a role in the knowledge manifest; the runtime hardcodes no role. | None | No |
| Role-based authority | **PARTIAL** | The precedence of instruction sources (`service/issues/authority.go`), the duty checks in core (`service/core/reviews.go:39`), per-turn credentials | Authority per role. Every agent sees the same four tools, and core checks only the duty. Participant duties are fixed by a database CHECK (migration 026, `chk_participants_duty`). | Core and a migration, if the Lead is a duty |

## 2. Can Lead, delegation and escalation avoid the execution internals?

- **Lead and delegation: yes.** A Lead can sit above `issues.Service` and use only its public API and the change callback.
  - It assigns through the issue record and starts through `Start`.
  - It observes through `Get`, `List` and the callback.
  - Its own turns run through `collaboration.Runner` on a core objective with one generic participant.
  - The workflow state machine (`next`, `implement`, `review`), the checkpoint and recovery stay untouched.
- **Selective review and the new verdicts: no.** The issue workflow hardcodes one assignee, one reviewer and approval as the only exit:
  - `execution.assignee` and `execution.reviewer` are fields (`service/issues/service.go:267`);
  - `next` exits only on an approved verdict;
  - verdicts are a closed enum in core and the database.
- **Escalation as routing: no, a small change.** Classification exists, but each exception ends the attempt. Routing one to the Lead without failing the attempt needs a waiting state, or an escalation record the workflow can resume from.

## 3. Coupling risks

1. **Name collision.** The core *objective* is the authorization and collaboration scope of one execution: one per attempt, recreated by a fresh start. The M2 *objective* is a business goal made of several issues. Using one name for both would couple the goal to the per-attempt credentials. Give the M2 entity its own name and table.
2. **A two-role workflow with one lock.** `service/issues/service.go` (1,719 lines) and `workflow.go` (1,592) serialize every execution through one `Service.mu` (`service/issues/service.go:237`). Fine for a few parallel issues; unmeasured for a Lead that starts many.
3. **One change subscriber.** `notify` has a single consumer. An orchestrator would compete with the desktop for it.
4. **Closed enums in database CHECK constraints** (duty, verdict, phase, status). Every new value needs a migration. That is intended, but it lengthens each M2 step.
5. **Run attribution.** Cost and events key on `execution_runs`, which require an in-progress issue attempt. Lead turns fall outside the ledger unless a binding is added.

## 4. Smallest changes, in dependency order (not implemented)

1. Record the M2 goal name and its relation to issues and core objectives in an ADR. No code.
2. Add a run binding for turns outside an issue attempt, so Lead cost enters the ledger: a nullable goal reference, or a separate binding table. One migration and the `LinkExecutionRun` caller.
3. Make `notify` a list of subscribers. Local to `issues.Service` configuration.
4. Add a review policy input to `StartRequest`, read by `assignment`, `next` and `handOff`. The only change inside the workflow that #195 needs.
5. Extend the verdict enum, the `submit_review` schema and the CHECK constraint, in one migration with the core rules.
6. Add an escalation record and a waiting state that resumes without a fresh attempt.
7. Add a project-scoped principal and the Lead's tools in `handler/mcp` and core.

Changes 1 to 3 touch no execution internals; changes 4 to 6 do, in bounded places.

## 5. Tracked separately

**ACP chat knowledge directory parity** is tracked in [#198](https://github.com/anvh2/agentic-engineering/issues/198):

- The default ACP chat reuses its native session across prompts.
- On-demand knowledge is materialized per prompt in a temporary directory outside the session's working directory.
- The legacy JSONL chat gives Claude that directory with `--add-dir`.

The legacy chat runtime stays until the ACP path is shown to read on-demand knowledge natively.
