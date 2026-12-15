# Native-first milestone audit and stabilization — 2026-12-09

> **Historical** (dated 2026-12-09). Kept as evidence; may not match `master`. Current docs: [map](../../README.md).

Branch `fix/m0.1-usage-reliability` (follow-up to merged PR #147). Author: Claude (independent audit pass, owner unavailable). The owner has not reviewed this report; independent human review is still required.

**Product direction applied:** NATIVE is the core product. LEAN was not touched, benchmarked or tuned. No native inference was run in this pass.

## 1. Heads

| | Commit |
|---|---|
| Initial | `master` `d504a9a` (merge of PR #147). Branch `fix/m0.1-usage-reliability` was `e6b3d53`, tree-identical to `master`; the local branch was fast-forwarded from `5b43384` |
| Final code HEAD (tested) | `ccddfb2` |
| Final documentation HEAD | the commit that adds this file (a commit cannot name its own hash; see `git log`). It changes documentation only |

No merge into `master`, no force push, no change to another branch, no global harness configuration change, no write to the owner's databases. The owner's `wails dev` serves the canonical checkout; all edits were made in the `m01-crash-fix` worktree, so the owner's app was not reloaded.

## 2. Evidence classes used

- **Deterministic:** unit tests, fixtures, fake processes, AgentMock, temporary SQLite.
- **Owner data, read-only:** `sqlite3 -readonly` on the owner's SQLite and a scratchpad copy of DuckDB. Counts and token sums only; no prompts or transcripts were read.
- **Native:** only evidence the owner already produced (AEP-09, AEP-10, AEP-11). Nothing new was run.

## 3. Requirement-by-requirement gap matrix

Status values: IV = IMPLEMENTED_AND_VERIFIED, IU = IMPLEMENTED_BUT_UNVERIFIED, PI = PARTIALLY_IMPLEMENTED, NI = NOT_IMPLEMENTED, BL = BLOCKED, DF = DEFERRED. "Verified" means observed natively or against stored native data, not just by a mock test.

### 3.1 V2 functional milestone (#78, M1.1–M1.6)

| Requirement | Status | Basis |
|---|---|---|
| M1.1 Unified ACP runtime, chat and knowledge bootstrap preserved | IU | Direct Chat and Launch Preview now share the Working launch resolver (PR #147 D1/D2); Chat applies Claude exclusions through ACP, verified offline against `claude-agent-acp` 0.115.0. Live Direct Chat was never run |
| M1.2 Session lifecycle, concurrency, cancellation, shutdown, recovery | IU | Race-tested pool, lease, recovery and cancellation suites pass. Natively observed: resume after idle eviction in the opt-in persistent mode (AEP-08 attempt 2, since fixed), and a retry after a preflight failure (AEP-10 a2, AEP-11 a1 → a2). Not observed natively: Stop mid-turn, Reopen, persistent (opt-in, default OFF) sessions |
| M1.3 Core-backed objective/task runner, isolated worktrees, durable evidence | IV | AEP-09/10/11 ran in isolated assignee and reviewer worktrees; evidence rows and logs are durable |
| M1.4 Authenticated MCP integration | IV | Native turns called the collaboration tools through the authenticated loopback endpoint; `-tags integration` suites bind real sockets. Bounded wake coordination was not separately audited in this pass; runtime-owned delivery (PR #153) replaced agent polling |
| M1.5 Developer/Reviewer handoff, revision, human acceptance | IV for Claude Developer → Codex Reviewer; human acceptance of AEP-11 pending | Owner store: 41 APPROVED and 14 CHANGES_REQUESTED reviews for that pairing. Dispute/termination paths are deterministic only |
| M1.6 Both live provider assignments, failure scenarios, CI and macOS evidence | PI | Claude→Codex native. **Codex Developer → Claude Reviewer has no native turn in the owner's store** (in the owner's current store Codex has only acted as Reviewer: 22 native turns). CI on the final head and `wails build` not run by CI here |

### 3.2 Execution-efficiency roadmap (#138)

| Requirement | Status | Basis |
|---|---|---|
| M0 audit and baseline (#139, PR #146) | IV | Merged |
| M0.1 usage reliability (#125, PR #147) | IV, with documented limits | AEP-11 totals reconcile with stored rows (§5). One new defect fixed here (F2). Codex cost is unavailable by design; persistent-session usage is deterministic-only |
| M0.2 native telemetry and trace completeness (#149, PR #150) | IU | Claude trace export and bounded OTLP gzip merged. The issue's own acceptance needs an owner-approved live smoke per provider with persisted/query/UI reconciliation; none is recorded |
| M1 (#140) priority 1: isolate execution sessions from unrelated personal harness config | PI | Launch resolver and per-role Claude skill exclusions exist. Wholesale isolation was deliberately not done (ADR-008, native first). AEP-10 showed the owner's auto-memory index reaches every Claude agent in the repository. **Owner decision needed** |
| M1 priority 2: resolve conflicting task and verification instructions | IU | Constraint precedence and criteria-whole cutting are tested; AEP-11's task had no conflicting steps, so it is not natively exercised |
| M1 priority 3: reduce orchestration round-trips | IV (single observation) | AEP-09 → AEP-11: 15 → 11 requests, 507,809 → 359,496 tokens. One pair of runs on a docs-only task; not a generalized saving |
| M1 acceptance: bounded retrieval, delta handoff, session reuse, safe invalidation | IU | Deterministic tests only (`tests/execution`) |
| M2 structured evidence and incremental review (#141) | PI | §6 |
| M3 adaptive verification (#142) | DF | Not started, by instruction |
| M4 code intelligence (#143), native integration (#144) | DF | Not started, by instruction |
| Final benchmark and independent acceptance (#145) | BL | Needs owner-authorized paid runs; one AEP-09/AEP-11 pair is not enough for a GO/NO-GO |

### 3.3 Other contracts

| Requirement | Status | Basis |
|---|---|---|
| Delivery management (#102–#105) | IU | Deterministic Git fixtures and mocks. No real GitHub repository, desktop window or CI on the final head |
| Human–agent collaboration contract | IU | Deterministic; AEP-11 awaits human acceptance |
| Environment Doctor D1 (build, persistence, role UI) | IV | Persistence reopen test; Team clear-and-remove fixed in this pass |
| D2 complete native discovery | PI | MCP inventories are declarations only (no connection state); Codex discovery is names only |
| D3 actionable diagnostics | IV | Native preflight failure `PREFLIGHT_SKILL_EXCLUSION_UNSUPPORTED` observed in AEP-10 a2 |
| D4 verified native enforcement | PI | Claude Working verified natively (AEP-10 a1, 8 exclusions omitted from the listing). Chat offline only. Codex cannot enforce; it refuses |
| D5 evidence-based usage recommendations | NI | The UI reports usage as "Not measured" |
| D6 full acceptance | BL | Needs the checklist in §9 |

Stale documentation reconciled: the PR #147 acceptance report still said full regression was "pending", the Codex exclusion defect was recorded as untracked, and `PROGRESS.md` did not mention either; both now point here.

## 4. Confirmed findings, root causes, fixes

Three audit cycles. Each fix has a regression test that failed before the fix.

### F1 — Saved Codex skill exclusions could not be removed (P0 configuration)

- **Reproduction:** the owner's store holds 9 `Developer/CODEX` exclusions. Any Codex Developer turn of that role fails preflight with `PREFLIGHT_SKILL_EXCLUSION_UNSUPPORTED`. Team listed saved exclusions that the scan did not find as text only, and hid all of them when discovery failed, so nothing could be removed or cleared. The save path also accepted any new Codex name.
- **Root cause:** removal was only possible through a per-skill select that exists for skills the scan returned; there was no list of saved exclusions independent of discovery, no clear-all, and no server-side rule for Codex.
- **Fix:** Team shows a "Saved exclusions" panel from the stored set (per-item Remove, Clear all, unsaved-change markers, escaped names). It stays usable when discovery fails. The registry refuses a Codex save containing any name not already saved; removing or clearing is allowed. Claude is untouched. Preflight and Chat refusals are unchanged.
- **Regression:** `TestCodexExclusionsCanOnlyBeRemoved` (failed: new Codex exclusions were accepted); `tests/role-exclusions.test.mjs` (markup, escaping, clear-all, Codex note); existing refusal tests pass.
- **Not verified:** the rendered Team page in the desktop app (no frontend DOM harness exists in the repo; the owner's `wails dev` was not reloaded). Owner check A in §9.
- Known limit: the read-then-save check is not one transaction, so two simultaneous owner saves could recreate a just-cleared exclusion. It cannot create a name that was never saved.

### F2 — A turn with unknown cumulative usage was reported as fully measured (P0 telemetry)

- **Reproduction:** a Codex turn whose running total is lower than the previous total in the same session (replaced thread, reset counters).
- **Root cause:** `since()` correctly stores unknown counters instead of guessing, but `recordUsage` left `coverage = COMPLETE`, so the unmeasured-turn count and any coverage reader treated the turn as measured. The same applied to an auxiliary model of a confirmed Claude session total.
- **Fix:** `regressedFrom` marks such a row `PARTIAL`. Counters stay unknown.
- **Regression:** `TestCodexCumulativeRegressionIsNotReportedAsComplete`.

### Observations, not fixed (no confirmed failure, or owner decision)

| # | Observation | Why not fixed |
|---|---|---|
| O1 | `Start` with `Fresh` settles the previous objectives as cancelled before `launchLocked` persists the new execution. If that persist failed, the previous execution would stay retryable although its objective is cancelled | Needs a failing-store fixture to confirm; low probability; the fix reorders a delicate sequence. Suggest a test first |
| O2 | `canonicalCommand` strips a leading `cd <dir> &&` when matching a reviewer's command to the criterion command. The directory is not compared, so evidence is bound to the turn and snapshot, not to the working directory | Reviewer worktree confinement is enforced by the native sandbox; changing it is an M2 design decision |
| O3 | The review delta compares snapshot commits, so a revision with an identical tree but a new commit is treated as changed for the re-review prompt | Costs one short prompt, no correctness impact |
| O4 | A process that survives its turn (for example a background shell) is kept with its lease rather than killed | Deliberate; `closeRetainedLocked` handles it |

## 5. Evidence reconciliation (AEP-11 attempt 2, preserved)

The benchmark is an observed improvement on one pair of runs, not proof of generalized savings.

| Claim | Checked against | Result |
|---|---|---|
| NATIVE profile, tested code `3906ad6`, Developer and Reviewer completed, reviewer approved | Owner SQLite, read-only | Latest turns SUCCEEDED; Claude Developer on `claude-sonnet-5-5`, Codex Reviewer on `gpt-5.6-luna` |
| 359,496 processed tokens | `usage_records` | Claude 14 + 180,091 + 40,039 + 2,295 = 222,439; Codex 18,350 + 116,864 + 1,843 = 137,057; total **359,496** |
| 11 observed requests | DuckDB copy (`span_events`) | Trace 1941 has **11** `model.request` events |
| No active skill exclusions | `role_skill_preferences` | `Developer/CLAUDE` and `Reviewer/CODEX` have none. `Developer/CODEX` has 9, inactive while Developer runs on Claude, and they block a Codex Developer (F1) |
| AEP-09 baseline 507,809 / 15 | Existing report | Not re-derived: AEP-09 predates this pass |

## 6. M2 audit (#141): structured evidence and incremental review

| Check | Status | Evidence |
|---|---|---|
| Evidence bound to exact revision and workspace | IV (deterministic) | Reviewers work on a captured snapshot commit; approval is checked against snapshot and tree digests before it counts (`VerifyReview`, `verifyUnchanged`); a changed snapshot discards the verdict (`TestChangedSnapshotFailsOnlyItsRepositoryAndNeedsANewReview`, `TestDirectorCommentsAndStaleApproval`) |
| Reviewer independence | IV (deterministic) | A command criterion passes only if the reviewer itself was observed to run that exact command successfully in its own turn (`reviewCommandPassed`); chained commands are refused |
| Stale or mismatched evidence rejected | IV (deterministic) | Turn-scoped; follow-up reuses only the immediately preceding independent review (`TestFollowUpReusesOnlyImmediateReviewEvidence`, `verificationParent`) |
| Retries and re-reviews avoid repeating work | IU | Delta re-review for a continued reviewer and a bounded delta for a new session; the follow-up asks only for unestablished criteria. Natively observed only in the owner's earlier AEP runs |
| Changed files, commands, exit codes, limitations preserved | PI | The runtime observes commands with exit codes and records them on the run (`describe`, `Commands`). Limitations are free text in the reviewer's summary |
| **Developer verification records available to the reviewer** | **NI** | The reviewer receives the diff pointer and the developer's free-text handoff. No structured developer record (command, exit code, revision, changed files) is passed. The offline verification executor (`internal/verification`) exists but is disconnected from production by design |
| Changed-dependency invalidation, "reuse a verified developer result by revision" | NI | Not designed in the existing contracts |

No confirmed correctness defect was found in the existing contracts (O2, O3 are noted). **Missing M2 requirements for a separate owner decision:** (1) a structured developer verification record bound to snapshot commit and workspace; (2) reviewer reuse of that record when the tree digest matches, with rerun only of missing or invalid checks; (3) invalidation when a dependency changes; (4) connecting or retiring the disconnected executor. None was implemented.

## 7. Efficiency principles audit (§11 of the task)

| Principle | Finding |
|---|---|
| Fewer round trips, no duplicate context | The runtime supplies the objective, unread messages and the claimed task; AEP-11 removed the Developer's `get_objective`, `read_messages`, `claim_task` and the Reviewer's `get_objective`, `read_messages` calls. Remaining NATIVE ToolSearch round trip for deferred collaboration tools is a known, documented cost; removing it is a LEAN-only measure and was not touched |
| Detect invalid configuration before inference | Confirmed natively: the Codex exclusion refusal fails at preflight with zero turns and zero inference (AEP-10 a2). F1 removes the owner's only way to get stuck there |
| Reuse compatible sessions, preserve work on retry | Session resume keyed by launch fingerprint; retry resumes the same objective; deterministic evidence only |
| Accurate usage, cost and attribution | AEP-11 reconciles to the row. F2 closes a coverage-reporting gap |
| Reviewer independence without repeating developer work | See §6: independence holds; reuse of developer evidence is not implemented |
| No claimed improvement without evidence | Only the AEP-09 → AEP-11 observation is claimed, with its limits |

## 8. Verification run on the final code HEAD

Code HEAD `ccddfb2` on macOS (Apple silicon), Go 1.26, run sequentially from `app/` so suites did not compete. Durations are wall time; Go caches unchanged packages, so they are not cold-run times.

| Step | Command | Result | Time |
|---|---|---|---|
| Format | `gofmt -l` over tracked Go files | clean | <1 s |
| Vet | `go vet ./...` | pass | 1 s |
| Vet, tags | `go vet -tags nativeacceptance ./tests/...`; `-tags agentmock . ./cmd/... ./tests/mockisolation`; `-tags integration ./...`; `-tags duckdbintegration` on the duckdb, integration and execution packages | pass | 10 s |
| Go race, all | `go test -race -timeout 45m ./...` | pass, 0 failures | 599 s |
| Go race, integration | `go test -race -timeout 60m -tags integration ./tests/...` | pass | 557 s |
| AgentMock | `-tags agentmock` on `tests/mockisolation`, `cmd -run Mock`, `internal/service/chat`, `internal/service/doctor` | pass | 11 s |
| DuckDB | `-tags duckdbintegration` on `internal/store/duckdb`, `tests/integration/duckdb`, and `tests/execution -run DuckDB` | pass | 47 s |
| SQLite and migrations | `go test -race -count=1 ./internal/store/sqlite/...` | pass | 74 s |
| Frontend | `npm run typecheck`, `npm run build`, six `node tests/*.test.mjs` (one new) | pass | 7 s |
| Efficiency scripts | `python3 -m unittest discover -s app/tests/efficiency` | pass | 1 s |
| Lint | golangci-lint v2.15.0 built with Go 1.26 | 0 issues | 5 s |
| Vulnerabilities | `govulncheck -tags desktop ./...` | 0 called vulnerabilities (3 in imported packages and 1 in a required module are not called) | 7 s |
| Production build | `wails build -skipbindings -ldflags "$(tools/ldflags.sh)"` in the worktree | built; duckdb linker warnings only | 19 s |

- **Architecture checks** are part of the default suite (`TestProductionDependencyBoundaries`, `TestWailsBindingsExposeOnlyDesktopOperations`, `TestEveryHarnessLaunchSiteIsGuarded`) and passed.
- **Corrections to the harness:** the installed `golangci-lint` was built with Go 1.25 and refused the repo (Go 1.26), so the first lint step failed on tooling, not code; the pinned version was rebuilt into a scratch directory. `govulncheck` was not installed and was installed the same way. `gitleaks` is not installed and was **not run**.
- **Earlier same-session runs** (targeted race on the affected packages; one full race run that overlapped the second fix) are superseded by the table above.
- **Not run:** the built app was not launched; no native inference; CI on the pushed head (it runs after push); `gitleaks`; the desktop UI for the Team change.
- `tests/execution` alone takes about 9 minutes under `-race`, which dominates the full run.

## 9. Native capability acceptance matrix and owner-run checklist

Existing valid evidence is reused; only the gaps are listed. Nothing below was run by this pass.

| ID | Scenario | Existing evidence | Needed |
|---|---|---|---|
| N-A | Claude Developer → Codex Reviewer, NATIVE | AEP-11 attempt 2 (tested `3906ad6`); 41 approvals in the store | Human acceptance of AEP-11 only |
| N-B | **Codex Developer → Claude Reviewer, NATIVE** | None (no native Codex Developer turn exists) | One run, see checklist step 2 |
| N-C | Claude exclusion enforcement in Working | AEP-10 a1 (listing omitted exactly the 8 exclusions) | None |
| N-D | Codex exclusion refusal at preflight | AEP-10 a2 | None |
| N-E | Codex exclusions cleared from Team | Deterministic only | Checklist step 1 |
| N-F | Direct Chat with a role's Claude exclusions | Offline ACP probe only | Checklist step 3 |
| N-G | Stop mid-turn, then Retry; Reopen | Deterministic only | Checklist step 4 (optional, can reuse N-B) |
| N-H | Resume after idle eviction (persistent mode, opt-in) | AEP-08 attempt 2, fixed afterwards in `622ff67` and not rerun | Not required while persistent mode stays OFF |

**Checklist (≈ 2 paid runs plus UI checks, in this order):**

1. **No inference.** Rebuild or reload the app from this branch. In Team, open the Developer role, choose Codex CLI. Confirm the 9 saved exclusions are listed under "Saved exclusions", Remove one, Clear all, Save, reload the page, and confirm none remain and that Claude's 8 are unchanged. Confirm "Exclude" is still disabled for Codex.
2. **One paid run (N-B).** Assign Developer = Codex, Reviewer = Claude, NATIVE profile, the same small docs task as AEP-11. Expect: preflight passes, Developer submits, Reviewer approves, usage rows exist for both turns with coverage COMPLETE (Codex cost shows unavailable). Record the trace ID.
3. **One short Chat message (N-F)** with a Claude agent whose role has exclusions; confirm the skill listing omits them. Optional if step 2 is the priority.
4. **Optional, no extra run:** during step 2, press Stop in the Developer turn, then Retry, to observe cancellation and resume natively.
5. Accept or reject AEP-11 in the UI (human acceptance).

## 10. Gaps

**Implementation gaps (nothing exists):** structured developer verification record and reviewer reuse (M2); D5 usage recommendations; wholesale personal-config isolation (owner decision).
**Verification gaps (code exists, native proof does not):** Codex as Developer; live Direct Chat; Stop/Reopen natively; Claude trace export live smoke; delivery management against a real GitHub repository; `wails build` and the desktop window on the final head; CI on the final head; independent human code review.

## 11. Recommendation

**CONDITIONAL GO** to proceed with the owner-run acceptance in §9. **NO-GO for release acceptance** until its conditions are met.

Why not NO-GO: every deterministic gate passes on the final code head, including the full race, integration, AgentMock, DuckDB and migration suites, lint, vulnerability scan and production build. The headline benchmark reconciles with stored native data. Two real defects, one of which was blocking the owner's own Codex Developer configuration, are fixed with tests.

Why not GO:
1. **Codex as Developer has never run natively** in the owner's store, so one of the two required collaboration directions is unproven.
2. The Team change was not seen in a running app.
3. Human acceptance of AEP-11, live Direct Chat, CI on the pushed head and an independent human review are outstanding.
4. M2's structured developer-evidence handoff does not exist; that is an owner scope decision, not a defect.
5. The AEP-09 → AEP-11 improvement is one pair of runs on a docs-only task. It supports "observed improvement", not a general saving, and #145 remains blocked on owner-authorized benchmarks.
