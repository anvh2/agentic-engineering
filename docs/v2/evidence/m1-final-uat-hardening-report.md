# Antra M1 hardening: independent UAT and QA report

- Role: Independent Staff QA/QC
- Pull request: #220, branch `hardening/m1-alpha3`
- Exact head verified: `b2621f33` ("Give the folder Git test its own identity", 2026-12-18 14:30 UTC). QA reproducers and regressions were rerun on it; exact-head CI is all green, including `package`.
- Earlier rounds: `13366aa` (repository scope, base branch) and `be0315b` (DMG sizing). `b2621f3` differs from `be0315b` only in `internal/handler/desktop/project_discovery_test.go`.
- First pass: `6943ccf257f0a570688afe3a57cabc97eb112aba` (the overnight handover head).
- Environment: Linux cloud machine, Go and Node toolchains, AgentMock fixtures (`app/tests/helpers/execfixture`). No macOS, no Antra.app, no Claude or Codex credentials, no inference budget.
- Mission: the Owner's "GLOBAL MISSION: ANTRA M1 HARDENING" (2026-12-18), scope items 1 to 6 and QA items 1 to 9.

## 1. Verdict

**NO-GO** at `b2621f3`. Close to CONDITIONAL GO: exact-head CI is now green, and what remains is four P1 product findings and one Owner decision.

The Developer's round since `6943ccf2` fixed real problems, and QA verified three of them with its own tests: issue-level repository scope, a broken checkout no longer hiding a folder's repositories, and the unlink guard. Consolidation of #217, #211 and #218 is done.

Since the first pass, QA-013 (CI red on a Git identity) is fixed and verified, and the package job produced a verified DMG again at `b2621f3` (QA-014, watch for flakiness).

Two things keep it at NO-GO:

1. Four P1 findings are open with failing reproducers: valid Node constraints fail preflight (QA-002, and QA-016 found later), sibling-repository references break inside issue worktrees (QA-009), and issue worktrees inside the repository leak into the Owner's own Jest or Vitest runs and are never removed (QA-018).
2. Network access and private dependencies inside runs (QA-008) wait on Owner decision D-1.

Native acceptance is UNVERIFIED.

## 2. Exact-head evidence

| Check | `6943ccf2` | `13366aa` / `be0315b` / `b2621f3` |
|---|---|---|
| GitHub CI | All success | `13366aa`: cancelled by the next push; `package` failed ("No space left on device"). `be0315b`: Go race shard 4/6 failed (QA-013), `package` failed ("Resource busy"). `b2621f3`: **all 16 check runs success**, including `macOS tests` and `package` (DMG created, `hdiutil verify` passed, artifact `antra-macos-arm64` uploaded, run 50316068955). |
| Frontend `npm ci && npm run build` | exit 0 | exit 0 |
| `go vet ./...` | exit 0 | exit 0 (with the QA tests added) |
| `go test -race ./...` on Linux | Only the 20 known Linux-only failures (8 acpclient, 12 agent). `internal/store/sqlite` and `tests/execution` hit the 10-minute default timeout under load; SQLite passed on rerun with the CI's 25-minute limit (697 s). | Touched packages run: `handler/desktop` passes at `b2621f3` with `HOME` set to an empty directory and `GIT_CONFIG_NOSYSTEM=1` (fails at `13366aa`, QA-013); `external/workspace`, `store/sqlite`, `tools` pass; the Developer's new `tests/execution` scope and base-branch tests pass. Full suite not rerun because the head kept moving. |
| QA regression tests (`app/tests/qa`, untagged) | 4 pass | `b2621f3`: 7 pass (the 3 verified fixes were promoted from reproducers: QA-001 scope, QA-004, QA-006) |
| QA reproducers (tag `qarepro`) | 9 fail | `b2621f3`: 10 fail (QA-001 sub-project, QA-002, QA-003, QA-005, QA-007, QA-008, QA-009, and the later QA-016, QA-017, QA-018) |

Earlier CI failures reported to QA, checked in the job logs:

| Head | Failure | State at `b2621f3` |
|---|---|---|
| `e67c896` | `TestProductionDependencyBoundaries`: `project_discovery.go` imported `external/workspace` across a layer boundary | Fixed; `./tools` passes at `13366aa` |
| `e67c896` | `TestRunningExecutionKeepsItsScopeWhenTheDirectorSwitches`: the new unlink guard refused the test's unlink | Fixed; passes at `13366aa` |
| `e25aa15`, `be0315b` | `TestFolderGitInitializesAndCommitsThroughTheWorkspace`: no Git identity on the runner | Fixed in `b2621f3`; verified locally and in CI (QA-013) |
| `13366aa`, `be0315b` | DMG "No space left on device", then "Resource busy" after "Launch smoke passed" (job 155201725528) | Passed at `b2621f3` (job 155210916715) with the same packaging code as `be0315b`, so the "Resource busy" failure may be intermittent (QA-014) |

## 3. Findings

Severity: P0 data loss or security breach; P1 blocks real use, breaks a mission scope item, or blocks the exact-head CI gate; P2 wrong or confusing behaviour with a workaround; P3 polish.

Reproduce any `qarepro` finding from `app/`:

```
go test -tags qarepro -count=1 -v -run '<TestName>' ./tests/qa/
```

A fix makes the test pass; the fix then removes the `qarepro` tag so the test becomes a regression.

| ID | Sev | State at `b2621f3` | Summary |
|---|---|---|---|
| QA-001 | P2 (was P1) | Partly fixed | Scope fixed (verified). A sub-project inside a scoped repository still fails preflight hard. |
| QA-002 | P1 | Open | Valid Node constraints fail preflight |
| QA-003 | P2 (was P1) | Narrowed | Without an explicit base branch, delivery still targets whatever is checked out at delivery time |
| QA-004 | P2 | Fixed, verified | One broken checkout hid every repository |
| QA-005 | P3 | Open | Nested and symlinked repositories not discovered |
| QA-006 | P1 | Fixed, verified | Unlink stranded reviewed work |
| QA-007 | P2 | Open | Uncommitted canonical changes left out without notice |
| QA-008 | P1 | Owner decision D-1 | No warning or approval path for network, private modules, remote Buf plugins |
| QA-009 | P1 | Open | Sibling-repository references break inside issue worktrees |
| QA-010 | P2 (was P1) | Mostly done | Only the #214/#215 docs consolidation remains |
| QA-011 | P2 | Open | Pre-057 database set aside with no in-app notice |
| QA-012 | P3 | Open | CLI and binary polish |
| QA-013 | P1 | Fixed, verified | Exact-head CI red: Git-init test depended on a global Git identity |
| QA-014 | P2 (was P1) | Passed once, watch | Package job produced no DMG from #217 to `be0315b`; passed at `b2621f3` |
| QA-015 | P2 | Open, new, by code reading | Each native session gets an empty Go build cache that is never removed |
| QA-016 | P1 | Open, new | More valid Node constraints fail preflight: partial upper bounds (`<=24`, `>=18 <=24`, `<=24.x`) and `~24` |
| QA-017 | P2 | Open, new | First commit of a newly initialized folder records `.env` and private keys without naming them; a failed first commit cannot be retried in the app |
| QA-018 | P1 (JS/TS repositories) | Open, new, may need the Owner | Issue worktrees stay in `<repository>/.worktrees` forever; Jest and Vitest in the Owner's checkout run them |

### QA-001 (P2) Sub-projects still fail preflight hard

- Fixed part (verified): an issue scoped to one repository (R3.1) no longer fails because another linked repository lacks its tool. `TestQA001UnrelatedRepositoryDoesNotBlockTheIssue` now scopes the issue and passes at `13366aa`; at `6943ccf2` no scope existed and the unscoped run failed.
- Open part: `environment.Check` still hard-fails on any manifest up to depth 3 (`warnings.go: maxManifestDepth = 3`) inside a scoped repository, such as `examples/rust-sdk/Cargo.toml` in a Go repository.
- Reproduction: `TestQA001SubProjectWithMissingToolIsAWarning`.
- Expected: a warning. Actual: `PREFLIGHT_TOOL_MISSING: cargo is required by examples/rust-sdk/Cargo.toml`. Workaround: install the tool.

### QA-002 (P1) Valid Node version constraints fail preflight

- Root cause: `environment/check.go:checkNodeEngine` parses a subset of semver ranges.
- Reproduction: `TestQA002ValidNodeConstraintsAreAccepted` with Node v22.14.0.
- Actual at `13366aa`: rejected for `engines.node` `">= 18"`, `"18 - 24"`, `"*"`, and `.nvmrc` `lts/*`, `lts/jod`, `node`, each with `PREFLIGHT_NODE_VERSION ... does not satisfy`. `.nvmrc lts/*` and `node` are common, so such a project cannot start an issue.

### QA-003 (P2) Delivery target drifts when no base branch is chosen

- Fixed part: with an explicit base branch (R3.2), the worktree starts from it and delivery targets it (`delivery/plan.go` uses `handoff.BaseBranch`). The Developer's tests pass locally.
- Open part: with no base branch, the worktree starts from the checkout's HEAD at start, and delivery falls back to `workspace.TargetBranch`, the branch checked out at delivery time. Nothing records the start branch or checks ancestry.
- Reproduction: `TestQA003DeliveryTargetMatchesTheIssueBase` (start on `feature/payments`, switch the checkout to `main`): target `main`, which does not contain the base.
- Expected: record the start branch as the default base, or block delivery when the target does not contain the base. Workaround: set a base branch on the issue.

### QA-004 (P2) Fixed and verified

`TestQA004OneBrokenCheckoutDoesNotHideTheOthers` passes at `13366aa` (commit `386e351`).

### QA-005 (P3) Nested and symlinked repositories are not discovered

`TestQA005NestedAndSymlinkedRepositoriesAreDiscovered` still fails: only `platform` is found, not `platform/services/billing` or the symlinked `shared`.

### QA-006 (P1) Fixed and verified

`TestQA006UnlinkKeepsReviewedWorkDeliverable` passes at `13366aa`: the unlink is refused with "the repository is still used by an unfinished execution, so it stays linked; accept or cancel that issue's execution, or finish its delivery, then unlink the repository: issues FIX-1" (commits `cf1404c`, `e7b632a`).

### QA-007 (P2) Uncommitted canonical changes are left out silently

`TestQA007UncommittedCanonicalChangesAreReported` still fails: the Execution Log does not say that uncommitted edits in the canonical checkout are not in the issue worktree.

### QA-008 (P1, Owner decision D-1) Network-dependent steps

- Codex runs with `--sandbox workspace-write` and Claude with sandbox settings and no network allowlist; issue executions are non-interactive, so a network need has no approval path, and preflight does not warn.
- Reproduction: `TestQA008NetworkDependentChecksAreReportedBeforeDispatch` (private Go module, remote Buf plugins): no warning.
- The Developer's matrix lists options (offline plus dependency seeding now; a per-project allowlist later). QA agrees with not opening the network globally. Independent of D-1, a preflight warning naming the private module or the remote plugin would turn a mid-run failure into an early, actionable one.

### QA-009 (P1) Cross-repository relative references break inside issue worktrees

- Root cause: worktrees live at `<repo>/.worktrees/ae-*`, so `replace example.com/lib => ../lib` resolves to `<repo>/.worktrees/lib`.
- Reproduction: `TestQA009SiblingRepositoryReferencesResolveInsideTheIssue`: builds in the canonical checkout, fails in the issue worktree with "replacement directory ../lib does not exist".
- The traceability row R4.7 says build integration is UNVERIFIED and needs a Mac. It does not need a Mac: this test shows the failure on Linux with AgentMock. R4.7 should read Partial with this finding.

### QA-010 (P2) Consolidation

Done: #217 merged (`578c3b0`), #211 onboarding ported (`99611a0`), #218 superseded by #216, rescan and Git init with approval (`386e351`), issue scope and base branch (`e25aa15`, `13366aa`). Open: the separate #214/#215 docs pass.

### QA-011 (P2) Pre-057 databases are set aside without telling the Owner

`sqlite/migrate.go` (`legacyResetVersion = 57`) sends a legacy database that fails its checks to `upgrade.go:setLegacyAside`, which renames it to `<db>.legacy-v<N>-<time>` and writes a JSON report that nothing in the app reads. Data stays on disk, so not P0. This is A-01 from the Dec 16 audit and is not in the handover's open list or the traceability matrix (R6.1 reads "Met").

### QA-012 (P3) Smaller items

- `antra issue list --status WRONG` reports the missing socket before the invalid flag.
- Running the app binary directly with `--help` starts the desktop app.
- `window.prompt` fields still do nothing on macOS (already in the handover).

### QA-013 (P1, fixed) Exact-head CI red: the Git-init test needed a global Git identity

- Fixed in `b2621f3`: the test now sets its own identity. Verified locally with an empty `HOME` and `GIT_CONFIG_NOSYSTEM=1`, and by green `Go race` shards and `macOS tests` in exact-head CI.

- Failing test: `internal/handler/desktop/project_discovery_test.go:154` `TestFolderGitInitializesAndCommitsThroughTheWorkspace`, in CI on `e25aa15` and `be0315b` (shard 4/6).
- Local reproduction at `13366aa`: `HOME=$(mktemp -d) GIT_CONFIG_NOSYSTEM=1 go test -count=1 -run TestFolderGitInitializesAndCommitsThroughTheWorkspace ./internal/handler/desktop/`.
- Root cause: the test commits without setting an identity. The product message is actionable ("set user.name and user.email with git config"), which is fine for the Owner's Mac; the test should set its own identity, for example with `GIT_AUTHOR_NAME`, `GIT_AUTHOR_EMAIL`, `GIT_COMMITTER_NAME`, `GIT_COMMITTER_EMAIL` in the test environment.

### QA-014 (P2, was P1) The package job produced no DMG from #217 to `be0315b`

- At `b2621f3` the job passed: DMG created, `hdiutil verify` passed, artifact `antra-macos-arm64` uploaded. `b2621f3` changes only a test file, so the packaging code is the same as at `be0315b`, where it failed with "Resource busy". One green run does not rule out an intermittent race between the launch smoke and `hdiutil create`; watch the next runs, or have the script wait for the smoke-launched app to exit before creating the image.

- `package` passed at `6943ccf2`. Since `578c3b0` (merge of #217, which adds a launch smoke before the DMG step) it fails: "No space left on device" at `e67c896`, `e25aa15`, `13366aa`; "Resource busy" at `be0315b` after the DMG sizing change.
- Likely cause (not confirmed): the smoke-launched app or a helper it spawned still holds the staging bundle when `hdiutil create` runs.
- Impact: PR #220 cannot produce the internal DMG for the demo or for native acceptance.

### QA-015 (P2) Cold, never-removed Go build cache per native session

- Found by code reading; not measured with real models.
- `runtime/runner.go:260` sets `GOCACHE` to a new `$TMPDIR/ae-native-cache/<session>` for each native session (`agent.go:219`). Nothing removes these directories.
- Impact: the first `go build` or `go test` in every session compiles from scratch, which on a large repository costs minutes of turn time and spend; and the directories accumulate, often hundreds of MB to several GB each, until the OS clears `$TMPDIR`.
- Expected: reuse a cache per project or repository (still writable inside the sandbox), and remove session caches when the session ends.

### QA-016 (P1) More valid Node constraints fail preflight

- Reproducer: `TestQA016PartialUpperBoundsAndTildeRanges` (Node v24.5.0 installed). `<=24`, `>=18 <=24`, `<=24.x` and `~24` are refused.
- Root cause: `runtime/environment/check.go:212` compares a partial upper bound as if it were `24.0.0`, and treats `~24` as `~24.0`. Same parser as QA-002, so one fix covers both (sketch in the PR #220 root-cause comment).

### QA-017 (P2) First commit of a new Git folder records secrets without naming them

- Reproducer: `TestQA017FirstCommitDoesNotSilentlyRecordSecrets`. A folder with `.env`, `id_rsa` and no `.gitignore`: the confirmation says "Record the 3 files", and the first commit holds both secrets.
- Root cause: `GitInit` (`handler/desktop/project_discovery.go:46`) carries only a count; `CommitInitial` (`external/workspace/init.go`) runs `git add --all`. The dialog's advice to add a `.gitignore` first can only be followed by declining and committing in a terminal.
- Also: if the first commit fails (for example no Git identity; the message is clear), there is no way to retry in the app. Adding the folder again links a repository with no commit, and the first issue fails with "has no commit to start from".
- Expected: name paths that look like secrets or build output in the confirmation, offer "don't commit", and say at link time when a repository has no commit.

### QA-018 (P1 for JS/TS repositories) Issue worktrees leak into the Owner's own test runs

- Reproducer: `TestQA018DeliveredIssueLeavesNoWorktreeInsideTheRepository`: after a completed `LOCAL_COMMITS` or `EXPORT_PATCHES` delivery, each repository still holds its issue worktree in `.worktrees`. Plain Accept, `KEEP_ISOLATED` and a fresh restart keep theirs too, by design, and nothing in the app removes them.
- Manual repro (`aerl/m1-uat/qa-018-jest-probe.sh`): with a worktree laid out exactly as `workspace.Create` does, `npx jest` and `npx vitest run` in the canonical checkout collect the worktree's test files: 2 suites, 1 failed from the agent's unfinished change, plus a Jest haste warning about the copied `package.json`. Go, `tsc` and pytest skip dot folders.
- `info/exclude` hides `.worktrees/` from Git only (decision recorded in `docs/v2/decisions.md:297`), not from test runners or file watchers.
- Expected: no copy of delivered work stays in the repository folder. Options: remove the worktree when a delivery that preserves the change completes, or create worktrees outside the repository (check against the QA-009 fix).

## 4. Test case matrix

Status: PASS (QA test, verified here), FAIL (reproduced here), COVERED (existing or Developer test, ran green here or in exact-head CI), GAP, OWNER (decision pending), UNVERIFIED (needs a native run).

| ID | Area | Case | Test | `6943ccf2` | `b2621f3` |
|---|---|---|---|---|---|
| T-01 | Preflight | Repository outside the issue's scope | `TestQA001UnrelatedRepositoryDoesNotBlockTheIssue` | FAIL | PASS |
| T-02 | Preflight | Sub-project with a missing tool | `TestQA001SubProjectWithMissingToolIsAWarning` | FAIL | FAIL |
| T-03 | Preflight | Missing Go toolchain is actionable | `TestMissingGoToolchainIsActionable` | PASS | PASS |
| T-04 | Preflight | Common Node constraints | `TestNodeConstraintsPreflightUnderstands` | PASS | PASS |
| T-05 | Preflight | Further valid Node constraints | `TestQA002ValidNodeConstraintsAreAccepted` | FAIL | FAIL |
| T-06 | Preflight | Failed preflight leaves nothing and retries | `TestFailedPreflightDiagnosesLeavesNothingAndRetries` | COVERED | COVERED (CI) |
| T-07 | Network | Private modules and remote Buf plugins reported | `TestQA008NetworkDependentChecksAreReportedBeforeDispatch` | FAIL | FAIL |
| T-08 | Network | Sandbox network denied, Owner approves | none | GAP | OWNER (D-1), native UNVERIFIED |
| T-09 | Approval | Owner approve, reject, timeout in Chat | `acpclient/permission_test.go`, `decision_test.go`, chat service tests | COVERED (macOS CI) | COVERED (macOS CI) |
| T-10 | Workspace | Dirty current checkout refused | `TestFreshStartRefusesADirtyCurrentCheckout` | COVERED | COVERED (CI) |
| T-11 | Workspace | Uncommitted canonical changes reported | `TestQA007UncommittedCanonicalChangesAreReported` | FAIL | FAIL |
| T-12 | Workspace | Two current-checkout issues never share a checkout | `TestTwoCurrentCheckoutIssuesNeverShareTheCheckout` | PASS | PASS |
| T-13 | Workspace | Concurrent starts and executions | `TestConcurrentStartsRunOnce`, `TestE2E11ConcurrentExecutions`, `TestConcurrentRandomizedScenarios` | COVERED | COVERED (CI) |
| T-14 | Branch | Delivery target without an explicit base | `TestQA003DeliveryTargetMatchesTheIssueBase` | FAIL | FAIL (narrowed) |
| T-15 | Branch | Explicit base branch: worktree, delivery, missing branch, retry | `TestIssueScopeWorksOnlyInTheChosenRepositoryFromItsBaseBranch`, `TestIssueBaseBranchMissingFromARepositoryFailsUntilItIsFetched`, `TestRetryRefusesAChangedBaseBranchOnceWorktreesExist` | GAP | COVERED (ran here) |
| T-16 | Discovery | Siblings, skipped dirs, non-Git folder, relative path | `TestDiscoveryFindsSiblingRepositoriesAndSkipsWorktrees` | PASS | PASS |
| T-17 | Discovery | One broken checkout | `TestQA004OneBrokenCheckoutDoesNotHideTheOthers` | FAIL | PASS |
| T-18 | Discovery | Nested and symlinked repositories | `TestQA005NestedAndSymlinkedRepositoriesAreDiscovered` | FAIL | FAIL |
| T-19 | Discovery | Rescan; Git init with approval | Developer tests in `handler/desktop`, `external/workspace/init_test.go` | GAP | COVERED (ran here and in CI) |
| T-20 | Repository | Unlink while work is in review | `TestQA006UnlinkKeepsReviewedWorkDeliverable` | FAIL | PASS |
| T-21 | Recovery | Abrupt termination and restore | `TestAbruptTerminationRecovery`, `TestRestoreInterruptsAnInFlightExecutionAndRetainsWorkspaceReferences` | COVERED | COVERED (CI) |
| T-22 | Retry | Partial work kept; retry resumes and is bounded | `TestStopKeepsPartialWorkAndRetryResumes`, `TestRetryKeepsScopeAndIsBounded` | COVERED | COVERED (CI) |
| T-23 | Cross-repo | Sibling references inside worktrees | `TestQA009SiblingRepositoryReferencesResolveInsideTheIssue` | FAIL | FAIL |
| T-24 | Roles | Developer, Reviewer approve/reject/dispute, escalation | review S1-S6, `review_dispute_test.go` | COVERED | COVERED (CI) |
| T-25 | Delivery | Pull requests, current-checkout policy, isolation required | `TestPullRequests*`, `TestCurrentCheckoutDeliveryPolicy`, `TestDeliveryNeedsIsolatedWorkspaces` | COVERED | COVERED (CI) |
| T-26 | Security | Mock builds refuse every native launch path | `TestEveryLaunchPathRefusesInMockBuilds` | COVERED | COVERED (CI) |
| T-27 | Data | Legacy database set aside, Owner told | none | FAIL by inspection | FAIL by inspection |
| T-28 | CLI | Exit codes and messages | manual run of the built binary | PASS (QA-012 minor) | PASS (usage errors exit 2, app not running exits 3 with JSON under `--json`) |
| T-29 | CI gate | Exact-head CI green | GitHub check runs | PASS | PASS (16 of 16, incl. `package`) |
| T-31 | Preflight | Partial upper bounds and tilde Node ranges | `TestQA016PartialUpperBoundsAndTildeRanges` | not run | FAIL |
| T-32 | Git init | First commit with secrets and no `.gitignore` | `TestQA017FirstCommitDoesNotSilentlyRecordSecrets` | not run | FAIL |
| T-33 | Workspace | Worktree removed after a delivery that preserves the change | `TestQA018DeliveredIssueLeavesNoWorktreeInsideTheRepository` | not run | FAIL |
| T-34 | Workspace | Owner's Jest and Vitest ignore issue worktrees | `qa-018-jest-probe.sh` (manual) | not run | FAIL |
| T-30 | Native | Claude and Codex turns, cards, DMG install, crash cleanup, token counts | none | UNVERIFIED | UNVERIFIED |

"COVERED (CI)" means the test exists, is unchanged in intent, and ran green in exact-head CI at `b2621f3`.

## 5. Traceability against the Developer's matrix

`docs/v2/evidence/m1-hardening-uat-traceability.md` (Developer, 30 rows) was checked row by row against QA evidence. Disagreements:

| Row | Developer status | QA status | Reason |
|---|---|---|---|
| R1.4 docs #214/#215 | Gap | Gap | Agree |
| R3.2 base and target branch | Met (this PR) | Partial | QA-003 when no base branch is chosen |
| R4.1 preflight | Met | Partial | QA-001 sub-projects, QA-002 Node constraints |
| R4.3, R4.5 network, remote codegen | Owner decision | Owner decision | Agree; add a preflight warning regardless (QA-008) |
| R4.7 cross-repository | Met; build integration UNVERIFIED | Partial | QA-009 reproduces the build failure on Linux; no Mac needed |
| R6.1 data not destroyed | Met, extended | Partial | QA-011: legacy database set aside silently |
| CI gate | not a row | PASS at `b2621f3` | QA-013 fixed |

All other rows: QA agrees, and R2.1, R2.2 and R3.1 are independently verified by QA tests.

## 6. Security and integrity notes

- No sandbox bypass, auto-approval or global network opening was found on the issue execution path, including in the new commits.
- Git initialisation runs `git init` and the first commit only after separate yeses, and pushes nothing (code read and Developer tests; not run natively).
- Dependency seeding (`external/workspace/seed.go`) uses copy-on-write clones only and needs no network or credentials; the real clone runs only on macOS CI.
- Leases and concurrency held (T-12, T-13).

## 7. Resource and token notes

No native token counts were measured. The context audit's estimate (first-turn Antra overhead about 101 tokens by bytes/4) was not re-measured and stays an estimate.

## 8. What QA did not do

No production code was changed. QA files are test-only, under `app/tests/qa/`, adapted to the new discovery API at `13366aa`. They and this report are on branch `qa/m1-hardening-uat` (based on `b2621f3`) so they do not collide with the Developer's pushes to `hardening/m1-alpha3`; the Developer can cherry-pick them into PR #220. Nothing was merged, tagged or released.

## 9. Path to CONDITIONAL GO

1. Done at `b2621f3`: exact-head CI is green and the package job produced a DMG (QA-013 fixed; QA-014 to watch).
2. Fix QA-002, QA-016, QA-009 and QA-018, or the Owner accepts QA-009 or QA-018 as known M1 limits in writing.
3. Owner decides D-1 (QA-008); QA recommends the preflight warning either way.
4. QA re-runs this suite and checks CI on the new exact head.
5. Native scenarios on a Mac with Owner-granted budget, or keep them UNVERIFIED in the release notes.

QA-001 (sub-projects), QA-003 (no base branch), QA-005, QA-007, QA-010 docs, QA-011, QA-012, QA-015 and QA-017 can be fixed or accepted as known limits without blocking CONDITIONAL GO.
