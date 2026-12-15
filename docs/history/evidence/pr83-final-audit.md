# PR83 final acceptance audit

> **Historical** (dated 2026-12-05). Kept as evidence; may not match `master`. Current docs: [map](../../README.md).

This is the single authoritative current report for M1 on PR83. The sections under "Historical audit records" further down are kept unchanged as earlier evidence; where they disagree with the current report, the current report describes the code.

- Date: 2026-12-05 (final merge-readiness audit 2026-12-06 at `d3aef3b`, first section below). Branch `feat/v2-runtime-efficiency-observability`, PR #83.
- Independent review baseline: `ba1992e3fa7a`. Code head audited: `ed75f1c`. The documentation commit after it changes no code.
- Knowledge contract: approved entries of `engineering-knowledge/main` only. Draft standards were not applied.
- No Claude or Codex native inference ran. Experiment 2 did not run. The owner database, owner application, global harness configuration and AEP-07 evidence were not touched. Persistent sessions stay default OFF. Production verification stays disconnected.

Status terms:

- **PASS:** the deterministic criterion has evidence on this head.
- **PARTIAL:** only part of the criterion has evidence.
- **FAIL:** the source contradicts the criterion.
- **BLOCKED:** needs a decision or resource outside this work.
- **UNVERIFIED:** needs a native observation that was not made.

PASS never implies native acceptance. Evidence levels are kept apart:

- *implemented:* the code exists;
- *deterministically verified:* unit, protocol-simulator, AgentMock and DuckDB tests;
- *natively verified:* a real Claude or Codex run, which none of this is.

## Final merge-readiness audit (2026-12-06, HEAD `d3aef3b`)

This section is the current state. It supersedes the "Readiness" and "Blockers needing a Human decision" sections further down, which describe `ed75f1c` and earlier. Scope was frozen: no feature, no refactor, no native inference, no AEP-07 or AEP-08 rerun, no merge, and no Director acceptance on anyone's behalf.

### Head, tree and CI

| Item | Evidence |
| --- | --- |
| Head | `d3aef3b5ca64`, equal to `origin/feat/v2-runtime-efficiency-observability`; 87 commits ahead of `master`, 0 behind (no merge needed) |
| Working tree | Tracked files clean. Untracked and left untracked (not mine to publish, not part of this PR): `docs/v2/AEP-07-experiment-2-attempt-14-audit.md` (the evidence cited by #125) and `scripts/` |
| Local, this head | `gofmt -l` (excluding `vendor`) empty; `go vet ./...` exit 0; `go test -race -count=1 ./...` exit 0, 39 packages `ok`; `npm run typecheck` exit 0 |
| Not run locally | `npm run build` (it rewrites `frontend/dist`, which the owner's running `wails dev` serves), `wails build`, golangci-lint, tagged integration suites. CI covers the first and the last two |
| CI, exact head | See "CI on the exact head" below |

### Runtime fixes #128, #129, #130 (`f33ae40`)

Source and test review of the diff. Tests are in `app/tests/execution/persistent_continuation_test.go` and `app/internal/service/issues/verification_test.go`; the full race suite passes on this head.

| Issue | Behaviour now | Regression evidence | Verdict |
| --- | --- | --- | --- |
| #128 workspace ownership | The execution keeps the leases its idle persistent processes inherited (`execution.retained`) and reuses them after re-verifying the workspace binding. A lease nobody holds is still acquired with `LOCK_EX\|LOCK_NB`, so a foreign owner is refused; nothing is evicted or killed. Retained leases are closed on failure/cancel, Stop, fresh start, Close and successful Accept | `TestRepeatedDirectorContinuationsReuseRetainedPersistentProcesses`, `TestRetainedLeasesStillRefuseAForeignOwnerAndEndWithTheExecution` | Satisfied deterministically. Native Codex lease behaviour is UNVERIFIED (see backlog B1) |
| #129 round accounting | The reset is deferred to `restartRounds`, applied only after the continuation holds its workspace | `TestContinuationFailureBeforeAnyTurnKeepsReviewRounds` (2 of 3 stays 2 of 3) | Satisfied |
| #130 superseded findings | `blockingReview` returns the latest review only if it requested changes; history is untouched | `TestFailureSummaryDoesNotPresentSupersededFindingsAsCurrent`, `TestBlockingReviewIsOnlyTheLatestReviewWhenItRequestedChanges` | Satisfied |

The attempt 15-16 audit records that these tests failed against the unmodified runtime before the fix. This audit did not repeat that red run.

### #125 usage gap: telemetry only, safe to defer

- `claudeStream.turnScoped()` has one caller, `claude_session.go:360`, the persistent Claude path. Per-turn Claude runs and Codex do not pass through it.
- A rejected turn gets `UsageUnverified`, and the runner drops its usage (`collaboration/runner.go`). Persistent sessions are default OFF.
- Under a HARD budget the issue never runs persistent: `persistentTurn` declines with `budget_cap` (`service/issues/profile.go`; tests `profile_test.go`, `persistent_sessions_test.go`).
- If a turn does lose usage, the HARD gate fails closed. `decideBudget` stops with `partial_spend` or `unmeasurable` when a finished turn recorded no usage.
- Effect under WARN (the default): reported spend is a lower bound, and the soft and exceeded notices can come late. Attempt 14 T3 held $4.41 of $11.96 (36.9%) outside both ledgers. This is advisory only and the Director is told the totals are partial.
- Recommendation: defer. #125 stays open with its acceptance criteria unmet. It should not be started before Experiment 2 reuses persistent Claude, because Experiment 2 cost and token figures would be understated. This conclusion comes from reading the code and the existing budget tests; no HARD plus persistent scenario was run for this audit.

### #132 managed ACP adapters (`f81e16d`, `d3aef3b`)

Implemented and verified with fixtures and fake adapters only (the package tests passed in the race suite). Reviewed: HTTPS-only pinned URLs, digest verified while streaming with a size limit, extraction rejects `..`, links and non-regular files, staged atomic install with rollback, `flock` across processes, consent enforced in the manager and not only in the UI, and `Ready` only after install and an ACP `initialize` handshake. Nothing in the diff touches `~/.claude` or `~/.codex`. No critical defect found.

Not verified: a real upstream download in tests, the Linux Claude archive layout, content-hash re-verification of an installed binary (size and mtime identity today), and any native turn.

### Native desktop acceptance (AEP-07 AC-1 and AC-2)

**No owner-confirmed native acceptance evidence exists in the repository or in this audit.** Nothing is recorded as passed. Observations that are not acceptance evidence:

- The managed adapter directories exist under the owner's data directory (Codex `2026-12-06 07:58`, Claude `08:05`) and a `claude-agent-acp` process was running at audit time. This shows an install and a launch, not a successful turn.
- A read-only, `immutable=1` view of the owner's `chat_messages` shows no agent reply after `2026-12-05T05:22Z`. `immutable=1` ignores the WAL, so replies written since then are not visible and this is not evidence of failure either.

The owner must supply, for each of Claude and Codex: the model selected, the Default and the explicit-model result, the adapter version shown by the app, and whether the Chat reply completed. Until then AC-1 and AC-2 stay OWNER_VERIFICATION. This audit ran no native inference.

### AEP-07 delivery and outstanding Director acceptance

| Criterion | Status | Source |
| --- | --- | --- |
| AC-3 Default respects native configuration | PASSED | final review, attempt 14 audit |
| AC-4 Configured model reaches Chat and Working | PASSED | same |
| AC-5 Model change invalidates incompatible ACP sessions | PASSED | same |
| AC-6 Unsupported model gives an actionable error, no silent fallback | PASSED | same; the no-fallback rule is also covered by the #132 chat tests |
| AC-7 No change to global CLI configuration | PASSED | same; #132 writes only under the app data directory |
| AC-8 Automated regression tests | PASSED | attempt 16 review `rev_dc84…`/`rev_0f80…` (approved) and the race suite on this head |
| AC-1 Claude explicit model | OWNER_VERIFICATION | needs the native evidence above |
| AC-2 Codex explicit model | OWNER_VERIFICATION | needs the native evidence above |

AC-1 through AC-8 are copied from the recorded reviews. This audit re-ran the deterministic suite, not the native criteria. The AEP-07 execution is `IN_REVIEW` with approved review `rev_f0fbaab1…` on snapshot `447a8b0`. **The Director has not accepted it and this audit does not accept it.**

### Claude adapter licence: separate from functional acceptance

The functional state (installs, handshakes, selects models) and the licence state are independent.

- The Claude adapter binary stays `LicensePending` in `acpadapter/manifest.go`. The compiled binary embeds the Claude Agent SDK, licensed "SEE LICENSE IN README.md" (Anthropic terms), and the archive ships no notice file.
- The application does not bundle or mirror it. The user's machine downloads it from the upstream release after an explicit "Review and install" confirmation.
- That confirmation is not evidence of redistribution rights, and a consented install does not change the status (`TestConsentDoesNotChangeTheLicenceStatus`). **Redistribution rights have not been established**, and nothing here claims they have.
- Needed from the owner or legal: confirm that fetching the binary from upstream is permitted and where the notice text lives, or switch the Claude adapter to the npm package on the managed Node runtime, as Codex does. Details: [acp-adapter-licenses.md](../../engineering/acp-adapter-licenses.md).
- `codex-acp` (Apache-2.0) and Node.js (MIT) are approved.

### Regression review

| Area | Result |
| --- | --- |
| Data loss | None found. Installs are staged and atomic; history is not rewritten by #130; the owner database was only opened read-only |
| Concurrency | Lease reuse takes `e.retained` under `Service.mu`; foreign owners are still refused. See B1 and B3 |
| Workspace ownership | Binding is re-verified before a retained lease is reused |
| Session lifecycle | Leases are closed with the processes on every terminal path found. See B3 |
| Persistence and migrations | This branch adds only additive migrations 027-029 and DuckDB 006 (defaults set; `NOT NULL DEFAULT` plus `CHECK`). The owner database reports version 29; no migration was added after the owner's last upgrade. Upgrade tests cover 021 to 029 |
| Security | #132 reviewed above. No credential in the diff of the audited commits |
| Wails bindings and contracts | `cmd` bindings test passes on this head; `AgentConnection` and `models.ts` were regenerated in `f81e16d` and the frontend typechecks |

### Non-blocking findings (backlog)

| ID | Finding | Why not blocking |
| --- | --- | --- |
| B1 | `execute` retains leases after every run, including with persistent sessions OFF (default), so an `IN_REVIEW` execution holds its checkout lease until Accept, Stop, fresh start or close. With the Current workspace policy a second execution on the same checkout is refused (`IssueWorkspaceBusy`) while the first awaits review. Release them when no native process is retained | Conservative: one writer, never a lost update. The Director can Stop or Accept |
| B2 | `Service.Close` closes retained leases only when the workers finish before its context ends; on timeout they are released by process exit | Process exit releases `flock` |
| B3 | An idle pooled process times out after 5 minutes, but its execution keeps the lease until the next transition | Same as B1; worktrees are per execution |
| B4 | #125: persistent Claude usage dropped by `turnScoped` (cumulative `modelUsage`, compaction). Stays open | Telemetry and WARN advisory only; HARD fails closed |
| B5 | Content-hash re-verification of an installed adapter, Linux Claude archive layout, a real upstream download test | Hardening, not a defect |
| B6 | Other tests in `internal/verification/executor_test.go` (lines 34 and 52) also use a 1 s timeout for fast local commands. They passed on both CI attempts; raise them if they ever time out | They did not fail; `TestChangedSnapshotStillPersistsEvidence` was fixed as a merge blocker (see CI) |

### CI on the exact head

| Run | Head | Result |
| --- | --- | --- |
| CI run `47591174869`, attempt 1 | `d3aef3b` | **Failed** in "Go checks": `TestChangedSnapshotStillPersistsEvidence` (`TimedOut:true` after the fixed 1 s timeout). Every other package passed, including `tests/execution` |
| Same run, attempt 2 (rerun of the failed job) | `d3aef3b` | **Failed** on the same test, so it is not a one-off flake. The macOS runner needs more than 1 s to start the `/usr/bin/git` shim |
| DuckDB integration (macOS, Ubuntu) | `d3aef3b` | Passed |

Fix (B6, owner-approved edit during this audit): the test's timeout is raised from 1 s to 30 s in the commit that carries this report. The timeout only bounds a hung child, and the production executor is unchanged. Because the head moves with that commit, the CI result for the final head is recorded in the PR checks and in a PR comment, not in this file.

## Independent review findings F1–F5

Each finding was checked against `ba1992e`. Verdicts:

- **CONFIRMED:** reproduced against `ba1992e`.
- **ALREADY_FIXED:** confirmed on `ba1992e` but fixed by a commit after it, one that was local and unpushed when the review ran.
- **NOT_REPRODUCIBLE:** the claimed defect is not in the code.

Only confirmed defects were changed, and nothing was refactored.

| Finding | Verdict | Root cause | Code changes | Test evidence | Remaining limitations |
| --- | --- | --- | --- | --- | --- |
| F1 Native session recovery | **CONFIRMED** (transient failure discarded a resumable session). Invalid-ID reuse: **NOT_REPRODUCIBLE** | `core.FinishTurn` failed the runtime session for any FAILED turn that did not confirm a native session ID (`turns.go:279` on `ba1992e`). This included a resumed turn that failed before the harness produced any event (a spawn error, or a cancellation before the first event). The next turn then started a new native session and lost context that was still recoverable. A resumed turn that the harness ran and rejected (unknown or invalid ID, an authentication failure reported by the harness) already retired the session, so an invalid ID was not reused. | `de1be8f`: `TurnOutcome.HarnessNotStarted`, set when a resumed turn fails with zero events, exit code 0 and an existing native ID. Such a failure keeps the session resumable; any turn the harness ran and failed still retires it. The staleness rule is extracted to `sessionStale`, and `ResumesSession` exposes the same decision. Retry stays bounded (the persistent pool falls back once to per-turn; a sent turn is never replayed), so no side effect is duplicated. | `TestSessionSurvivesFailuresBeforeTheHarnessRanButNotRejectedResumes`, `TestResumesSessionFollowsTheTurnRule`, existing persistent recovery tests | Harness-reported not-found and authentication failures are not told apart: both conservatively retire the session and the next turn starts new with the full prompt. Native error shapes are **UNVERIFIED**. |
| F2 Eviction concurrency | **ALREADY_FIXED** (confirmed on `ba1992e`, fixed in `b34418b`) | `sessionPool`: a concurrent acquire could replace and stop an in-flight process. An idle timer armed before a reacquire could close the running process. Eviction by session ID could close a replacement process and release its credential. | `b34418b`: `ErrSessionBusy` with no replacement, generation-checked idle timers, instance-scoped eviction, per-ID serialization | `TestSessionPoolConcurrentAcquireStartsOneProcess`, `TestSessionPoolStaleIdleTimerCannotCloseReacquiredProcess`, `TestSessionPoolEvictionIsScopedToTheInstance` under `-race` | Native process behavior under load is **UNVERIFIED**; default OFF. |
| F3 Delta context efficiency | **CONFIRMED** | Every re-review sent `reviewPrompt` plus `reviewDelta`, even to a reviewer resuming the native session that already held the original prompt. `actionableRevision` repeated every earlier round's findings. | `72d5490`: a continued session (decided by `ResumesSession`) gets `reReviewPrompt`: changes since the previous review, findings to re-check and acceptance criteria to confirm. A new session keeps the full prompt with only the latest findings (`latestFindings`), the minimum context it needs. Verification instructions go to both. | `TestReReviewSendsTheMinimumDeltaOnlyToAContinuedSession`, the updated delta test, `TestRound2*` and the `TestRound3*` scenario (asserts a delta-only re-review smaller than the first review) | Prompt bytes shrink deterministically; native token savings are not measured or claimed. If a predicted resume fails natively, that turn fails and retires the session (F1); the retry gets the full prompt. |
| F4 Durable dedup across restart | Provider telemetry: **CONFIRMED**. Request/tool ledger: **NOT_REPRODUCIBLE** | The OTLP event UID includes the parent span, resolved from the ingesting process's memory. After a restart a redelivered span resolves a different parent, so the same UID arrives with different content. The store's `ErrConflictingReplay` was counted as a failure and retried: no double count, but a healthy redelivery was reported as loss. Ledger request/tool events are emitted only by the process running the turn. A restarted process never reprocesses a finished turn's stream, and identical replays deduplicate by UID. | `ed75f1c`: `ErrConflictingReplay` moves to `models/observability`. The recorder counts a conflict on a provider-only batch (native-harness spans and events, no usage or runtime records) as `Redelivered` and does not retry it. A conflict on a runtime-owned record is still a failure. | `TestConflictingReplayIsLossOnlyForRuntimeRecords`; DuckDB `TestProviderReplayAfterRestartIsStoredOnce` (600 events, restart, three redeliveries: 600 rows, `Redelivered=3`, `Failed=0`); existing `TestNativeRequestAndToolEventsAreDurablyIdempotent` (reopen) | A redelivered provider record keeps its first-seen parent. Native export and redelivery behavior are **UNVERIFIED**. |
| F5 Settings consistency | Persistent copy: **ALREADY_FIXED** (confirmed on `ba1992e`, fixed in `901b818`). LEAN copy: **NOT_REPRODUCIBLE** | On `ba1992e` Settings said persistent processes "apply to Claude only", while Claude stream-json and Codex app-server were both implemented. LEAN copy, runtime and docs already agreed: no flag suppresses native skills or configured MCP servers, and LEAN scopes knowledge for Claude only. | `901b818` corrects the persistent copy and records why an opt-in is declined. No change was needed for LEAN, defaults (`NATIVE`, `MANIFEST_FIRST`, persistent `OFF`) or persistence. No migration was edited. | `TestPersistentTurnNamesWhyAnOptInIsDeclined`, `TestDesktopSettingsTypedPersistenceAcrossReopen`; frontend typecheck and build; UI E2E stored settings `{"nativeProfile":"NATIVE","knowledgeLoading":"MANIFEST_FIRST","persistentSessions":"OFF"}` | The UI was not exercised under a native run. |

## M1 commits since the review baseline `ba1992e`

| Commit | Change |
| --- | --- |
| `3889ade` | Stop losing execution telemetry in DuckDB: allowlist the request, tool, summary, model, effort, review, budget and configuration keys the runtime emits; sanitize configuration metadata; run execution tests against real DuckDB in CI. `ba1992e` lost 52 fragments in a healthy run. |
| `a735b2b` | `Span.EventOnce`: request and tool events keyed by provider ID; trace-store UID uniqueness is the durable dedup boundary. |
| `dd88de2` | Reasoning effort on the agent profile: one validation (`models/team.ValidateEffort`), actionable registry error, SQLite read tolerant of older rows, Team UI and bindings. |
| `b34418b` | Effort to the harness (`--effort`, `model_reasoning_effort`), preflight rejection, configured/requested/effective effort on runs and traces; shared persistent session lifecycle; Codex notification identity; decode-once events; exact bounded request/tool dedup; bounded context meter; native compaction observed. |
| `901b818` | A declined persistent-session opt-in is a recorded FALLBACK with reason; Settings copy corrected. |
| `ceeb829` | Restore the AgentMock build broken by `68d4a82`; CI vets the agentmock tag. |
| `de1be8f` | F1: a resumed turn that failed before the harness ran keeps its native session resumable. |
| `72d5490` | F3: a continued reviewer session receives only the review delta. |
| `ed75f1c` | F4: provider telemetry redelivered after a restart counts as a duplicate, not a failure. |

## M1 engineering findings and fixes

| ID | Finding (evidence) | Fix | Test |
| --- | --- | --- | --- |
| A1 | DuckDB rejected attributes the runtime emits; a healthy run lost 52 fragments and `TestRound2ContextEvidenceSurvivesRealDuckDBWithoutPromptText` failed on `ba1992e` (reproduced on an archive of that commit). CI never ran execution tests against DuckDB. | `3889ade` | `-tags duckdbintegration -run DuckDB ./tests/execution` in CI and the DuckDB workflow |
| A2 | Concurrent acquisition of a busy persistent session replaced and stopped the in-flight process (found by the new race test). | `ErrSessionBusy`, no fallback, process untouched | `TestSessionPoolConcurrentAcquireStartsOneProcess` |
| A3 | An idle timer armed before a reacquisition could close the process now running a turn; eviction by session ID could close a replacement and release its credential. | Generation-checked idle timers; instance-scoped eviction; per-ID serialization (`session_pool.go`) | `TestSessionPoolStaleIdleTimerCannotCloseReacquiredProcess`, `TestSessionPoolEvictionIsScopedToTheInstance` |
| A4 | A changed reasoning effort reused a process launched with the old effort. | Effort in the launch fingerprint | `TestSessionFingerprintIncludesEffort` |
| A5 | Codex app-server notifications were applied without checking thread and turn identity. | Both must match the running turn, else ignored | `TestCodexTurnStateRequiresNotificationIdentity` |
| A6 | Request/tool dedup used 512-entry recent windows: a late replay counted as a new request. Codex's handover added a per-event DuckDB lookup that was never wired. | Exact per-turn digest sets (65,536 IDs, then PARTIAL), dormant tool correlation, keyed `EventOnce`; lookup removed | `TestRequestLedgerRejectsReplayBeyondRecentWindow` (1,500 IDs), `TestRequestLedgerCorrelatesDelayedResultAfterEviction`, `TestRequestLedgerMergesPartialRequestUpdates`, `TestRequestLedgerLargeStreamKeepsMemoryBounded`, `TestEventOnce*`, `TestNativeRequestAndToolEventsAreDurablyIdempotent` (reopen) |
| A7 | The context meter kept unbounded per-turn ID maps and scanned every call per tool result (quadratic). | Bounded digest sets, Read paths held only until their result | `TestContextMeterBookkeepingStaysBounded` |
| A8 | System and Codex item events were parsed separately by several consumers (#84). | `agent.DecodeEvent` fills typed views once | `TestDecodedEventIsSharedAcrossConsumers` (Raw corrupted after decode) |
| A9 | Effort validation was duplicated (registry, adapters, UI) and the registry returned a generic error. | One validator; `AgentEffortUnsupported`; preflight `PREFLIGHT_EFFORT_UNSUPPORTED` before dispatch | `TestValidateEffortFollowsInstalledHarnessContracts`, `TestSaveRefusesUnsupportedEffortWithActionableError`, `TestUnsupportedEffortFailsPreflightBeforeDispatch` |
| A10 | SQLite effort read decoded every profile row's JSON and failed on unexpected types. | `json_type`/`json_extract` in SQL | `TestTeamEffortSurvivesReopenAndUpdates`, `TestTeamEffortToleratesOlderConfigurations` |
| A11 | A persistent opt-in declined for a hard budget cap, an unsupported harness or unreadable settings left no record. Settings said "Claude only". | FALLBACK with `budget_cap`, `harness_unsupported`, `settings_unavailable`; Execution Log entry; copy fixed | `TestPersistentTurnNamesWhyAnOptInIsDeclined`, `TestPersistentSessionsAreNotUsedUnderAHardBudget` |
| A12 | Native compaction was invisible. | Claude `compact_boundary` and Codex `thread/compacted` → `context.compacted` events and `native_compactions` | `TestObservedCompactionRecognizesNativeReports`, `TestRequestToolCompactionAndEffortEvidencePersistInDuckDB` |
| A13 | The AgentMock desktop build did not compile since `68d4a82` (`persistentCodex` missing in the agentmock seam); CI never vetted that tag. | `ceeb829`: mock seam returns nil; CI vets `-tags agentmock` | `go vet -tags agentmock . ./cmd/...` |

Findings A1–A13 were derived from source and tests during M1 engineering. The independent review findings F1–F5 are above.

## Acceptance matrix by phase

| Phase | Status | Evidence and limit |
| --- | --- | --- |
| 1 Effort and model identity | **PASS** (deterministic); native **UNVERIFIED** | Team → SQLite → profile → run binding → adapter flags → Run fields → trace. Empty keeps the native default. Claude CLI 2.1.59 `--effort low\|medium\|high` and Codex 0.161.0 `model_reasoning_effort` are from installed schemas/help, not a native run. Claude reports no effective effort; it stays UNAVAILABLE. |
| 2 Durable request/tool dedup | **PASS** (deterministic) | Exact up to 65,536 IDs per set per turn, then PARTIAL (counted, never presented as exact). Identical replays (retry, restart re-ingest) add no rows. A re-emission with a different timestamp after the turn is PARTIAL is refused by the store as a conflicting replay: counted loss, never a double count. |
| 3 Persistent session lifecycle | **PASS** (protocol simulators, AgentMock); native **UNVERIFIED** | Concurrency, idle race, instance eviction, configuration change, crash before turn (fallback with reason), crash during turn (no replay), shutdown, a pre-harness failure keeping the session resumable (F1). Default OFF. |
| 4 Context and token efficiency | **PARTIAL** | States AVAILABLE/SELECTED/INJECTED/REUSED/READ/SKIPPED audited against `trace.go` and migration 006. A continued reviewer receives only the review delta (F3). Compaction is observed only; capability-based native compaction triggering is not implemented, and bounded recovery is the existing fallback/resume path. Instrumentation list: `experiment-2-readiness.md`. Token effects UNVERIFIED. |
| 5 #84 parsing and usage | **PASS** (deterministic) | Decode once; Claude persistent usage marked unverified and excluded from totals and HARD accounting; Codex app-server per-turn usage from `last` plus `total` deltas matches its schema, native UNVERIFIED; notifications without turn identity ignored. |
| 6 Budget and blockers | **PASS** (deterministic) | HARD fail-closed, Codex rejected under HARD; environment and ambiguity blockers use no review round. Experiment 2 resource-limit policy written (operator protocol, needs owner approval). |
| 7 Verification executor | **BLOCKED** | `internal/verification` has no importer outside its test; production stays disconnected until an isolation backend is approved. |
| 8 Tracer | **PASS** (deterministic) | Unknown renders as an em dash, never zero; identity, effort, compaction and dedup coverage are turn attributes; attributes pass the store's key allowlist and charset (no prompts, paths or secrets). UI not exercised under a native run. |
| 9 Cleanup | **PARTIAL** | Duplicated validation and decode paths removed, Codex's unwired lookup removed, golangci-lint v2.15.0 clean. No repository restructuring; a full affected-path LOC audit was not done. |
| 10 Deterministic acceptance | see the command table | |

## Issues #84–#93

| Issue | Status | Mapping |
| --- | --- | --- |
| #84 Native parsing/boundaries | **PASS** (deterministic) | A8; typed views shared by ledger, meter, observer, model/compaction readers. |
| #85 Session correlation/memory | **PASS** (deterministic); native **UNVERIFIED** | A5, A6, A7, F4; bounded memory with exact replay dedup; provider redelivery after a restart stored once. Native delayed telemetry not observed. |
| #86 Budget accounting | **PASS** (deterministic) | Unchanged fail-closed HARD; persistent decline under HARD recorded (A11). Provider billing UNVERIFIED. |
| #87 Preflight/model/blockers | **PASS** (deterministic) | A9; blocker classification unchanged and audited. |
| #88 Persistent sessions | **PASS** (simulators/AgentMock); native **UNVERIFIED** | A2–A4, A11, F1, F2, F3; default OFF. |
| #89 Knowledge/tool access | **PARTIAL** | Context states correct; token effects of manifest-first and LEAN unmeasured. |
| #90 Runtime verification | **BLOCKED** | Isolation backend approval. |
| #91 Execution tracing | **PASS** (deterministic); native **UNVERIFIED** | A1, A6, A12; DuckDB loss fixed and covered in CI. |
| #92 Cleanup/settings | **PARTIAL** | Settings persistent copy fixed (F5); scoped cleanup only. |
| #93 Final gate/Experiment 2 | **PARTIAL** | Deterministic gate below; Experiment 2 prepared, not run; native acceptance pending authorization. |

## Commands and exit codes

Run on code head `ed75f1c` (macOS arm64, Go 1.26.11, `GOCACHE=/private/tmp/ae-pr83-go-cache`), working directory `app` unless noted, with no uncommitted change under `app`. Logs are local scratch files of this session and are not committed.

| Command | Exit | Note |
| --- | ---: | --- |
| `gofmt -l` (tracked Go files, vendor excluded) | 0 | no output |
| `go mod verify` | 0 | |
| `go build ./...` | 0 | |
| `go vet ./...` | 0 | |
| `go vet -tags integration ./tests/...`; `-tags nativeacceptance ./...`; `-tags duckdbintegration ./internal/store/duckdb ./tests/execution ./tests/integration/duckdb`; `-tags agentmock . ./cmd/...` | 0 | |
| `golangci-lint run --timeout=5m ./...` (v2.15.0 built with Go 1.26.11) | 0 | 0 issues |
| `npm run typecheck && npm run build` (`app/frontend`) | 0 | Vite 500 kB chunk advisory |
| `go test -race -count=1 ./...` | 0 | 38 packages ok; AgentMock execution suite (`tests/execution`, all Round scenarios) 261 s |
| `go test -race -count=1 -tags integration ./tests/... ./internal/handler/... ./internal/service/collaboration/...` | 0 | 14 packages ok |
| `go test -race -count=1 -tags duckdbintegration ./internal/store/duckdb ./tests/integration/duckdb` | 0 | real DuckDB, includes restart redelivery (F4) and reopen replay |
| `go test -race -count=1 -tags duckdbintegration -run DuckDB ./tests/execution` | 0 | zero telemetry loss |
| `wails generate module` then `git diff --exit-code -- frontend/src/wailsjs` | 0 | committed bindings are current |
| `git diff --check ba1992e..HEAD` | 0 | |
| `wails build -skipbindings -s` in an export of `ed75f1c` | 0 | never in `app/build`; binary not launched |
| `AE_KNOWLEDGE_ROOT=<engineering-knowledge main@4a278a7> tests/ui/run.sh <empty dir>` (AgentMock desktop app, `ui-e2e.mjs` + `walk.mjs`) | 143 | The scenario stopped after preflight correctly refused both issues: `PREFLIGHT_GO_VERSION`, because the Codex reviewer's login-shell PATH on this machine selects `/usr/local/go/bin` Go 1.20.2 and the fixture needs Go ≥ 1.22. This is an environment block, not a regression. |
| Same, with `SHELL` set for that process only to a test wrapper that prefixes `/opt/homebrew/bin` (Go 1.25.10) to the login PATH | 0 | 52 PASS, 0 FAIL: live activity, implement→review, revise→re-review, Director acceptance, budget warning, Tracer, reload from SQLite, every screen. No global configuration changed. |

Native acceptance tests stay behind their authorization gates and were not run. They are not counted as passes.

GitHub CI for the exact HEAD is read with `gh pr checks 83` after the push and reported on the PR; this file is not amended after the push to record it.

## Native metrics that remain UNVERIFIED

Effective Claude effort (not reported by the stream); Codex exec effective model; persistent-session usage scope (Claude) and per-turn deltas (Codex app-server); real compaction frequency and `pre_tokens`; cache reuse after resume; provider telemetry `session.id` export; prompt-size effect of LEAN and manifest-first; provider billing versus API-equivalent estimates.

## Blockers needing a Human decision

1. Native acceptance runs (Claude and Codex) and Experiment 2: paid inference, needs explicit authorization and a quota window.
2. Verification isolation backend and command policy (#90).
3. Experiment 2 resource-limit policy for Codex arms (turns, wall-clock, tokens, quota window): needs approval.
4. Merge of PR83 and closing #84–#93: Human review.
5. On this machine a login shell selects `/usr/local/go/bin` Go 1.20.2 ahead of Homebrew Go. Preflight correctly blocks a Codex reviewer on a module requiring Go ≥ 1.22 (`PREFLIGHT_GO_VERSION`). Native acceptance with a Codex reviewer needs the Human Operator to fix the login PATH or to install a newer Go there; this work did not change global configuration.

## Readiness

Deterministic engineering scope, including the F1–F5 fixes, is complete on this head with the limits above. Native acceptance can start once the Human Operator authorizes it; the Experiment 2 run on AEP-07 (AE-007) is prepared in `experiment-2-readiness.md` and also needs that authorization and approval of the Codex resource-limit policy. M1 is **not** accepted: native acceptance, Experiment 2 and the verification isolation decision are open, and #89, #90, #92 and #93 are not fully done. PR83 needs Human review; it was not merged.

## Historical audit records (superseded)

The records below audited earlier revisions and are kept unchanged as evidence. Their statuses and limits are superseded by the current report above.

### Continuation checkpoint (2026-12-05)

Code revision `2f5ed9bfaf06457c3c0ba202d35980d39d8cda47` adds opt-in Codex app-server session transport, corrects unknown-scope and cache-write usage, records precise context states with DuckDB migration 006, and bounds the recent provider telemetry UID cache. The acceptance table below audited an earlier revision and is superseded for these paths by this checkpoint. Persistent mode remains default OFF. No native Claude or Codex inference ran.

| Area | Deterministic status | Evidence and remaining boundary |
| --- | --- | --- |
| Efficiency: Claude persistent sessions | UNVERIFIED | Existing AgentMock reuse/recovery tests pass; native CLI 2.1.59 protocol and usage scope require owner-authorized acceptance. |
| Efficiency: Codex persistent sessions | UNVERIFIED | `codex_session_test.go` protocol simulator covers process reuse, resume after crash, interrupt, failed turn, per-turn token deltas and model response. Native app-server turn behavior remains untested. |
| Efficiency: knowledge, LEAN, handoff and output limits | COMPLETED (deterministic) | Existing manifest-first, delta handoff and bounded runtime-owned output tests passed in the full suite on `68d4a82`; native token effect is unmeasured. |
| Reliability: model and usage | UNVERIFIED | Claude init and Codex app-server response are recorded only when reported; Codex exec remains UNAVAILABLE. Cache writes leave uncached input unknown. Native identity, effort and billing remain open. |
| Reliability: budget | COMPLETED (deterministic) | Existing HARD and coverage tests passed on `68d4a82`; reported-only estimates are not total-spend guarantees. |
| Reliability: production verification | BLOCKED | Offline executor exists; no owner-approved isolation backend and command policy. It remains disconnected. |
| Observability: context states | COMPLETED (deterministic) | Migration 006 preserves old rows and records AVAILABLE, SELECTED, INJECTED, REUSED, READ and SKIPPED. DuckDB integration tests cover upgrade, replay and invalid states. |
| Observability: provider telemetry UID replay | COMPLETED (deterministic) | `TestProviderReplayBeyondRecentUIDWindowUsesDurableDedup` persists 600 events, replays the first, and reads exactly 600. Recent UID memory stays at or below 512. |
| Observability: request ledger replay and other telemetry | INCOMPLETE | Claude request/tool tombstones still expire after 512 IDs; a very late replay may be counted as a new request. Delayed session-only attribution remains unresolved without exact correlation. Do not treat #85 as accepted. |

The remaining actionable implementation gaps include native compaction capability handling, full requested/effective reasoning-effort evidence, runtime-observed blocker classification, durable request/tool replay beyond 512 IDs, and the rest of #84 parsing consolidation. This checkpoint does not claim M1 acceptance or Experiment 2 readiness for execution. The historical table below remains useful for the earlier criteria and tests, but its #88/#89 descriptions are stale after this continuation.

Checks on code revision `2f5ed9b` (macOS arm64, Go 1.26.11; `GOCACHE=/private/tmp/ae-pr83-go-cache`):

| Command and directory | Exit | Evidence |
| --- | ---: | --- |
| `go vet ./...` (`app`) | 0 | Current source tree; no diagnostics |
| `go test -race -count=1 ./...` (`app`) | 0 | `/private/tmp/pr83-2f5ed9b-race.log`; includes AgentMock full flow (254.069s), SQLite migration and recovery, and protocol simulator tests |
| `npm run typecheck` (`app/frontend`) | 0 | TypeScript compiler |
| `npm run build` (`app/frontend`) | 0 | `/private/tmp/pr83-2f5ed9b-frontend.log`; Vite 500 KB advisory |
| `go test -race -count=1 -tags duckdbintegration ./internal/store/duckdb ./tests/integration/duckdb` (`app`) | 0 | `/private/tmp/pr83-2f5ed9b-duckdb.log`; includes v5-to-v6 migration and >512 UID replay |
| `wails build -skipbindings -s -m -nosyncgomod -nopackage` (`app`) | 0 | `/private/tmp/pr83-2f5ed9b-wails.log`; build artifact `app/build/bin/AgenticEngineering`, not launched |

The full race suite passed on this code revision. Native acceptance tests requiring explicit authorization and optional real database/knowledge inputs were skipped by their existing gates; they are not presented as passes. Exact-head CI must be checked after pushing the report commit.

Date: 2026-12-05. Branch: `feat/v2-runtime-efficiency-observability`. Audited pre-report HEAD: `ee2a3b0f49c851182cfed6c73a8545a5da81cd87` (scoped fix commits `5209dedb`, `1312ece3`; concurrent UI/structure commits are preserved). Approved knowledge contract: `engineering-knowledge/main@4a278a7f1ee2d0ec195b18419e8b12e7e23eda75` (`manifest.json` and applicable Go, testing, delivery, security and autonomy standards). The local knowledge checkout was not changed.

This audit used code, tests, CI and sanitized fixtures. It did not run Claude or Codex inference, modify the owner database or application, change global harness settings, merge PR83 or close issues. `PASS` means the stated deterministic criterion has evidence; it never implies native acceptance. `PARTIAL` means only some required behavior is evidenced. `FAIL` means source contradicts the criterion. `UNVERIFIED` means the required observation was not made.

### Issues #84–#93: each acceptance criterion

Each issue has three criteria: AC1 is its behavior-specific criterion; AC2 requires repository and approved-knowledge compliance, reuse, and removal of confirmed obsolete code; AC3 requires exact-head evidence and disclosed blockers. The second and third criteria do not certify an incomplete AC1.

| Issue | AC1 | AC2 | AC3 | Code, test evidence and limit |
| --- | --- | --- | --- | --- |
| #84 Native parsing/boundaries | **PARTIAL** | **PASS** (scoped paths) | **PASS** | `app/internal/external/agent/{requests,observe,telemetry}.go` and `app/internal/service/issues/workflow.go` share one normalized Claude message and block decode per event across the request ledger, context meter and action observer. `TestDecodedClaudeMessageIsSharedAcrossConsumers` and the full agent suite pass. System init model and Codex item shapes remain capability-specific; a complete repository parsing consolidation and dependency-direction audit were outside this scoped fix. |
| #85 Session correlation/memory | **PARTIAL** | **PASS** (scoped paths) | **PASS** | `app/internal/service/tracing/{recorder,ingest}.go` rejects session-only fallback after a second binding and refuses to override an unknown W3C trace ID. OTLP tests cover immediate, duplicate, delayed ambiguous and exact-context events. `app/internal/external/agent/requests.go` and `issues/trace.go` submit request/tool events for persistence incrementally, retain a rolling request and up to 512 pending tools, and mark evicted call correlation `UNAVAILABLE`; 1,200-request and 600-tool fixtures pass. Recorder loss remains observable, and exact duplicate suppression for a replay older than the bounded 512-ID window is not proven. Native delayed telemetry is unverified. |
| #86 Budget accounting | **PASS** (deterministic) | **PASS** | **PASS** | `app/internal/service/issues/budget.go` stops HARD turns on partial/unavailable cost, unreadable settings or spend, and Codex's absent cost/native dollar cap. `REPORTED_ONLY` never claims total provider spend; unavailable evidence carries guarantee `NONE`. `budget_test.go`, `hard_budget*_test.go` and the >500-turn SQLite aggregation test cover partial coverage, unavailable pricing, persistence failure, retry and warn-only behavior. Provider billing remains unverified. |
| #87 Preflight/model/blockers | **PASS** | **PASS** | **PASS** | `app/tests/execution/{preflight_probe,effective_model,review_blocked}_test.go`, `app/internal/external/agent/model_test.go`; exact model parsing avoids substring matches, and invalid preflight stops before dispatch. Codex effective model remains `UNAVAILABLE` when its stream names none. |
| #88 Persistent sessions/delta | **PASS** (AgentMock) | **PASS** | **PASS** | `app/internal/external/agent/claude_session_test.go`, `app/tests/execution/persistent_sessions_test.go`, `workflow.go:reviewDelta`; covers reuse, crash, idle cleanup, interruption and changed launch configuration. Native CLI 2.1.59 compatibility and persistent usage are **UNVERIFIED**; feature remains default `OFF`. |
| #89 Knowledge/tool access | **PARTIAL** | **PASS** | **PASS** | `docs/v2/evidence/bootstrap-payload-audit-2026-12-04.json`, `app/internal/service/issues/context_builder.go`, `app/internal/service/core/messages.go`, `app/tests/core/core_test.go` show manifest selection and bounded message pages. Native tool output remains outside runtime control; global `AGENTS.md` inheritance and native token effects are unverified. LEAN preserves native skills and MCP. |
| #90 Runtime verification | **PARTIAL** | **PASS** | **PASS** | `app/internal/verification/{executor.go,executor_test.go}` rejects unapproved argv and stale HEAD and persists exit/digest evidence; `app/internal/service/issues/verification.go` rejects unobserved reviewer commands. No approved isolation backend or production wiring exists. The prototype is not a security sandbox and does not prove production false-pass rejection. |
| #91 Execution tracing | **PARTIAL** | **PASS** | **PASS** | `app/internal/handler/otlp/ingest_test.go`, `app/tests/execution/{request_realtime,request_trace,scenario_duckdb}_test.go`, `app/frontend/src/observability/Tracer.tsx` cover fixture correlation, realtime events and replay. Reused session-only telemetry now stays uncorrelated. Native telemetry export/correlation and UI interaction under a native run remain unverified. |
| #92 Cleanup/settings | **FAIL** | **PARTIAL** | **PASS** | No complete affected-path symbol/LOC/largest-function audit or Settings-section refactor was performed. Diff from `935fbe8` through audited code changes about 2,058 production, 1,496 test, 8 generated and 312 docs lines (adds plus deletes, path-based classification); this is not a full LOC inventory. Existing contracts and migrations were preserved. Broad cleanup was outside this finalization request. |
| #93 Final gate/Experiment 2 | **PASS** (deterministic) | **PARTIAL** | **PARTIAL** | Local deterministic checks are recorded below; exact-head CI is pending after the report commit. Experiment 2 and native inference are pending owner authorization. #84/#85 and #92 retain disclosed limits. Historical AEP-07 snapshots and evidence were not changed. |

### Correctness review

- **Budget:** store aggregation removes the 500-turn truncation. HARD stops when settings, persisted spend or cost coverage cannot support a limit; it also rejects Codex turns before dispatch because that adapter reports no cost and offers no native dollar cap. Cost evidence is `REPORTED_ONLY`, never guaranteed total provider spend (`budget.go`).
- **Correlation:** a known W3C trace ID takes precedence; an unknown one is not replaced by a session hint. A reused session has ambiguous turn ownership, so session-only records remain uncorrelated and counted. Request records are compacted after trace emission; unmatched tools are capped at 512 with an explicit unresolved marker, and late results keep `UNAVAILABLE` correlation (`recorder.go`, `ingest.go`, `requests.go`, `trace.go`). Recorder queue/persistence loss is observable; old duplicate replay beyond the bounded recent-ID window is a remaining limit.
- **Model identity:** Claude init model is observed and compared by structured identity; Codex exec does not expose an effective model, so it stays `UNAVAILABLE` (`agent/model.go`, `app/tests/execution/effective_model_test.go`).
- **Execution boundaries:** production reviewer verification requires observed success; the offline executor verifies HEAD before/after but executes a permitted command without an approved isolation backend. It is not wired into production (`verification/executor.go`, `issues/verification.go`).

### Verification and CI

Checks were executed on macOS arm64 with Go 1.26.11. `GOCACHE=/private/tmp/ae-pr83-go-cache`; localhost tests used the necessary environment permission. The full race suite ran in the clean checkout at `98d5382a14bbb24ababb14b93290fad49027762b`; `git diff --exit-code 98d5382 ee2a3b0 -- 'app/**/*.go'` returned 0, proving the Go source is identical at the audited pre-report HEAD. Vet and DuckDB ran from the `98d5382` archive. Frontend and Wails were rerun from an exact `ee2a3b0` archive at `/private/tmp/pr83-ee2a3b0-f22cCe` after concurrent frontend commits. No native inference was started.

| Command | Exit | Evidence |
| --- | ---: | --- |
| `npm run typecheck` (`app/frontend`) | 0 | Exact code export frontend type check |
| `npm run build` (`app/frontend`) | 0 | `ee2a3b0` export production bundle; `/private/tmp/pr83-ee2a3b0-frontend.log`; Vite's 500 KB chunk advisory remains |
| `go vet ./...` (`app`) | 0 | Exact code export default Go packages |
| `go test -race -count=1 ./...` (`app`) | 0 | Full Go suite on identical Go source, including all AgentMock execution scenarios (273.400s), SQLite migration and recovery; `/private/tmp/pr83-98d5382-race.log` |
| `go test -race -count=1 -tags duckdbintegration ./internal/store/duckdb ./tests/integration/duckdb` (`app`) | 0 | Exact code export DuckDB integration |
| `wails build -skipbindings -s -m -nosyncgomod -nopackage` (`app`) | 0 | `ee2a3b0` macOS arm64 build at `/private/tmp/pr83-ee2a3b0-f22cCe/app/build/bin/AgenticEngineering`; log `/private/tmp/pr83-ee2a3b0-wails.log`; not launched. DuckDB linker emitted weak-symbol advisories. |

SQLite upgrade tests from schemas 011, 021, 023, 024 and 025 to latest include migration 027/028/029 compatibility and run in the full race suite; `app/tests/recovery` also passed there. An earlier read-only immutable query of the owner database showed schema 29; no owner database was changed in this audit. This request did not inspect or restart the owner process.

CI for the final report commit: pending push and exact-head `gh pr checks 83`. PR: https://github.com/anvh2/agentic-engineering/pull/83 . Previous checks for `093751b` passed but do not certify this revision.

Expected skips in the default suite: native acceptance requires explicit authorization (`app/tests/execution/execution_test.go`); optional real-database copy (`AE_MIGRATE_COPY`), real knowledge checkout audits (`AE_AUDIT_KNOWLEDGE_ROOT`, `AE_KNOWLEDGE_ROOT`), and the stand-in harness helper are skipped when their inputs are absent. The symlink test skips only where symlinks are unavailable. These were not presented as passes.

### Human review blockers

1. Decide an actual isolation backend and owner command policy before connecting production verification. The offline executor cannot be accepted as isolated verification.
2. Review #85's remaining native delayed-telemetry and replay-beyond-window limits. Session-only records after a reused binding are intentionally unresolved; the recorder remains best effort and reports persistence loss.
3. Review incomplete #84 repository-wide parsing consolidation and #92 cleanup/Settings work as separate scoped changes if still required; this fix did not start an architectural refactor.
4. Native persistent Claude 2.1.59 protocol, per-turn versus cumulative usage, Codex persistent app-server, resume cache-miss cause and global `AGENTS.md` inheritance remain unverified. Experiment 2 has not run and no measured native token saving is claimed.

Do not merge PR83 or close #84–#93 before Human review.

## Final edge cases (2026-12-05, after `97a82df`)

These results supersede the F1 and F4 rows above where they differ. Code head: `49ec38b`. The documentation commit after it changes no code.

| Edge case | Verdict | Root cause | Fix | Test evidence | Remaining limitations |
| --- | --- | --- | --- | --- | --- |
| Session failure classification | **CONFIRMED** | `HarnessNotStarted` inferred "never started" from zero events and exit code 0, but a process can start, act and exit before writing anything. | `b39fe31`: the session is kept only on runtime evidence that the turn never reached a native process: not dispatched, `agent.ErrNotStarted` (process start failed), or `ErrSessionBusy`. Any other unconfirmed failure retires the session, so a turn that may have run is never resumed as if it had not. A sent turn is never replayed. | `TestSessionSurvivesFailuresBeforeTheHarnessRanButNotRejectedResumes`, extended with a started-then-silent failure that must retire the session; persistent and execution tests (`-race`) | `SESSION_NOT_FOUND` and authentication failures are **not** distinguished: no native error shape is verified, and matching unverified CLI text would not be reliable evidence. Both retire the session conservatively. Native verification is required. |
| Telemetry conflicting replay | **CONFIRMED** | `ed75f1c` counted every provider `ErrConflictingReplay` as a redelivery. The store keeps one checksum per UID over content plus resolved parent, so a post-restart redelivery cannot be told apart from a genuinely conflicting payload. | `49ec38b`: identical replays are still deduplicated silently. Every conflict is counted as `Stats.ConflictingReplays` and recorded in `LastError`. It is not retried, not counted as loss, and the first stored row is kept. | `TestConflictingReplayIsLossOnlyForRuntimeRecords` (anomaly counted, `LastError` set; runtime conflict still a failure); DuckDB `TestProviderReplayAfterRestartIsStoredOnce` (600 rows, 3 conflicts visible, no loss) | A legitimate post-restart redelivery whose parent cannot be re-resolved is reported as an anomaly, not proven legitimate. Separating the two would need a parent-independent content checksum (a schema change) and was not done. |

Checks run: targeted `go test -race` for `internal/service/collaboration`, `internal/external/agent`, `internal/service/tracing` and `tests/execution` (persistent and session cases); DuckDB `-tags duckdbintegration -run ProviderReplay`; `go build ./...`; `go vet` and golangci-lint on the changed packages (0 issues). The full suite is left to CI. No native inference ran.

## Workspace lifecycle fix (2026-12-05, found by the AEP-08 smoke attempt)

| Item | Detail |
| --- | --- |
| Symptom | AEP-08 attempt 1: the assignee run succeeded, delivery was rejected ("no change in any linked repository"), the execution went `FAILED`, and Start fresh answered `IssueWorkspaceBusy`. |
| Check that refused | `verifyIdle` (`issues/leases.go`) takes a non-blocking `flock` on each earlier worktree's `agentic-engineering.lock`. |
| Root cause | A persistent native process inherits the lease descriptors at launch (`cmd.ExtraFiles`), and the `flock` belongs to the shared file description. After a turn the process idles in the session pool for `DefaultSessionIdle` (5 minutes). Nothing outside the pool called `Evict`, so a failed or stopped execution kept its idle process, and its lock, until the timer expired. No in-memory ownership was stale. Live check: no process held either AEP-08 lock about 8 minutes after the failure. |
| Fix | `Runner.ReleaseSessions` evicts the processes and revokes their credentials (synchronous, bounded by the harness grace). The issues service records each execution's runtime session IDs and calls it (1) in `work()` when the run ends with an error or cancellation, **before** `running` is cleared and the phase becomes retryable, and (2) in `Stop` before an in-review, failed or interrupted result becomes `STOPPED`. A successful run waiting in review keeps its processes. |
| Safety | Start fresh stays refused (`AlreadyRunning`) until eviction has finished, so it cannot observe a held lease. Active executions are untouched. Native sessions stay resumable: the next turn starts a new process with `--resume`. `verifyIdle` is unchanged, with no force-unlock. Earlier worktrees, runs and evidence are kept. |
| Test | `TestFreshStartAfterRejectedDeliveryReleasesPersistentSessions` (AgentMock, a spy that duplicates the inherited lease descriptors): fails without the fix, passes with it under `-race`. |
| Not verified | Native process behavior on eviction (default-off feature, AgentMock only). `Stop` evicts while holding the service lock, bounded by the grace period. |
