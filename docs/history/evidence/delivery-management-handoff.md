# Delivery Management: handoff

> **Historical** (dated 2026-12-06). Kept as evidence; may not match `master`. Current docs: [map](../../README.md).

Branch `feat/v2-runtime-efficiency-observability`, PR #83. Issues #102, #103, #104 and #105.
Written 2026-12-06. UI handover baseline: `3e8534f`.

> **Superseded in part, 2026-12-13.** The Owner simplified delivery (ADR-018, migration 056): it now ends at the draft pull request. Package and version gates, the registry check, dependency ordering, merge from the application, `Refresh` and CI/approval polling described below were removed. This file is the record of the original build; the current design is in `docs/v2/decisions.md` and `docs/v2/sqlite-architecture.md`.

This records what was built, how it fits together, what was verified and what was not, and what the owner must still
accept on the desktop. Repository evidence wins over this document: check the commits named here before relying on a
claim.

## 1. Status

| Phase | Scope | Commit | Implemented | Automated evidence |
| --- | --- | --- | --- | --- |
| 1 | Domain, schema, persistence, project defaults | `4a043fd` (migration 032), `fb38186` | Yes | Domain table tests, SQLite store tests on a real database |
| 2 | Deterministic delivery: patch, local commit, push, draft PR, guarded merge | `f62327f` | Yes | Real Git repositories with bare remotes, mocked provider, fault and crash injection |
| 3 | Dependency plan, ordering, separate gates | `f62327f` | Yes | Same suite, plus gate scenarios |
| 4 | Backend integration and UI | `a8809f6`, `7313fd8` | Yes, except owner UX approval | AgentMock execution tests, frontend typecheck, build and a node test |

Implemented and tested is not the same as accepted. Section 8 lists what only the owner can confirm. Nothing here ran
against a real GitHub repository, a real Claude or Codex session, or the desktop window.

## 2. Approved decisions and how each is met

| Decision | Where it lives |
| --- | --- |
| Delivery belongs inside Working | The Delivery tab, board indicator and acceptance dialog in `work/`. No new navigation entry. |
| Acceptance and delivery have independent lifecycles | The attempt becomes `ACCEPTED`; the group has its own status. The issue is `DONE` only when the group completes. |
| One accepted attempt owns one group; one repository delivery per changed repository | `delivery_groups.attempt_id` is unique. Unchanged repositories get no row. |
| SQLite is the source of truth | All state is in migration 032. The UI keeps nothing in the browser. |
| The project default is not remote authorization | `working_projects.delivery_policy` only preselects the dialog. Push needs `remote_authorization` set at each acceptance. |
| Push and merge need separate authorization | Push and draft PR are covered by `PUSH_AND_DRAFT_PR`. Merge needs a second action naming the exact head. |
| Retries do not rerun agents | `Service.Retry` returns one repository to `PENDING`. No code path in the delivery service starts a turn. |
| Upstream merge and package availability are separate gates | `UPSTREAM_MERGE`, `PACKAGE_PUBLISHED` and `VERSION_AVAILABLE` are three rows in `delivery_gates`. |
| DONE only when the policy is satisfied | `settleGroup` moves the issue to Done in the transaction that completes the last repository. |

Policies: `KEEP_ISOLATED` completes at acceptance. `EXPORT_PATCHES` writes the reviewed patch. `LOCAL_COMMITS` creates a
dedicated branch. `PULL_REQUESTS` pushes that branch and opens a draft PR, then waits for gates and a merge
authorization.

## 3. Data model (migration 032)

| Table | Purpose |
| --- | --- |
| `delivery_groups` | One per attempt. Policy, derived status, `plan_revision`, the reviewed plan, remote authorization, CAS `version`. A `PLANNED` row is inert until acceptance activates it. |
| `repository_deliveries` | One per changed repository. Binds the delivery to `base_commit`, `snapshot_commit` and `patch_sha256`. Holds status, `recovery_class`, `recovery_revision`, the PR number, URL and last observed head, CI, approvals and protection, and `merge_authorized_head`. |
| `delivery_gates` | One row per downstream, upstream and kind. |
| `delivery_operations` | The ledger. One row per repository and kind, with an `idempotency_key` of `<repository uid>:<kind>`, the original intent and the confirmed result. |
| `delivery_events` | Append-only audit trail and the Activity timeline. |
| `working_projects` | Two new columns: `delivery_policy` and `delivery_dependencies`. |

Key invariants:

- **One transaction per change.** `ChangeRepository` checks the declared transition, the expected status and, for a
  retry, the expected recovery revision; then it writes the columns, the audit event, the group's derived status and
  the issue move to Done. A refused change leaves no event.
- **Acceptance activates the group.** `SaveExecution(ACCEPTED)` calls `activateDelivery` in the same transaction. A
  group with work keeps the issue `IN_REVIEW`. An attempt without a group, or a group with nothing to deliver, keeps
  the earlier behaviour: Done at once.
- **Intent before effect.** `StartOperation` records the intent before any Git or provider call and returns the first
  intent on every repeat, so a restart reuses the same commit time and message.
- **Separate gate rows.** A package gate is only asked after its upstream merge passed. A passed gate never regresses.
  Package gates are `NOT_REQUIRED` when the policy publishes nothing.
- **History is never rewritten.** A fresh attempt creates a new group. Earlier groups and their branches stay.

## 4. Runtime

Package `internal/service/deliveries`. Boundaries are interfaces so tests fake only the provider and registry: `Git`
(real Git), `Provider` (`gh`), `Registry` (Go modules).

| File | Role |
| --- | --- |
| `plan.go` | `Preview` and `Prepare`. Builds the plan, runs the blockers, refuses a plan the Director did not review. |
| `engine.go` | The per-repository state machine, parallel passes, operation ledger. |
| `verify.go` | Reads CI, approvals and protection for the exact head; the guarded merge. |
| `gates.go` | Dependency gates. |
| `actions.go` | `Merge`, `Retry`, `Refresh`, `Resume`. |
| `queries.go`, `view.go` | Project-scoped reads shaped for the UI. |

`internal/external/workspace/publish.go` holds the Git operations, `internal/external/remote` the GitHub adapter and
`internal/external/registry` the downstream version check. Whether an upstream release is published is read by the service from the release tag on the upstream remote.

### Safety properties and where they are tested

| Property | Mechanism | Test |
| --- | --- | --- |
| The original checkout is never changed | Only objects and one new branch ref are written. No checkout, merge or reset. | `TestCommitBranchLeavesTheCheckoutUntouched`, and the same assertion in the service and execution tests |
| Unreviewed content is never published | `VerifySnapshot` checks the single-commit parent, the base and the patch digest before every operation. | `TestVerifySnapshot`, `TestChangedSnapshotFailsOnlyItsRepositoryAndNeedsANewReview` |
| No duplicate commit, push or PR after a crash | The commit is deterministic. Push reads the remote ref first. PR creation looks the branch up first. | `TestRestartAfterACommitCrashReconcilesWithoutDuplicates`, `TestACrashAfterPushNeitherPushesNorOpensTwice`, `TestACrashAfterPullRequestCreationFindsItAgain` |
| A branch holding other content is never overwritten | `CommitBranch` compares tree and parent. Push never forces. | `TestCommitBranchIsIdempotentAndNeverOverwrites`, `TestPushAndReconcile` |
| Merge only at the reviewed head | The authorization names the head; it must equal the delivery commit and the provider's current head; the provider enforces `--match-head-commit`. | `TestPullRequestFlowMergesOnlyTheExactReviewedHeadAfterSeparateAuthorization`, `TestAHeadChangedAfterReviewNeedsANewReview` |
| Merge needs CI, approvals, protection and gates | Read at poll time and again at the moment of merging. No checks reported is not a pass. | `TestMergeNeedsEveryRequirementOfTheExactHead`, `TestRequirementsAreCheckedAgainAtTheMomentOfMerging` |
| A failure keeps sibling repositories | Failures are recorded on the repository. | `TestFailuresAreSanitizedAndRetryableWithoutRedoingCompletedWork`, `TestChangedSnapshotFailsOnlyItsRepositoryAndNeedsANewReview` |
| Credentials never reach storage | Failure text is stripped of URL userinfo and provider tokens. | `TestFailuresAreSanitizedAndRetryableWithoutRedoingCompletedWork` |

## 5. API and wiring

| Piece | Location |
| --- | --- |
| Acceptance | `issues.Service.PreviewDelivery`, `AcceptWithDelivery`. `Accept` is unchanged. |
| Desktop | `IssueRuntime.PreviewDelivery`, `AcceptIssueWithDelivery`; a new binding `DeliveryRuntime` with `IssueDelivery`, `IssueDeliveryHistory`, `ProjectDeliveries`, `MergeDelivery`, `RetryDelivery`, `RefreshDelivery` |
| Startup | `cmd/issues.go` builds the service, calls `Start` after the issue service restores its executions, and closes it before the event stream. |
| Provider seam | `cmd/seam_default.go` uses the Director's `gh` login. `cmd/seam_agentmock.go` refuses every provider call. |
| Errors | `erp.Delivery*` in the catalog. |

The Director's choice must name the plan revision from `PreviewDelivery`. The plan is stored as `PLANNED` first, then
`Accept` runs, then the group is resumed. A refused acceptance leaves an inert plan that the next attempt replaces. A
repeated acceptance returns the first result.

Delivery needs isolated workspaces. An issue run in the selected checkout can only keep its result isolated; the preview
says so and the acceptance refuses.

## 6. Frontend

| File | Role |
| --- | --- |
| `services/delivery.ts` | Per-issue state, bounded history paging, project summaries and realtime refresh on the existing `issue-execution` event. A change of group status reloads the board. |
| `services/delivery-config.ts` | Text form of a project's dependencies. |
| `services/issue-runtime.ts` | `acceptIssueWithDelivery`. |
| `work/delivery.tsx` | The approved components. `DeliveryAccept` now loads the plan for the chosen policy and shows blockers. |
| `work/Work.tsx`, `work/execution.tsx` | Wire the real group, history and actions. |
| `pages/projects.ts`, `controller.ts` | Project default policy and dependencies under General. |

The shipped components were reused. Changes to them: the plan comes from the runtime per policy, the confirmation of the
dependency plan is asked only when gates exist, the empty state no longer says "no backend", the history has a "Show
earlier attempts" button, and the Delivery tab has "Check now". The project save used to rebuild the project without its
delivery fields; it now carries them.

## 7. Verification

### Run, and passed

| What | Result |
| --- | --- |
| `go test -race` of `internal/models/delivery`, `internal/external/{remote,registry,workspace}`, `internal/store/...`, `internal/service/deliveries` | Pass |
| `go test -race -tags integration ./tests/execution -run <delivery tests>` | Pass: local behaviour of all non-remote policies, refused remote delivery, a stale plan, an in-place workspace, restart, history across a fresh attempt |
| `go test -race` of `internal/service/...`, `internal/handler/...`, `cmd`, `tests/core`, `tests/recovery` | Pass |
| golangci-lint v2.15.0 over `cmd`, `internal`, `tests` | 0 issues (installed outside the repository) |
| `npm run typecheck`, `npm run build`, the three node tests | Pass |
| `wails generate module` | Run with Wails 2.10.2; file modes normalised to the index |

Deterministic fixtures: real Git repositories with local bare remotes, the real SQLite store, a fake provider and registry,
a clock, a barrier that proves repositories deliver in parallel, and injected crashes after commit, push, PR creation and
merge. No paid inference ran.

### Not run

- Anything against GitHub. The `gh` adapter is tested through a fake runner and its argument lists, not a live repository.
- The pull request policy end to end through `AcceptWithDelivery`: the execution tests only prove it is refused without a
  usable remote. Its flow is covered at the delivery service level.
- The desktop window: dialogs, tabs, indicators and the project form were checked by typecheck and build only.
- `app/tests/ui/run.sh`, `wails build`, `govulncheck`, `gitleaks` and the DuckDB integration tests locally.
- CI on the final head: check `gh pr checks 83` on the exact head before merging. Do not merge before human review.

## 8. Manual desktop acceptance

Use the AgentMock build. These steps have not been run.

1. Open a project with two linked repositories. Under General, set the default delivery policy to Local commits. Declare
   `lib -> api`. Save, reopen, and confirm both persist.
2. Run an issue to In Review. Open Accept & Deliver. Confirm the policy is preselected, the plan loads, the target and
   delivery branches show, and Accept stays disabled while it loads or while blockers show.
3. Choose Keep isolated and accept. Confirm the issue becomes Done and the Delivery tab shows a completed group.
4. Repeat with Export patches and Local commits. Confirm the repository cards fill in, the board indicator moves, and the
   issue becomes Done only once every repository completed.
5. Choose Pull requests in a project whose repository has no GitHub remote. Confirm the blocker text and that Accept stays
   disabled.
6. With a real GitHub remote and the Director's `gh` login, choose Pull requests without the authorization box. Confirm it
   stays disabled. Authorize and accept. Confirm a draft PR, the open-in-browser link and the exact head. Confirm nothing
   merges without Review merge.
7. After checks pass and approvals exist, authorize the merge. Confirm the merge and that the issue becomes Done.
8. Make a repository fail (for example reject the push). Confirm the other repository completed, the group shows partial
   success, the recovery panel states the reason, and Retry works once and not after another failure.
9. Quit the app between steps 6 and 7 and reopen. Confirm the delivery resumes without a second PR.
10. Reopen the issue, start fresh, accept. Confirm the earlier attempt appears under Delivery history, read-only.

Owner UX approval is still open for the blockers panel, the "Check now" button and the project Delivery section wording.

## 9. Limitations and deviations

- **Required approvals.** GitHub reports no decision when a branch has no review rule. That is treated as satisfied.
  Branch protection comes from the merge state GitHub reports; an unknown state is not a pass.
- **A repository without CI cannot be merged by the app.** No checks reported is not a pass. Merge it on the provider.
- **Providers.** GitHub only. Another host is a blocker in the preview.
- **Package gates.** Go modules only: published means the version is a tag on the upstream remote; available means
  `go list -m` resolves it in the downstream checkout. Other ecosystems need another registry implementation.
- **The in-memory store does not implement delivery.** Only SQLite does. Tests that need delivery use SQLite.
- **Project scope.** Reads check the issue's project. Mutations are addressed by the issue's unguessable ID only.
- **Polling.** Open pull requests are read every 30 seconds by default (`CheckInterval`). A change is announced through
  the existing `issue-execution` event, so the UI is as fresh as the next poll.
- **Reviewed content that changed is not recoverable by retry.** The Director runs the issue again so the new change is
  reviewed. This is intended.
- **Engineering knowledge.** TST-15 asks for one test file per source file. `plan.go`, `actions.go`, `queries.go` and
  `view.go` are covered through `engine_test.go`, `verify_test.go`, `gates_test.go` and the execution tests rather than
  files of their own; shared fixtures live in `service_test.go`.
- **Migration policy.** Only an up migration, as the repository does. Existing executions have no group, and their
  issue is already Done.

## 10. Working with the other agent

The Human–Agent Collaboration work is recorded in [human-agent-collaboration-handoff.md](human-agent-collaboration-handoff.md).
Migration 031 and 033 are its schema; 032 is this. SQLite requires contiguous versions, so a number cannot be pushed
before the ones below it. Shared tree rules: stage exact paths, never stash, reset or check out over files, run
`wails generate module` instead of merging `wailsjs` by hand, and `git fetch` before every push.
