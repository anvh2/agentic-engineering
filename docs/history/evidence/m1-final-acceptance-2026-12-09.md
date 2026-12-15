# M1 final acceptance — native runtime (2026-12-09)

> **Historical** (dated 2026-12-09). Kept as evidence; may not match `master`. Current docs: [map](../../README.md).

PR #154 (`fix/m0.1-usage-reliability`). Tracking #140 (efficiency M1) and #78 (V2 functional M1). Author: Claude; the owner has not reviewed this report.

## 0. Verdict

| | |
|---|---|
| **M1 implementation** | Complete for everything that can be established without the owner. No FAIL anywhere below. |
| **M1 acceptance (DONE)** | **Not declared.** Nothing in M1 has been verified by a real native execution of the code in this PR except what the owner already ran earlier (AEP-09/10/11, Claude Developer → Codex Reviewer). Seven items are PENDING OWNER VALIDATION (§4). |
| **V2 release readiness** | Not ready (§7). |
| **Move to M2** | **CONDITIONAL GO** for M2 design and audit work now; **NO-GO for M2 implementation** until owner items P1–P4 pass (§8). |

M1 is not claimed DONE on mocked tests, static checks, adapter initialization or CLI authentication; those are listed as what they are.

### Status vocabulary

| Label | Meaning |
|---|---|
| **DETERMINISTIC PASS** | Unit, fixture, fake-process, AgentMock or temp-database test, or a read-only reconciliation against stored data. No real model turn |
| **NATIVE PREFLIGHT PASS** | The real binaries, authentication or sandbox were exercised without a model turn (version, login status, ACP `initialize`, model catalog, `codex sandbox`) |
| **NATIVE EXECUTION PASS** | A real, paid model turn of the real harness observed in the owner's store |
| **FAIL** | Verified not to work |
| **PENDING OWNER VALIDATION** | Not yet run; no result is claimed |

## 1. Revisions and scope

| | |
|---|---|
| PR head at the start of this pass | `938f2b6`: ChatGPT's two `team.ts` commits (`bb340fc`, `938f2b6`) on top of `a5e8256` |
| Re-verified before push | `git fetch` showed no remote commit beyond `938f2b6`; the local branch only adds commits on top of it, so the push is a fast-forward that cannot overwrite owner or ChatGPT changes |
| Backend commits in this pass | `94279ff` (Start fresh, #148), `6712676` (Codex Git metadata instruction) |
| Final commit | the commit that adds this file; its SHA is in the hand-over message and on the PR |

No native inference was run by this pass. No global harness configuration, no owner database write (read-only `sqlite3 -readonly`, a scratch copy of DuckDB), no merge, no force push. The owner chose to have the backend edited in the main checkout, so their `wails dev` rebuilt on each Go save. A throwaway Git repository under `~/.ae-acceptance/2026-12-09/sandbox-probe` (new files only) was used for the sandbox probes.

## 2. Backend findings in this pass

### 2.1 Codex diagnostics without inference

| Check | Class | Result |
|---|---|---|
| Codex 0.174.0 (manifest min 0.172.0, tested 0.174.0); Claude 2.1.332 (min 2.1.328) | NATIVE PREFLIGHT PASS | Both inside the tested range; `codex login status`: logged in |
| Launch flags the app passes (`exec --json --sandbox --cd --add-dir --model -c … resume <id> -`) | NATIVE PREFLIGHT PASS | All present in `codex exec --help` and `codex exec resume --help` |
| ACP adapters for Direct Chat | NATIVE PREFLIGHT PASS | `claude-agent-acp` 0.115.0 and `codex-acp` 2.13.0 complete ACP `initialize` (repo probe, initialize only, with the `CODEX_PATH` / `CLAUDE_CODE_EXECUTABLE` the app injects). This does not show that a chat turn works |
| Models and effort | NATIVE PREFLIGHT PASS | The app's own `model/list` query lists `gpt-6.1-sol`, `gpt-6-sol`, `gpt-5.6-luna`, the three configured Codex models. `ValidateEffort` accepts every advertised effort (low … ultra) |
| "The reported Codex CLI failure" | no finding | No such failure exists in the stored turns, chat errors or evidence files and none was attached. The owner pointed at #148 (below). The only stored Codex refusal is the exclusion preflight, already fixed in this PR |

### 2.2 Codex Developer, Git worktree and sandbox (item 3)

Method: `codex sandbox -P :workspace -C <worktree> --log-denials -- <command>`, the CLI's own Seatbelt runner with the built-in profile that corresponds to `--sandbox workspace-write`, against a throwaway repository with developer and reviewer worktrees created exactly as the app creates them (`git worktree add --detach`). The profile mapping and the equivalence with `codex exec --sandbox workspace-write` are an assumption of this probe, not observed.

| Probe (from the developer worktree) | Result |
|---|---|
| Write a file in the worktree | **Allowed** |
| `git status`, `git diff` (reads) | Allowed; the index-refresh write is denied and harmless |
| `git add`, `git commit` | **Denied**: `file-write-create …/.git/worktrees/<name>/index.lock` |
| Write to the canonical checkout | Denied (isolation holds) |
| Write to the reviewer's worktree | Denied (isolation holds) |
| Write to the main `.git` | Denied (isolation holds) |
| Reviewer worktree: `git diff <base> <snapshot>`, `git log <snapshot>` | Allowed (read access to the snapshot works) |

**Defect confirmed (DETERMINISTIC PASS for the fix, NATIVE PREFLIGHT PASS for the finding):** with the default `ALLOW_COMMITS` policy the Developer is told commits are permitted, but a Codex Developer's sandbox refuses every stage and commit. The runtime captures the snapshot itself, so the work is not lost; the cost is wasted turns and a contradictory instruction (M1 priority 2).

**Fix (smallest safe):** the sandbox is **not widened**. Granting the worktree's Git directory is not enough (a commit also writes the shared object store), and granting the shared store would expose the canonical repository's refs and every other worktree. Instead, only the Codex assignee's bootstrap gains one line saying that `git add` and `git commit` are refused and that the runtime captures its changes. Claude agents, reviewers and Codex reviewers are untouched. Test: `TestCodexAssigneeIsToldItsSandboxCannotWriteGitMetadata` (mutation-checked: fails with the rule removed).

**Not covered:** whether the Claude sandbox allows Git writes in a worktree (not probeable without inference; Claude's AEP-07 Developer did commit). Whether `codex exec` applies exactly the probed policy is PENDING OWNER VALIDATION (P2).

### 2.3 Issue #148, completed Codex turn reported lost (fixed)

`codexSession.turn` selected between completion and process exit at random when both were ready. It now re-checks completion after exit, like the Claude transport. Persistent mode only (default OFF). **The race was not reproduced** (420 runs, with and without `-race`, one CPU); the fix follows from the `select` semantics; the test guards the classification. DETERMINISTIC PASS.

### 2.4 Start fresh sequencing (confirmed, fixed)

The old objective was settled as cancelled before the replacement was persisted. A failed checkpoint write left the stopped execution on a cancelled objective; every Retry then failed with `conflict: objective is CANCELLED`. Now the replacement is persisted first, a failed settlement restores the previous checkpoint, and the post-settlement cleanup only logs. `TestFreshStartThatCannotBePersistedAbandonsNothing` failed before the fix; `TestFreshStartThatCannotSettleItsPredecessorRestoresIt` fails without the restore. DETERMINISTIC PASS; the same flow natively is PENDING OWNER VALIDATION (P4).

### 2.5 Observation, not changed

A next Codex turn sent within milliseconds of the app-server exiting reuses the dead process and fails with a broken pipe. Turns are seconds apart; left alone.

## 3. Verification

Local, macOS Apple silicon, Go 1.26, run sequentially from `app/` (suites never overlapped). Wall time; Go caches unchanged packages.

**Run A, code `94279ff`** (before the Codex instruction change), **Run B, code `6712676`** (final code):

| Step | Command | Run A | Run B |
|---|---|---|---|
| Format | `gofmt -l` over tracked Go files | clean, <1 s | clean, <1 s |
| Vet | `go vet ./...` | pass, 2 s | pass, 2 s |
| Vet, tags | `nativeacceptance` on `./tests/...`; `agentmock` on `.` `./cmd/...` `./tests/mockisolation`; `integration` on `./...`; `duckdbintegration` on the duckdb, integration and execution packages | pass, 3 s | pass, 2 s |
| Lint | golangci-lint v2.15.0 built with Go 1.26 | 0 issues, 4 s | 0 issues, 3 s |
| Race, affected packages | `go test -race -count=1` on `internal/external/agent`, `internal/service/{issues,core,collaboration,chat}`, `internal/external/acpclient` (A), `internal/handler/desktop`, `cmd`, `tools` (B), `tests/{core,team,recovery}`, `tests/mockisolation` (B) | pass, 62 s (11 packages) | pass, 57 s |
| Race, execution suite | `go test -race -count=1 -timeout 45m ./tests/execution` | pass, 550 s | pass, 550 s |
| DuckDB execution | `-tags duckdbintegration -run DuckDB ./tests/execution` | pass, 39 s | pass, 40 s |
| AgentMock | `-tags agentmock ./tests/mockisolation`; `-run Mock ./cmd/` | pass, 10 s | pass, 8 s |
| Frontend (includes ChatGPT's `team.ts` commits) | `npm run typecheck`, `npm run build`, six `node tests/*.test.mjs` | pass, 6 s | pass, 6 s |
| Vulnerabilities | `govulncheck -tags desktop ./...` | 0 called (3 imported-package and 1 module finding not called), 6 s | not rerun (no dependency change) |

**Reused from the earlier pass on `a5e8256` (code `ccddfb2`), not rerun here:** `go test -race ./...` 599 s; `-tags integration ./tests/...` 557 s; DuckDB integration packages 47 s; `internal/store/sqlite` migrations 74 s; efficiency Python tests 1 s; `wails build` 19 s. Everything changed since then is covered by runs A and B, except that **the full `go test -race ./...` and the `integration`-tagged `./tests/...` were not rerun on the final head locally; CI runs both** (`.github/workflows/ci.yml`), and its result for the exact final remote head is reported in the PR checks and the hand-over message, not in this file (a commit cannot record its own CI run).

Not run: `gitleaks` (not installed), the built app, any native inference.

## 4. Acceptance matrix

### 4.1 #140 — efficiency M1

| Criterion | Label | Evidence |
|---|---|---|
| Bounded retrieval | DETERMINISTIC PASS | `TestObjectiveContextIsBoundedAndNumbersCriteriaAsTheReview`, `TestObjectiveContextCutsCriteriaWhole`, `TestReadMessagesBoundsOutputWithoutAdvancingPastUnread`, `TestUnreadMessagesAreBoundedAndOnlyMarkedFetchedExplicitly`, `TestConversationQueryIsBoundedPagedAndProjectScoped` |
| Delta handoff | DETERMINISTIC PASS | `TestReReviewSendsTheMinimumDeltaOnlyToAContinuedSession`, `TestReviewDeltaNamesOnlyWhatChangedSinceThePreviousReview`, `TestRound3MultiSessionHandoffCarriesFindingsNotTranscripts` |
| Runtime-supplied objective, messages and task (fewer round trips) | NATIVE EXECUTION PASS (one observed pair) | AEP-09 → AEP-11, owner's store: 507,809 → 359,496 tokens, 15 → 11 requests, docs-only task. Observed improvement, not a general saving |
| Session reuse (per-turn resume) | DETERMINISTIC PASS; native resume of the new code PENDING OWNER VALIDATION (P4) | `TestResumesSessionFollowsTheTurnRule`, `TestHarnessSessionIsResumedWithRecapOnlyAsFallback`. Persistent reuse (default OFF) is deterministic only: `TestPersistentCodexReusesProcessAndDerivesTurnUsage`, `TestRepeatedDirectorContinuationsReuseRetainedPersistentProcesses` |
| Safe invalidation | DETERMINISTIC PASS | `TestLaunchFingerprintCoversTheEffectiveConfiguration`, `TestRolePreferenceChangeStartsANewSession`, `TestProfileChangeBetweenTurnsStartsANewSession`, `TestChangedNativeSessionIsReplacedOnRetry` |
| Cancellation, retry, recovery | DETERMINISTIC PASS; native PENDING OWNER VALIDATION (P4) | `TestCancelSendsSIGINTFirst`, `TestCancelKillsGroupWhenSIGINTIgnored`, `TestCancellationRevokesTurn`, `TestAbruptTerminationRecovery`, `TestRetryKeepsScopeAndIsBounded`, and the two Start-fresh tests |
| Agent, session, worktree isolation | DETERMINISTIC PASS; Codex sandbox isolation NATIVE PREFLIGHT PASS | `TestLeaseIsHeldByASurvivingNativeProcess`, `TestRetainedLeasesStillRefuseAForeignOwnerAndEndWithTheExecution`; §2.2 probes |
| Native capabilities preserved | DETERMINISTIC PASS | NATIVE golden tests; `TestBothProfilesKeepNativeDefaultsWithoutOwnerOverrides` |
| Usage accounting preserved | DETERMINISTIC PASS; NATIVE EXECUTION PASS for AEP-11 | Full usage suite on the tested revisions; AEP-11 totals re-derived from stored rows (359,496 tokens, 11 `model.request` events) |
| Measured overhead compared | DETERMINISTIC PASS (offline payloads), limited | `m1-runtime-efficiency.md`; LEAN not benchmarked, by instruction |
| Blockers, limitations, exact revision documented | PASS | This report |

M1 priority 1 of the owner's order (isolating sessions from the personal harness configuration) is **not done by design** (ADR-008, native first) and awaits an owner decision; it was never a #140 acceptance criterion.

### 4.2 #78 — functional M1

| Requirement | Label | Basis |
|---|---|---|
| M1.1 Unified ACP runtime, chat and bootstrap preserved | DETERMINISTIC PASS; adapters NATIVE PREFLIGHT PASS; a live chat turn PENDING OWNER VALIDATION (P3) | Chat shares the Working launch resolver. No real Direct Chat turn was observed on this code |
| M1.2 Session lifecycle, concurrency, cancellation, shutdown, recovery | DETERMINISTIC PASS; native Stop/Retry/Start fresh PENDING OWNER VALIDATION (P4) | §4.1; race suites |
| M1.3 Objective/task runner, isolated worktrees, durable evidence | NATIVE EXECUTION PASS | AEP-09/10/11 (earlier revisions of this branch) |
| M1.4 Authenticated MCP integration | NATIVE EXECUTION PASS | Native turns called the collaboration tools; `-tags integration` suites bind real sockets |
| M1.5 Handoff, revision, human acceptance | NATIVE EXECUTION PASS for Claude Developer → Codex Reviewer (41 APPROVED, 14 CHANGES_REQUESTED in the owner's store); human acceptance of AEP-11 PENDING OWNER VALIDATION (P7) | |
| M1.6 Both live provider assignments | **Codex Developer → Claude Reviewer: PENDING OWNER VALIDATION (P2).** No native Codex Developer turn exists in the owner's store | Preflight pieces pass (§2.1, §2.2) |
| Failure scenarios | DETERMINISTIC PASS; NATIVE EXECUTION PASS for the Codex exclusion preflight refusal (AEP-10 attempt 2, zero inference) | |
| Race, vet, build | DETERMINISTIC PASS | §3 |
| CI on the exact final remote head | recorded on the PR checks for the final head and in the hand-over message | §3 |
| Git commit, push and draft PR delivery | DETERMINISTIC PASS (Git fixtures, bare remotes, mocked provider); real GitHub PENDING OWNER VALIDATION (P6) | |
| Usage and budget accounting | DETERMINISTIC PASS; NATIVE EXECUTION PASS for Claude/Codex usage reconciliation (AEP-11); HARD budget natively PENDING OWNER VALIDATION (P5) | |
| Explicit Director acceptance | PENDING OWNER VALIDATION (P7) | |

**FAIL:** none.

## 5. Remaining blockers

1. P1–P7 below (owner-controlled, paid or interactive).
2. CI on the final remote head (see §3) and an independent human review of the diff.
3. Owner decisions, not blockers for M1: personal-config isolation (M1 priority 1), M2 scope (structured developer evidence).
4. Known unverified: persistent sessions (default OFF); native OTLP smoke per provider (#149); Claude sandbox Git writes; the exact policy `codex exec` applies.

## 6. Owner-run acceptance checklist

All on the NATIVE profile, in a **Mock/Test project** so the data stays reviewable. Nothing here was run by this pass. Take the usual database backup first. Read-only checks use `sqlite3 -readonly …/collaboration.sqlite`.

| # | Area | Steps and expected result |
|---|---|---|
| **P1** | UI interactions (no inference) | Team → role Developer → Codex CLI: the saved exclusions are listed under "Saved exclusions". Remove one, Clear all, Save, reload the page: none remain. Claude's list is unchanged and Exclude stays disabled for Codex. If a skill scan ever reports a failure, the saved exclusions are still listed (optional) |
| **P2** | Working execution, Codex Developer → Claude Reviewer (1 paid run) | Developer = Codex (`gpt-6.1-sol` is catalogued), Reviewer = a Claude agent, the AEP-11 docs task. Expect: preflight passes; the Developer's bootstrap contains the Git-metadata line; Developer submits; Reviewer approves; both turns have usage rows. Watch for any sandbox refusal beyond `git add`/`git commit` |
| **P3** | Direct Chat, Claude and Codex (2 short paid chats) | One agent per harness (Codex role with no saved exclusions). Send a message and at least two follow-ups. Expect each follow-up to continue the same native session (same `chat_conversations.last_session`), an answer for each, no `error` in `chat_messages` |
| **P4** | Retry, Start fresh, session lifecycle | During P2 (or a second short run): Stop mid-turn → the execution shows STOPPED, no orphan process (`ps`). Retry → same objective and native session, work continues. Stop again, then Start fresh → new objective and new native session, the earlier worktrees are kept. Close and reopen the app between turns: Retry still resumes. Wait past idle with persistent mode OFF: the next turn resumes by session id |
| **P5** | Usage and budget accounting | Per run: `select p.agent,p.duty,u.model,u.uncached_input,u.cache_read,u.cache_write,u.output,u.coverage from usage_records u join turns t on t.id=u.turn_id join sessions s on s.id=t.session_id join participants p on p.id=s.participant_id order by u.id desc limit 6;` — all `COMPLETE`, Codex cost unavailable, and the Usage monitor total equals the row sums. DuckDB copy: `model.request` events per trace equal the Tracer's request count. Budget: Settings → Budget, set "Estimated cost budget per issue (USD)" to a few cents with "Hard stop"; run a Claude-only issue: it stops before the next turn. With a Codex turn in the issue, a hard budget is refused before the first turn (Codex reports no cost) — expected |
| **P6** | Git commit and PR delivery | In a throwaway GitHub repository, enable a delivery plan for a project, run the issue to acceptance, and confirm: a local commit with the reviewed snapshot, a push, a **draft** PR. A merge needs its own authorization naming the reviewed head; do not merge. Retry delivery must not start an agent |
| **P7** | Human acceptance | Accept or request changes on the AEP-11 run and on the P2 run in the UI; the issue becomes Done only through acceptance |

## 7. V2 release readiness is separate

Not ready until: P1–P7 pass; CI is green on the final head; an independent human code review is done; `wails build` is run on the final head on the target macOS; live GitHub delivery is verified; the native OTLP smoke (#149) is run or consciously waived; the owner decides personal-config isolation and M2 scope.

## 8. Recommendation on M2

- **GO** to start M2 *design and audit* now (no runtime changes). The M2 audit in `native-milestone-audit-2026-12-09.md` §6 already lists the missing requirements.
- **NO-GO for M2 implementation** until P2 (Codex Developer natively) and P4 (Stop, Retry, Start fresh natively) pass. M2's structured developer evidence is built on the Developer path, and the Codex Developer direction has never run, while this PR changed the Start-fresh sequencing that M2 retries depend on. A failure in either would invalidate what M2 builds on.
