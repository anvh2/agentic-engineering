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
| R1.4 | Docs #214 and #215 consolidated separately | Met for #214; #215 held | #214's restructure merged onto current `master` as draft #223, with its one conflict (`docs/operations/macos-release.md`, rewritten on `master` for signing) carried into `docs/engineering/release.md`; every relative link resolves. #215 stays a separate draft: its strategy and pricing need the Owner, and its engineering audit is checked below (A-01 to A-20). When #223 merges, this file moves to `docs/history/evidence/`. |

## 2. Repository and workspace

| ID | Requirement | Status | Evidence |
|---|---|---|---|
| R2.1 | Recursive discovery of repositories under a folder | Met (this PR) | `386e351`: an unreadable folder or a broken `.git` file is skipped and reported instead of failing the scan; the entry/time limit returns what was found and says the list may be incomplete. `handler/desktop/project_discovery_test.go`, `frontend/tests/folder-link.test.mjs`. Round 3 (QA-005, `9bb4886`): the scan also looks up to three folder levels inside a repository for a separate one with its own `.git` folder (a submodule stays part of its repository) and checks a symlink outside any repository for a repository at its target; `TestScanFolderFindsARepositoryInsideAnotherAndOneBehindASymlink`, `tests/qa` `TestQA005NestedAndSymlinkedRepositoriesAreDiscovered`. |
| R2.2 | Unlink a repository without breaking work that uses it | Met (this PR) | `cf1404c`, `e7b632a` (P-05): the save transaction refuses to unlink a repository that a non-terminal execution or an uncompleted delivery uses, and names the issues. `store/sqlite/projects_test.go` `TestUnlinkingARepositoryWaitsForItsUnfinishedExecutions`, `delivery_test.go` `TestUnlinkingARepositoryWaitsForItsUnfinishedDelivery`, `service/project/save_test.go` `TestSaveKeepsARepositoryLinkedWhileAnExecutionUsesIt`. Unlinking a repository that an issue's scope names leaves the issue editable: only newly chosen repositories are checked, and start reports the stale one (`store/sqlite/issues_test.go` `TestUnlinkingAScopedRepositoryLeavesTheIssueEditable`). |
| R2.3 | Rescan a linked folder | Met (this PR) | `386e351`: a complete rescan adds new repositories and names linked ones it no longer finds; they stay linked until the Owner unlinks them (R2.2 applies). A truncated rescan reports nothing as gone. |
| R2.4 | A folder chosen inside a repository, and a non-Git folder | Met (this PR) | `386e351`: the scan names the enclosing repository and links it after a yes; a plain folder is offered Git initialization (R2.5). |
| R2.5 | Git initialization only with approval | Met (this PR) | `386e351`: `workspace.Initialize` runs `git init` only; `workspace.CommitInitial` records the non-ignored files in a first commit. The desktop asks before each step and says what the commit will hold; nothing is pushed. `external/workspace/init_test.go`. Round 3 (QA-017, `701cd09`): files that look like secrets (`.env`, private keys, `.npmrc`, `credentials.json` and the like) are listed in `.git/info/exclude`, kept on disk, left out of the first commit and named in the confirmation; `TestInitializeLeavesSecretLookingFilesOutOfTheFirstCommit`, `tests/qa` `TestQA017FirstCommitDoesNotSilentlyRecordSecrets`. A found repository with no commit yet (its first commit failed, or Git was initialized outside Antra) is named by the scan and offered the first commit again (`FirstCommitPending`; `init_test.go`, `project_discovery_test.go` `TestScanNamesARepositoryThatStillNeedsItsFirstCommit`, `folder-link.test.mjs`). |
| R2.6 | `~/` and symlinked paths stored as the resolved root | Met | P-03 `bada21d4`, `service/project/save_test.go` `TestSaveStoresTheResolvedRepositoryRoot`. Rows linked before that fix keep their old path (QA-04, P2). |

## 3. Execution

| ID | Requirement | Status | Evidence / plan |
|---|---|---|---|
| R3.1 | Issue-level repository scope | Met (this PR) | An issue may name some of its project's linked repositories (`issues.scope`, migration `059_issue_scope.sql`; empty = all). The store refuses a repository the project does not link (`store/sqlite/issues.go` `requireScope`), the execution works only in the chosen ones (`workflow/start.go` `scoped`), and a retry refuses a changed scope once worktrees exist. A repository that was unlinked after it was chosen fails the start with `IssueScopeInvalid` and an actionable message. Tests: `store/sqlite/issues_test.go` `TestIssueScopeStaysOnRepositoriesItsProjectLinks`, `service/work/issues_test.go`, `workflow/start_test.go`, `tests/execution/issue_scope_test.go`. UI: Repositories checkboxes in Properties; CLI: `antra issue create --repository`. |
| R3.2 | Base and target branch per issue | Met (this PR) | An issue may name a base branch (isolated workspace only). Each worktree starts from that branch, looked up locally and then as `origin/<branch>` (`external/workspace/workspace.go` `startCommit`); the canonical checkout is not switched. A repository without it fails with `IssueBaseBranchMissing` ("fetch it or choose another base branch") and a retry works once it exists. Delivery targets the base branch instead of the checked-out branch (`service/delivery/plan.go`). Agents see the branch in their repository list. Tests: `workspace_test.go` `TestCreateStartsFromTheIssueBaseBranch`, `delivery/plan_test.go`, `tests/execution/issue_scope_test.go`. Round 3 (QA-003, `54989aa`): with no base branch, a pull request or remote push is blocked when the branch it would target does not contain the commit the issue started from, with a message to switch back or deliver as local commits or patches (`workspace.Contains`; `plan_test.go` `TestAPullRequestIsBlockedWhenTheCheckoutLeftTheIssueBase`, `publish_test.go`). The worktree now also records the branch it started from (`Checkout.StartBranch`, stored as `start_branch` on the execution's repository), and with no base branch delivery targets that branch instead of whatever the canonical checkout has checked out later. A checkout that was detached at the start records none and falls back to the current branch, still guarded by the block above. Tests: `workspace_test.go` `TestCreateStartsFromTheIssueBaseBranch` (start branch, detached case), `plan_test.go` `TestAPullRequestTargetsTheBranchTheIssueStartedFrom`, `tests/execution/issue_start_branch_test.go`, and QA's `TestQA003DeliveryTargetMatchesTheIssueBase`, now untagged. |
| R3.3 | Worktree isolation | Met | One worktree per issue and repository under `<repo>/.worktrees/`, ignored by Git (`external/workspace/workspace.go` `Create`); `tests/execution/shared_worktree_test.go`, `review_independence_test.go`. |
| R3.4 | Concurrency | Met | `tests/execution/issue_control_storm_test.go` `TestConcurrentControlsLaunchOneTurn`, `tests/stress/contention_test.go`, repeated Start runs once (`fresh_test.go` `TestRepeatedStartRequestRunsOnce`). Real parallel native runs UNVERIFIED-needs-mac. |
| R3.5 | Retry and resume | Met | `workflow/start.go` `retryLocked`/`retryError` (3 attempts, refuses a changed scope); `tests/execution/retry_rounds_test.go`, `fresh_test.go`, `turn_continuation_test.go`. Real native resume UNVERIFIED-needs-mac. |
| R3.6 | Recovery after a crash or shutdown | Met | `workflow/recovery.go`; `tests/recovery/crash_test.go` `TestAbruptTerminationRecovery`, `recovery_test.go` `TestRestoreInterruptsAnInFlightExecutionAndRetainsWorkspaceReferences`. Process watcher after a real crash UNVERIFIED-needs-mac (macOS-only process table). |

## 4. Runtime and environment

| ID | Requirement | Status | Evidence / plan |
|---|---|---|---|
| R4.1 | Preflight before dispatch | Met | `service/execution/runtime/environment/check.go` (tools named by manifests, Go and Node versions, writable worktree and temp); `tests/execution/preflight_test.go`, `preflight_probe_test.go`. Round 3: npm's Node version forms (`>= 18`, `18 - 24`, `*`, `<=24`, `~24`, `lts/*`, `node` and others) are accepted (QA-002/QA-016, `e7cde18`, `check_test.go` `TestNodeRequirements`); a sub-project's missing tool is a warning when the repository has its own root manifest (QA-001, `TestNestedSubProjectsOnlyWarnWhenTheRootHasAManifest`); preflight warns when a step needs the network (remote Buf plugins, Go modules missing from the cache; QA-008, `979e3b2`, `environment/network_test.go`); and uncommitted changes in the canonical checkout that the worktree does not include are named in the Execution Log (QA-007, `5547969`). |
| R4.2 | Toolchain found when the app starts from Finder | Met | A-02/P-04 (`agent.ResolvedPATH`), `TestReviewerToolchainShadowedByLoginShellFailsBeforeDispatch`. |
| R4.3 | Network access for executions | Owner decision | Claude runs sandboxed with unsandboxed commands off; Codex runs `workspace-write` (network off). Nothing opens the network today, and this pass will not open it globally. Preflight now warns before dispatch when a step will need it (QA-008, R4.1). See D-1. |
| R4.4 | Private dependencies | Met for installed npm trees; network fetch is an Owner decision | Go builds use the Owner's module cache (`GOPROXY=off` probes). A fresh isolated worktree now gets the canonical checkout's `node_modules` wherever both pin the same `package-lock.json`/`npm-shrinkwrap.json`, by copy-on-write clone only (`cp -c` on APFS, `--reflink=always` on Linux), with no network or credentials; elsewhere nothing is copied and preflight still advises `npm ci` (`external/workspace/seed.go`, `seed_test.go`; `tests/execution/seeded_dependencies_test.go`). The real clone runs in the macOS CI job "Dependency seeding on APFS"; Linux CI runners cannot clone, so they check the selection logic and skip the clone. Fetching private packages from inside a run is D-1. |
| R4.5 | Remote code generation (generators that download plugins or schemas) | Owner decision | Same constraint as R4.3: such a step fails inside the sandbox today. See D-1. |
| R4.6 | Permission approval | Met (Chat) / Owner decision | Chat: approval registry and Permission card (#216, master). Issue executions run non-interactively under the sandbox and never auto-approve. Whether Chat shows the adapter's "Always allow" is D-3. Real cards UNVERIFIED-needs-mac. |
| R4.7 | Cross-repository integration (one issue across several repositories) | Met (this PR) for Go; other ecosystems UNVERIFIED | Every repository in the issue's scope gets a worktree, passed to the harness with `--add-dir` (`external/agent/claude.go`, `codex.go`) and listed in the prompt; `tests/execution/lifecycle_test.go` and `issue_delivery_test.go` carry two repositories through implement, review, accept and delivery. Builds: when two or more of the worktrees hold Go modules, each turn gets a `go.work` joining them (in the turn's cache directory, the one place outside the worktrees the sandbox lets Go write) through `GOWORK`, and the prompt says so. Without it, a relative `replace ../lib` breaks inside `<repo>/.worktrees/`, and a versioned dependency builds against the module cache instead of the issue's changes (`external/workspace/gowork.go`; `gowork_test.go` `TestGoWorkBuildsOneWorktreeAgainstAnother` runs the real `go` build both ways; `tests/execution/workspace_go_test.go`). A repository with its own `go.work`, or two modules with one path, gets none. Round 3 (QA-009, `7b901fc`): each issue worktree sits in its own folder under `.worktrees/` named like the repository, with links named like each sibling repository to that sibling's issue worktree, so a relative path such as `../lib` (npm `file:`, Go `replace`, scripts) resolves to the issue's change in every ecosystem (`workspace.LinkSiblings`; `workspace_test.go` `TestSiblingLinksReachEachIssueWorktreeAndGoWithIt`, `tests/execution/workspace_siblings_test.go`, `tests/qa` `TestQA009...`). All native sessions share one Go build cache under the temporary directory instead of a new empty cache per session (QA-015, `65b7050`, `tests/execution/workspace_gocache_test.go`). |

## 5. CLI, errors, observability, context

| ID | Requirement | Status | Evidence / plan |
|---|---|---|---|
| R5.1 | CLI consistency | Partial | `tests/cli/issue_cli_test.go`, `antra issue assign --reviewer` (`983990bc`). The CLI is available in Direct Chat only, not inside issue executions (C-05, accepted for M1 pending Owner). `antra issue create` takes `--repository` (repeatable, by name or id) and `--base-branch` (`handler/cli/create.go`, `create_test.go`); `antra issue update` takes the same plus `--all-repositories` (`update.go`, `update_test.go` `TestUpdateChangesAnIssuesRepositoryScope`). Round 3 (QA-012, `8fc5967`): a wrong status, priority or a missing title is reported before a missing connection to Antra (`root_test.go` `TestArgumentMistakesAreReportedBeforeTheMissingConnection`), and the app binary with `--help` prints the CLI usage instead of opening the desktop. |
| R5.2 | Actionable errors | Met, extended | Public reasons in `internal/pkg/erp/errors.go` each say what to do; this PR adds `RepositoryInUse` (names the issues) and actionable Git init and scan messages. |
| R5.3 | Observability | Met, extended | DuckDB traces (`tests/execution/*trace*_test.go`), `antra.log` (D-03). This PR puts the end of a failed harness's error output into the turn's evidence file, redacted, so "see local evidence" leads to the cause when the harness failed before writing an event (`tests/execution/native_stderr_evidence_test.go`, `external/agent/claude_test.go` `TestAFailedClaudeTurnKeepsItsErrorOutput`). Native token counts UNVERIFIED-needs-mac. |
| R5.4 | Context and token efficiency | Met (bytes) | Antra's own prompt bytes measured before/after (`context-efficiency-audit.md`): first turn about 101 tokens of Antra text. Real token, cache and cost numbers UNVERIFIED-needs-mac. |

## 6. Data preservation

| ID | Requirement | Status | Evidence |
|---|---|---|---|
| R6.1 | User data and workspaces are not destroyed | Met, extended | Worktrees are kept on fresh start (`kept-worktree` notice), backup before migration (`store/sqlite/upgrade_test.go`), newer-schema refusal; this PR keeps a repository linked while work uses it (R2.2) and never commits or pushes during Git init without a yes. Round 3: a pre-057 database the upgrade refuses is still set aside unchanged, and the Owner is now told once in a native notice where it is, and the environment health lists it (QA-011, `bc71cc9`, `cmd/legacy_test.go`, `store/sqlite/upgrade_test.go`). After a Local commits or Export patches delivery completes, an issue worktree whose files match the delivered snapshot is removed (the change stays in Git); one with anything else is kept with a notice (QA-018, `e8fdab5`, `workspace_test.go` `TestRetireRemovesOnlyAWorktreeThatMatchesTheReviewedSnapshot`, `tests/qa` `TestQA018...`). |
| R6.2 | Execution history kept | Met | Forward-only migrations; `IssueRecordUnreadable` sets an unreadable record aside without changing it; `tests/execution/run_history_mutation_test.go`. |
| R6.3 | Partial implementation kept | Met | Turn limits stop the turn and keep the work (`TurnTimeReached` and siblings); `tests/execution/turn_limits_test.go`, `stop_cause_test.go`. |

## Audit findings from #215, checked against this branch

The engineering audit in #215 (`docs/research/2026-12-cycle-2/audit/findings.csv`, written against `master` before the hardening work) was rechecked here. Severity is the audit's.

| ID | Sev. | Finding | Status on this branch |
|---|---|---|---|
| A-01 | High | A database from before migration 057 is reset, with only a backup and report beside it | Accepted by the Owner before release (`store/sqlite/upgrade.go` `legacyResetVersion`); backup and report kept. Release notes must say it (release checklist). |
| A-02 | High | `gh` not found when the app starts from Finder | Met: `remote/github.go` resolves `gh` through `agent.LookPath` and the resolved login `PATH` (R4.2). Finder launch UNVERIFIED-needs-mac. |
| A-03 | High | DMG unsigned, generic bundle identifier, tag runs no Go tests | Partly met on `master`: signing and notarization jobs, `io.github.anvh2.antra`, CI runs on pushes to `master`; this PR fixes the DMG size. A signed DMG needs D-2. |
| A-04 | Medium | Quadratic step in migration 054 slows a legacy upgrade | Open, P2: affects only pre-057 databases, whose rows 057 discards. |
| A-05 | Medium | Startup and native failures invisible | Met, extended: `antra.log` under the data directory (`cmd/application_test.go` `TestTheLogFileIsPrivateAndCapped`); this PR keeps a failed harness's stderr in the turn evidence (R5.3). |
| A-06 | Medium | HARD budget refuses Codex without saying so | Met: the Settings suggestion says Stop refuses Codex turns (`frontend/src/services/readiness.ts`). Per-harness enforcement is a product decision. |
| A-07 | Medium | Knowledge digests not checked at import | Met: declared digests are checked when a pack is connected (`service/knowledge/manifest.go` `LoadLocal`). |
| A-08 | Medium | `master` not checked after merge | Met: `ci.yml` runs on `push` to `master`. Stress and UI suites still run by hand. |
| A-09 | Medium | Actions pinned by mutable tags; stale DuckDB workflow | Met in this PR: every third-party action is pinned to the commit its tag named on 2026-12-18 (tag kept as a comment); `duckdb-integration.yml` gets `permissions: contents: read` and loses the stale branch trigger. `wails.json` still says `npm install`; CI installs with `npm ci` first. |
| A-10 | Medium | Turns inherit the user's MCP servers, hooks and `SSH_AUTH_SOCK` | Owner decision (D-5 below); kept as is because native harness behaviour is preserved by rule. |
| A-11 | Low | A descendant that escapes tracking keeps the lease | Open, P2; orphan watcher mitigates on macOS. |
| A-12 | Low | Generated querysets and two SQLite engines | Out of M1 scope. |
| A-13 | Low | Product name inconsistent | Met for the window title and pull request text (`cmd/application.go`, `delivery/engine.go`); the data directory keeps its name on purpose. |
| A-14 | Low | 20 process-table tests fail on Linux | Met in this PR: they skip with "needs the macOS process table" off macOS and still run on macOS CI, so Linux contributors and QA start green. |
| A-15 | Low | Two UI paradigms, `innerHTML` pages | Out of M1 scope. |
| A-16 | Low | Two weak test assertions | Open, P2. |
| A-17 | Medium | Acceptance screen hides tests and scope in collapsed groups | Open, P2 (product: not a release blocker). |
| A-18 | Info | Instructions visible in `argv` | No action; no secrets in instructions. |
| A-19 | Info | No quarantine mechanism | No action; recovery is interrupt and orphan termination (R3.6). |
| A-20 | Medium | First-run checklist omits knowledge | Met: the Overview checklist has a knowledge step (`frontend/src/pages/overview.ts`). |

## QA round 2 findings (PR #220), developer response

| QA ID | Severity (QA) | Response | Commit | Test evidence |
| --- | --- | --- | --- | --- |
| QA-001 | P2 | Fixed | `e7cde18` | `environment/check_test.go` `TestNestedSubProjectsOnlyWarnWhenTheRootHasAManifest`; `tests/qa` QA-001 reproducer untagged |
| QA-002, QA-016 | P1 | Fixed | `e7cde18` | `TestNodeRequirements`; QA-002 and QA-016 reproducers untagged |
| QA-003 | P2 | Delivery targets the recorded start branch; blocked when the target lacks the base | `54989aa`, `67a6c76` | `plan_test.go`, `publish_test.go`, `workspace_test.go`, `issue_start_branch_test.go`; reproducer untagged and passing |
| QA-005 | P3 | Fixed | `9bb4886` | `project_discovery_test.go`; reproducer untagged |
| QA-007 | P2 | Fixed | `5547969` | `TestUncommittedListsTrackedChangesOnly`; reproducer untagged |
| QA-008 | P1 | Warnings only; opening the network is D-1 | `979e3b2` | `environment/network_test.go`; reproducer untagged |
| QA-009 | P1 | Fixed | `7b901fc` | `workspace_test.go`, `tests/execution/workspace_siblings_test.go`; reproducer untagged |
| QA-011 | P2 | Fixed | `bc71cc9` | `cmd/legacy_test.go`, `upgrade_test.go` |
| QA-012 | P3 | Fixed | `8fc5967`, `f4df5aa` | `cli/root_test.go`, `cmd/cli_test.go`, `frontend/tests/ask-fields.test.mjs` (in-page form replaces `window.prompt`; the macOS WebView itself UNVERIFIED-needs-mac) |
| QA-014 | P2 | Root cause fixed: the orphan watcher, started from the same executable, held the bundle | `5465fb8` | Exact-head `package` job only (no local macOS) |
| QA-015 | P2 | Fixed | `65b7050` | `tests/execution/workspace_gocache_test.go`, `agent_test.go` |
| QA-017 | P2 | Fixed: secrets left out and named; a repository without a commit is offered the first commit again | `701cd09`, `17083c0` | `init_test.go`, `project_discovery_test.go`, `folder-link.test.mjs`; reproducer untagged |
| QA-018 | P1 | Option 1 (remove after delivery) fixed; option 2 (worktrees outside the repository) is the Owner's | `e8fdab5` | `workspace_test.go`, `tests/execution/worktree_retire_test.go`; reproducer untagged |

## QA round 4 findings and Owner additions (PR #220), developer response

Round 4 was audited by QA at `ce58240`. The fixes below were merged with `hardening/m1-alpha3` after the Owner merged PR #224 (`3ef7361`); nothing was rebased, so each SHA is on the branch as listed. Native acceptance on macOS is UNVERIFIED-needs-mac for every row.

| ID | Severity | Response | Commit | Test evidence |
| --- | --- | --- | --- | --- |
| QA-019 | P2 | Fixed: no issue `go.work` is written when a joined module vendors its dependencies or `GOFLAGS` sets `-mod`; the sibling links still repair relative `replace` paths | `2608990` | `workspace/gowork_test.go`; `tests/qa` `TestQA019IssueGoWorkKeepsVendoredModulesBuilding` untagged and passing |
| QA-009 (rest) | P1 | Fixed: each sibling folder that a relative `go.mod` `replace` or a `package.json` `file:`/`link:` dependency points at is linked beside the worktree to its canonical checkout (agents read it; the sandbox keeps writes in their worktrees), or to its issue worktree when the sibling is in scope too | `b49068c` | `workspace/siblings_test.go`; `TestQA009SiblingReferenceBuildsWhenOnlyOneRepositoryIsInScope` untagged and passing |
| QA-018 (rest) | P1 | Fixed within M1 scope: the Execution Log names Jest or Vitest and the setting that keeps `.worktrees/` out, unless the repository's config already names it; moving worktrees stays D-6 | `f76143c` | `workspace/testrunners_test.go`, `tests/execution/issue_worktree_tests_note_test.go` |
| QA-017 (P3) | P3 | Fixed: a plain `.npmrc` without credentials is kept; generated folders stay out of the first commit; a failed first commit no longer stops the rest of a folder link | `e4709ba`, `98173ad` | `workspace/init_test.go`, `frontend/tests/folder-link.test.mjs` |
| P3 temp files | P3 | Fixed: per-session `go.work` folders unused for a week are removed at start | `185d29f` | `tests/execution/workspace_gocache_test.go` |
| QA-005 | P3 | Passing at this head | n/a | `TestQA005NestedAndSymlinkedRepositoriesAreDiscovered` untagged and passing |
| Owner: chat timeout | P1 | Chat limit 20 to 60 minutes, `AE_CHAT_TIMEOUT` sets 1 minute to 4 hours; `AE_CHAT_SILENCE` (default 10 minutes) stops a silent turn and pauses while a permission or decision waits; the error tells apart the time limit, the limit reached while waiting for approval, silence, an unanswered request and Antra closing, and says when the next message resumes the same session | `4372253` | `config/config_test.go`, `chat/watchdog_test.go`, `chat/service_test.go` |
| Owner: Session monitor | P2 | Partly fixed here: the running session ID and only reported figures; the rest moved to the telemetry task (`antra-lab/telemetry/HANDOFF-from-m1.md`) | `b808d8e` | `frontend/tests/session-monitor.test.mjs`, `chat/service_test.go` |
| Owner: Direct Chat Tracer (comment 7845823687) | P1 | Fixed: direct conversations appear in the Tracer with origin `CHAT`, projected read-only from stored messages and usage; no issue record or DuckDB row is created; tool labels and errors are redacted; prompts, reply text and reasoning are not copied; a trace resolves only in its own project, agent and conversation; the Session monitor has View trace | `c51b9d0`, `c12ccc6` | `chat/trace_test.go`, `sqlite/messages_test.go` `TestChatTraceRowsListDirectConversationsWithTheirRecordedUsageOnly`, `tests/chat/trace_test.go`, `frontend/tests/chat-trace-ref.test.mjs`, `frontend/tests/trace-source-chat.test.mjs` |
| PR #224 follow-up | P2 | The macOS tests job failed on `3ef7361`: `TestChatLaunchMatchesWorkingForTheRole` still expected the bare `NATIVE` fingerprint. The test now compares with the resolver's default and checks `STRICT/1`; the launch code is unchanged | `91e42d1` | `tests/mockisolation` with `-tags agentmock` |

Not done in this round: per-execution network approval (D-1), folder discovery (P3), macOS packaging, migration safety and release documentation.

## Owner decisions raised by this matrix

- **D-1 Network and private dependencies.** Options: (a) keep runs offline and rely on dependency seeding (R4.4) and the Owner's caches; (b) a per-project, off-by-default allowlist of registry hosts passed to Claude's sandbox; Codex cannot scope hosts, so it would get network only when the Owner turns it on for that project. Recommendation: (a) now, (b) only if a real project needs it.
- **D-2 Signing.** Add the `macos-signing` secrets and restrict that GitHub environment to `master` and release tags.
- **D-3 Chat "Always allow".** #216 shows every option the adapter offers, including "Always allow"; #218 offered only Allow once / Reject. Keep #216's behaviour, or hide standing grants.
- **D-4** Release name (suggested `v0.1.0-alpha.4`), chat knowledge on demand vs inline, and accepting C-02/C-05 for M1 (from the PR description).
- **D-5 Isolation from the user's own Claude setup (A-10).** Agent turns load the user's MCP servers, hooks and plugins, and see `SSH_AUTH_SOCK`. Options: keep (native parity), show what loads before the first unattended run, or offer an opt-in isolated profile. Recommendation: show it first; isolate only on request.
- **D-6 Worktree location (QA-018 option 2).** Worktrees still live in `<repo>/.worktrees/` while an issue is open, so Jest or Vitest run from the canonical checkout can collect them until delivery. Moving them outside the repository (for example under the app's data folder) would end that, at the cost of tools that look for the repository's own config by walking up. Recommendation: keep for M1, decide before M2.
