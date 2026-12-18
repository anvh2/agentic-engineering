# M1 hardening: UAT traceability matrix

Branch `hardening/m1-alpha3`, Draft PR #220. This matrix maps the M1
hardening mission's scope to the code and tests on this branch. There is no
separate UAT document, so the requirements are the six scope items of the
mission statement, split into checkable rows. It is updated with every fix
round; the PR conversation holds the commit SHA and CI run of each round.

Status values:

- **Met**: the behaviour exists and a test on this branch shows it.
- **Met (this PR)**: a fix on this branch made it true; its test fails without the fix.
- **Partial**: some of it exists; the gap is stated.
- **Gap**: not implemented yet; the plan column says what is planned.
- **Owner decision**: needs a product or security decision before it is built.
- **UNVERIFIED-needs-mac**: needs the app on a Mac, signed-in Claude/Codex or paid inference. None was available, so none was simulated.

Evidence classes follow `m1-final-hardening-2026-12-18.md`.

## 1. Consolidation

| ID | Requirement | Status | Evidence |
|---|---|---|---|
| R1.1 | #217 (notarize the app, Gatekeeper check of the DMG, entitlements) consolidated into #220 | Met (this PR) | `578c3b0`; `app/tools/package-macos.sh`, `app/build/darwin/entitlements.plist`. Signed path UNVERIFIED-needs-mac (needs the `macos-signing` secrets). |
| R1.2 | #211 (first-run onboarding) consolidated | Met (this PR) | `99611a0`; `frontend/src/services/first-run.ts`, `tests/first-run.test.mjs`, `docs/QUICKSTART.md`. The README marketing rewrite is left to the docs consolidation (positioning is the Owner's). |
| R1.3 | #218 (chat permission approval) consolidated | Met | Superseded by #216, already on master: the approval registry in `internal/external/acpclient/permission.go`, `docs/operations/chat-permission-approval.md`. The one behavioural difference (#218 offered only Allow once / Reject) is an Owner decision, see D-3. |
| R1.4 | Docs #214 and #215 consolidated separately | Gap | Planned as its own docs pass after the runtime fixes. #215 carries pricing and incentive spend that need Owner approval and is not taken as is. |

## 2. Repository and workspace

| ID | Requirement | Status | Evidence |
|---|---|---|---|
| R2.1 | Recursive discovery of repositories under a folder | Met (this PR) | `386e351`: an unreadable folder or a broken `.git` file is skipped and reported instead of failing the scan; the entry/time limit returns what was found and says the list may be incomplete. `handler/desktop/project_discovery_test.go`, `frontend/tests/folder-link.test.mjs`. |
| R2.2 | Unlink a repository without breaking work that uses it | Met (this PR) | `cf1404c`, `e7b632a` (P-05): the save transaction refuses to unlink a repository that a non-terminal execution or an uncompleted delivery uses, and names the issues. `store/sqlite/projects_test.go` `TestUnlinkingARepositoryWaitsForItsUnfinishedExecutions`, `delivery_test.go` `TestUnlinkingARepositoryWaitsForItsUnfinishedDelivery`, `service/project/save_test.go` `TestSaveKeepsARepositoryLinkedWhileAnExecutionUsesIt`. |
| R2.3 | Rescan a linked folder | Met (this PR) | `386e351`: a complete rescan adds new repositories and names linked ones it no longer finds; they stay linked until the Owner unlinks them (R2.2 applies). A truncated rescan reports nothing as gone. |
| R2.4 | A folder chosen inside a repository, and a non-Git folder | Met (this PR) | `386e351`: the scan names the enclosing repository and links it after a yes; a plain folder is offered Git initialization (R2.5). |
| R2.5 | Git initialization only with approval | Met (this PR) | `386e351`: `workspace.Initialize` runs `git init` only; `workspace.CommitInitial` records the non-ignored files in a first commit. The desktop asks before each step and says what the commit will hold; nothing is pushed. `external/workspace/init_test.go`. |
| R2.6 | `~/` and symlinked paths stored as the resolved root | Met | P-03 `bada21d4`, `service/project/save_test.go` `TestSaveStoresTheResolvedRepositoryRoot`. Rows linked before that fix keep their old path (QA-04, P2). |

## 3. Execution

| ID | Requirement | Status | Evidence / plan |
|---|---|---|---|
| R3.1 | Issue-level repository scope | Met (this PR) | An issue may name some of its project's linked repositories (`issues.scope`, migration `059_issue_scope.sql`; empty = all). The store refuses a repository the project does not link (`store/sqlite/issues.go` `requireScope`), the execution works only in the chosen ones (`workflow/start.go` `scoped`), and a retry refuses a changed scope once worktrees exist. A repository that was unlinked after it was chosen fails the start with `IssueScopeInvalid` and an actionable message. Tests: `store/sqlite/issues_test.go` `TestIssueScopeStaysOnRepositoriesItsProjectLinks`, `service/work/issues_test.go`, `workflow/start_test.go`, `tests/execution/issue_scope_test.go`. UI: Repositories checkboxes in Properties; CLI: `antra issue create --repository`. |
| R3.2 | Base and target branch per issue | Met (this PR) | An issue may name a base branch (isolated workspace only). Each worktree starts from that branch, looked up locally and then as `origin/<branch>` (`external/workspace/workspace.go` `startCommit`); the canonical checkout is not switched. A repository without it fails with `IssueBaseBranchMissing` ("fetch it or choose another base branch") and a retry works once it exists. Delivery targets the base branch instead of the checked-out branch (`service/delivery/plan.go`). Agents see the branch in their repository list. Tests: `workspace_test.go` `TestCreateStartsFromTheIssueBaseBranch`, `delivery/plan_test.go`, `tests/execution/issue_scope_test.go`. |
| R3.3 | Worktree isolation | Met | One worktree per issue and repository under `<repo>/.worktrees/`, ignored by Git (`external/workspace/workspace.go` `Create`); `tests/execution/shared_worktree_test.go`, `review_independence_test.go`. |
| R3.4 | Concurrency | Met | `tests/execution/issue_control_storm_test.go` `TestConcurrentControlsLaunchOneTurn`, `tests/stress/contention_test.go`, repeated Start runs once (`fresh_test.go` `TestRepeatedStartRequestRunsOnce`). Real parallel native runs UNVERIFIED-needs-mac. |
| R3.5 | Retry and resume | Met | `workflow/start.go` `retryLocked`/`retryError` (3 attempts, refuses a changed scope); `tests/execution/retry_rounds_test.go`, `fresh_test.go`, `turn_continuation_test.go`. Real native resume UNVERIFIED-needs-mac. |
| R3.6 | Recovery after a crash or shutdown | Met | `workflow/recovery.go`; `tests/recovery/crash_test.go` `TestAbruptTerminationRecovery`, `recovery_test.go` `TestRestoreInterruptsAnInFlightExecutionAndRetainsWorkspaceReferences`. Process watcher after a real crash UNVERIFIED-needs-mac (macOS-only process table). |

## 4. Runtime and environment

| ID | Requirement | Status | Evidence / plan |
|---|---|---|---|
| R4.1 | Preflight before dispatch | Met | `service/execution/runtime/environment/check.go` (tools named by manifests, Go and Node versions, writable worktree and temp); `tests/execution/preflight_test.go`, `preflight_probe_test.go`. |
| R4.2 | Toolchain found when the app starts from Finder | Met | A-02/P-04 (`agent.ResolvedPATH`), `TestReviewerToolchainShadowedByLoginShellFailsBeforeDispatch`. |
| R4.3 | Network access for executions | Owner decision | Claude runs sandboxed with unsandboxed commands off; Codex runs `workspace-write` (network off). Nothing opens the network today, and this pass will not open it globally. See D-1. |
| R4.4 | Private dependencies | Met for installed npm trees; network fetch is an Owner decision | Go builds use the Owner's module cache (`GOPROXY=off` probes). A fresh isolated worktree now gets the canonical checkout's `node_modules` wherever both pin the same `package-lock.json`/`npm-shrinkwrap.json`, by copy-on-write clone only (`cp -c` on APFS, `--reflink=always` on Linux), with no network or credentials; elsewhere nothing is copied and preflight still advises `npm ci` (`external/workspace/seed.go`, `seed_test.go`; `tests/execution/seeded_dependencies_test.go`). The real clone runs in the macOS CI job "Dependency seeding on APFS"; Linux CI runners cannot clone, so they check the selection logic and skip the clone. Fetching private packages from inside a run is D-1. |
| R4.5 | Remote code generation (generators that download plugins or schemas) | Owner decision | Same constraint as R4.3: such a step fails inside the sandbox today. See D-1. |
| R4.6 | Permission approval | Met (Chat) / Owner decision | Chat: approval registry and Permission card (#216, master). Issue executions run non-interactively under the sandbox and never auto-approve. Whether Chat shows the adapter's "Always allow" is D-3. Real cards UNVERIFIED-needs-mac. |
| R4.7 | Cross-repository integration (one issue across several repositories) | Met for implement, review and delivery; build integration UNVERIFIED | Every repository in the issue's scope gets a worktree, passed to the harness with `--add-dir` (`external/agent/claude.go`, `codex.go`) and listed in the prompt. The mock end-to-end lifecycle already runs two repositories (`tests/execution/lifecycle_test.go` changes `0/hello.txt` and `1/lib.txt` through implement, review and accept), and `issue_delivery_test.go` delivers both. Not verified: a real native build that compiles one repository against another's worktree. |

## 5. CLI, errors, observability, context

| ID | Requirement | Status | Evidence / plan |
|---|---|---|---|
| R5.1 | CLI consistency | Partial | `tests/cli/issue_cli_test.go`, `antra issue assign --reviewer` (`983990bc`). The CLI is available in Direct Chat only, not inside issue executions (C-05, accepted for M1 pending Owner). `antra issue create` takes `--repository` (repeatable, by name or id) and `--base-branch` (`handler/cli/create.go`, `create_test.go`); `antra issue update` takes the same plus `--all-repositories` (`update.go`, `update_test.go` `TestUpdateChangesAnIssuesRepositoryScope`). |
| R5.2 | Actionable errors | Met, extended | Public reasons in `internal/pkg/erp/errors.go` each say what to do; this PR adds `RepositoryInUse` (names the issues) and actionable Git init and scan messages. |
| R5.3 | Observability | Met | DuckDB traces (`tests/execution/*trace*_test.go`), `antra.log` (D-03). Native token counts UNVERIFIED-needs-mac. |
| R5.4 | Context and token efficiency | Met (bytes) | Antra's own prompt bytes measured before/after (`context-efficiency-audit.md`): first turn about 101 tokens of Antra text. Real token, cache and cost numbers UNVERIFIED-needs-mac. |

## 6. Data preservation

| ID | Requirement | Status | Evidence |
|---|---|---|---|
| R6.1 | User data and workspaces are not destroyed | Met, extended | Worktrees are kept on fresh start (`kept-worktree` notice), backup before migration (`store/sqlite/upgrade_test.go`), newer-schema refusal; this PR keeps a repository linked while work uses it (R2.2) and never commits or pushes during Git init without a yes. |
| R6.2 | Execution history kept | Met | Forward-only migrations; `IssueRecordUnreadable` sets an unreadable record aside without changing it; `tests/execution/run_history_mutation_test.go`. |
| R6.3 | Partial implementation kept | Met | Turn limits stop the turn and keep the work (`TurnTimeReached` and siblings); `tests/execution/turn_limits_test.go`, `stop_cause_test.go`. |

## Owner decisions raised by this matrix

- **D-1 Network and private dependencies.** Options: (a) keep runs offline and rely on dependency seeding (R4.4) and the Owner's caches; (b) a per-project, off-by-default allowlist of registry hosts passed to Claude's sandbox; Codex cannot scope hosts, so it would get network only when the Owner turns it on for that project. Recommendation: (a) now, (b) only if a real project needs it.
- **D-2 Signing.** Add the `macos-signing` secrets and restrict that GitHub environment to `master` and release tags.
- **D-3 Chat "Always allow".** #216 shows every option the adapter offers, including "Always allow"; #218 offered only Allow once / Reject. Keep #216's behaviour, or hide standing grants.
- **D-4** Release name (suggested `v0.1.0-alpha.4`), chat knowledge on demand vs inline, and accepting C-02/C-05 for M1 (from the PR description).
