# M1 final hardening: evidence index (2026-12-03)

> **Historical** (dated 2026-12-03). Kept as evidence; may not match `master`. Current docs: [map](../../README.md).

Scope: audit fixes A01 to A07, scenario-driven AgentMock (C), context evidence (D), Tracer completeness (E) and the non-native acceptance rounds (F). **Native Claude/Codex inference invocations: 0.** Every result below is unit, integration or AgentMock evidence. N01 to N08, B01 to B05 native and authenticated native E2E are unverified, and M1 is **not** fully accepted. No token or cost saving is claimed.

## Telemetry pipeline (A01 to A04)

| Area | Behavior | Evidence |
| --- | --- | --- |
| Receiver and ingestion (A01) | `cmd/observability.go` starts an authenticated loopback OTLP receiver (Bearer token, 2 MiB cap, 4 decode slots, protobuf only). `tracing.Ingestor` normalizes logs/spans, correlates by the W3C trace and span IDs the runtime exported as `TRACEPARENT`, dedups through the attempt, and stores NATIVE_HARNESS spans/events with an allowlisted attribute policy. Metrics are counted, not stored. Provider token figures stay event attributes and never reach the usage ledger (no double count) | `internal/handler/otlp/ingest_test.go`, `tests/integration/duckdb/otlp_integration_test.go` |
| Offered providers | Claude only. **Codex is deliberately not offered a telemetry target**: its leased `ae-otel-<nonce>` profile exists, but wiring it into live runs needs native evidence | `cmd/observability_test.go` |
| Shutdown (A02) | Recorder `Close(ctx)` cancels the writer on expiry, waits a 2 s grace and returns `ErrWriterRunning` if a sink call is still running. The DB stays open in that case, so nothing writes after close | `tracing/recorder_test.go` |
| Flush and coverage (A03) | `Stats`: submitted, persisted, dropped, failed, abandoned, retried, pending, queued. `Flush` returns `*IncompleteError` once for loss no earlier `Flush` reported. A `telemetry.loss` event is persisted. The Tracer shows `completeness` COMPLETE, PARTIAL or UNAVAILABLE with reasons, and a pipeline state ACTIVE, DEGRADED or UNAVAILABLE | `tracer/service_test.go`, `tests/execution/telemetry_resilience_test.go` |
| Failure isolation (A04) | A rejected, unstageable or uncleanable telemetry configuration is reported as `TurnResult.TelemetryDegraded` and the turn still runs. A rejected configuration is never passed to the child. Store failure and a full queue drop telemetry, never the execution | `internal/external/agent/telemetry_degraded_test.go`, Round 7 |

## Codex profile recovery (A05)

Ownership leases, discovery of unlocked candidates and guarded removal (`RemoveConfirmedCodexOrphan`, exclusive lease plus independently established absence of native users) exist and are tested with mock subprocesses. **Startup deletion stays disabled.** Deletion based only on PID, prefix or age is not implemented anywhere. C02 is not claimed verified.

## CI and build (A06)

- The DuckDB integration workflow used `macos-14`. All 30 recorded runs were cancelled and the macOS job ended one second after start with no runner assigned, so it never produced a result. It now uses `macos-latest`, the label the CI workflow already runs on. This is confirmed only by the next CI run on the pushed head.
- `ci.yml` additionally vets and runs the DuckDB/OTLP integration tests with `-tags duckdbintegration` and builds the production desktop app (`wails build -skipbindings`, then removes `build/bin`).
- Production `wails build` ran on macOS arm64 in this isolated worktree (`app/build` of the owner's checkout was not touched): success in 17 s. The app was **not launched**.
- Local `golangci-lint` is built with Go 1.25 and cannot load this module (Go 1.26.11), so lint ran only in CI.

## Context evidence (D) and measurements (A07)

Per-turn evidence is recorded by `internal/service/issues/trace.go` as measured metadata only: bootstrap bytes with action INJECTED on a new native session and SELECTED ("reused, not resent") on resume, per-part PROMPT components with sha256, bytes and estimated tokens, and turn attributes `injected_bootstrap_bytes`, `prompt_bytes`, `context_fingerprint`. The preview span no longer claims injection, so the same bootstrap bytes are not counted twice. **Prompt and instruction text are never persisted.** Only AgentMock tests hold full synthetic payloads in memory.

Estimated tokens are `(bytes + 3) / 4`, a byte-based estimate and not a provider count.

| Scenario (AgentMock, `tests/execution/efficiency_test.go`) | Turns | New sessions | Delivered bytes (est. tokens) | Resend-everything counterfactual bytes (est. tokens) |
| --- | --- | --- | --- | --- |
| round2-revision | 4 | 2 | 7,571 (~1,893) | 10,876 (~2,719) |
| round4-knowledge | 2 | 2 | 6,339 (~1,585) | 6,785 (~1,697) |

The counterfactual is a model, not a measured alternative implementation: it resends the bootstrap on every turn and injects every discoverable document body. The test asserts only that delivered context stays below it, as a regression guard. It is not evidence of provider token savings. The knowledge-only baseline (bootstrap and index bytes per role) stays in `m1-context-efficiency-and-tracer.md`.

## Scenario-driven AgentMock (C)

`app/tests/helpers/scenario` runs JSON fixtures (`scenario/v1`) through the real workflow. The simulated agent validates what its turn actually received (instructions, prompt, criteria, unread messages, evidence paths) and fails fast on missing context. Reviewer verdicts derive from inspecting the files, findings gate the fix, usage is per-invocation (Claude) or session-cumulative (Codex), and knowledge reads come from actual tool invocations. Violation kinds: `missing_context` (fatal), `duplicate_bootstrap`, `forbidden_context`, `irrelevant_knowledge`, `oversized_context`.

| Round | Test | Notes |
| --- | --- | --- |
| 1 simple task | `TestRound1SimpleAutonomousTask` | one implementation and one review turn |
| 2 review and revision | `TestRound2ReviewAndRevision` | reviewer finds the seeded defect by inspection |
| 3 multi-session handoff | `TestRound3MultiSessionHandoffCarriesFindingsNotTranscripts` | own session per duty, no bootstrap resend, no foreign transcript, compact prompt |
| 4 knowledge-driven | `TestRound4KnowledgeDrivenEngineering` | selected, available, injected and actually read stay distinct |
| 5 verification follow-up | `TestRound5TargetedVerificationFollowUp` | follow-up carries only unestablished criteria |
| 6 stop/resume/retry | `TestStopKeepsPartialWorkAndRetryResumes`, `fresh_test.go` | existing coverage |
| 7 telemetry resilience | `TestRound7*` | broken store and full queue |
| 8 efficiency regression | `TestRound8ContextEfficiencyIsMeasuredAndNotRegressed` | table above |
| 9 crash recovery | `tests/recovery` `TestAbruptTerminationRecovery` | SIGKILLs a helper process in a temp dir, never the owner's app |
| D/E with real DuckDB | `TestRound2ContextEvidenceSurvivesRealDuckDBWithoutPromptText` (tag `duckdbintegration`) | bootstrap INJECTED/reused counts match sessions, fingerprints differ, usage totals equal the fixture and are labelled simulated, no prompt line is stored |

Negative controls: `scenario/check_test.go` (11) and `tests/execution/scenario_negative_test.go` (2 end to end) prove the checker fails on a missing criterion, a duplicated bootstrap, forbidden or irrelevant knowledge and oversized context.

Provider usage replay (Claude per invocation, Codex cumulative, cache, reasoning, duplicates, resume, interrupted) is covered by `internal/external/agent/{claude,codex}_test.go`, `internal/service/core/usage_test.go` and `TestClaudeIncreasingInvocationUsageSurvivesResume`. The fixtures there are synthetic. **ARC-10 stays open**: it needs sanitized replay from real native evidence.

## Tracer UI (E)

The approved screen is reused. It now shows a notice when the pipeline is DEGRADED or UNAVAILABLE and when an attempt is PARTIAL, naming the reasons and stating that absent figures are unknown, not zero. Wails bindings were regenerated with `wails generate module`. `npm run typecheck` and `npm run build` pass. The UI E2E script (`tests/ui`) was **not** re-run on this head.

## Audit items (B)

| Item | State |
| --- | --- |
| OWN-08 | `tests/ui/owner-acceptance.mjs` polls the phase for up to 20 s after Accept instead of a fixed 1.5 s read. It needs the owner's mock-built app, so it was **not re-run** |
| E2E-10 | Passes in an isolated process (Round 9) |
| AC04/AC05 | Targeted follow-up verified by Round 5 and the existing finalization tests |
| DB-15 | Audit only, no rewrite: **not implemented, decision still open** (SQLite coordination tables keep public text IDs embedded in tokens, evidence paths and run snapshots) |
| ARC-10 | **Open**, needs real native evidence |

## Verification run on this head

`gofmt -l` clean; `go vet ./...` plus `-tags nativeacceptance ./tests/...` and `-tags duckdbintegration ./...`; `go build ./...`; `go test -race -count=1 ./...`; `go test -race -tags integration ./tests/...`; `go test -race -tags duckdbintegration ./internal/store/duckdb ./tests/integration/duckdb ./tests/execution`: all pass. Frontend typecheck and build pass. Production `wails build` passes (not launched). Not run: golangci-lint, govulncheck and gitleaks locally (CI), `tests/ui` E2E, any native harness.

## Owner-app acceptance on the final head (2026-12-03, AgentMock, no native inference)

With the owner's go-ahead, `wails dev -tags agentmock -nosyncgomod -skipbindings` was started from the main checkout at `2ab68b3` (no other app process was running; port 34115). `tests/ui/owner-acceptance.mjs` then created project **`m1-mock-final` ("Mock Final Hardening (AgentMock)", prefix `M1F`)** in the owner's data directory through the Wails bridge and the board, on fresh disposable repos in `~/.ae-acceptance/2026-12-03/repos-final`. No database was edited. Pre-run copies are in `~/.ae-acceptance/2026-12-03/db-backups-final/`; screenshots are in `shots-final/`; logs are `owner-run-final.log` and `wails-final.log`. The earlier project `m1-mock-acceptance` was left untouched. The owner's selected project was restored to `p1`.

| Issue | Issue UID | Trace ID | Attempts | State |
| --- | --- | --- | --- | --- |
| M1F-01 Execution Lifecycle | 0adf5ca1-2b53-45e7-a264-4e738c32a5bb | 3b12aeea050ba1fa808913b683a4729f | 1 | Accepted through the `AcceptIssue` bridge call (see below) |
| M1F-02 Review and Revision [defect] | 23447887-04c0-4a9a-bb37-eb981213db6e | 52de93bb6a5ab563df9335afe840584c | 1 | Accepted by clicking the Accept button in the UI |
| M1F-03 Context Efficiency | a48dbc47-dfbf-4cb0-aa94-5fc69fd20698 | 3fab94ecbd582c63f48f0fdd2f68a0bb | 1 | In Review |
| M1F-04 Execution Tracer | 60fb1324-6c78-4a0c-a12b-2ea4bb168435 | 0fea9bd931cea2a8c132f81d3e3a57b6 | 1 | In Review |
| M1F-05 Attempt Comparison | 1ea5945d-fd91-43ee-822a-c99ba7e1743a | 5d6ae32ef17f9a79a71927477ec29358 | 2 (stopped, then fresh start) | In Review |

Result: **21 of 22 checks passed** in the first run. Read back through `ExecutionTracer.GetExecutionTrace`: every trace is `COMPLETE`; the pipeline is `ACTIVE` (Claude `ENABLED`, Codex `NOT_CONFIGURED`) with 790 persisted fragments and 0 failed or dropped; each trace has 2 bootstrap components INJECTED (one per new session), and M1F-02 additionally 2 SELECTED as reused on the revision and re-review turns; usage is labelled simulated.

The one failure, `OWN-08`, was a **script defect**, not an application one: `click("Accept*")` matched the `<summary>` "Acceptance criteria" before the Accept button, so nothing was accepted. Calling `AcceptIssue` through the bridge on M1F-01 returned ACCEPTED, and after changing the selector to the exact label `Accept`, clicking the button in the UI accepted M1F-02. The fix is in `owner-acceptance.mjs`. A single run of the corrected script was not repeated end to end, so OWN-08 passed only in these two separate steps.

The usage figures shown are simulated and costless; the default AgentMock turns here report no usage, so the Usage tab shows `0/4 usage records`, not a price.

## N01 native retry (2026-12-03, real Claude/Codex, owner-authorized)

AEP-05 (`m1-claude-dev` Claude `sonnet` as Developer, `m1-codex-rev` Codex `gpt-6-sol` as Reviewer, project "Agentic Engineering — M1 Acceptance") was retried from the UI on the normal (non-mock) build. **Result: FAILED again, `the review did not establish every acceptance criterion` (not IN_REVIEW).** Only the Codex reviewer ran in the retry (a review turn and the targeted "complete verification" follow-up); no Claude turn ran. Evidence: `~/.ae-acceptance/2026-12-03/n01/` (`n01-retry.log`, `aep05-execution-after-retry.json`); pre-run DB copy `db-backups-before-n01/`.

Root cause, replayed against `internal/service/issues/verification.go` and the commands each review turn actually ran:

- Criteria AC-4 (go test and race) and AC-5 (frontend tests and build) each need more than one check. The reviewer cited them as one composite command (`cmd1; cmd2`). `reviewCommandPassed` rejects a command containing `;`, `|` or `&`, so those criteria stay UNVERIFIED and the approval is incomplete. This happened in both approvals before the follow-up.
- In the follow-up the reviewer split them correctly, but as **two entries with the same id** (`AC-4` twice, `AC-5` twice), each citing a command that really ran and passed. `verifyCriteria` treats a repeated id as an invalid report and marks every criterion UNVERIFIED, so the issue failed.

So the verification protocol gives a reviewer no valid way to establish a criterion that needs several checks. This is a product defect found by native evidence, not a provider or infrastructure error. Fix applied after the owner asked for it (415fe5e): repeated entries for one criterion are combined, the criterion passes only when every entry passed with evidence and an observed, successful command, and the worst status wins otherwise. Chained commands are still rejected and the reviewer prompt now says to give one entry per command.

Usage of the retry (provider-reported): review turn input 51,402 and cache read 781,312; follow-up input 6,638 and cache read 564,352; no cost estimate reported for Codex.

Tracer for that execution: attempt 2 FAILED, completeness COMPLETE, pipeline ACTIVE, 50 fragments persisted, 0 failed or dropped, bootstrap SELECTED (reused) on both resumed reviewer turns. Provider OTLP `admitted` stayed 0 because no Claude turn ran, so **Claude native telemetry export and `TRACEPARENT` forwarding are still unverified**, and Codex is not offered a target.

## N01b native retry with Haiku (2026-12-03, AEP-06)

AEP-06 ran with Claude `claude-haiku-4-5` as Developer and as Reviewer (owner asked for the cheapest model). Two further product defects surfaced and were fixed before and after it:

1. **Preflight in a fresh isolated worktree** (e4beaff): `environment.preflight` failed because `node_modules` is gitignored and absent in a new worktree; Node resolves it from the repository above. `dependenciesInstalled` now walks the parents. Test: `TestDependenciesAreFoundInTheRepositoryAboveAnIsolatedWorktree`. The user only saw the generic "issue execution failed" message; the cause was found by reproducing the check in a test.
2. **Observed command matching** (this change): the Haiku reviewer ran `cd <worktree> && npm test 2>&1` because a two-repository task needs `cd`, then cited `npm test`. The gate compared the strings exactly, so AC-2, AC-3 and AC-5 stayed UNVERIFIED and the issue failed (`the review did not establish every acceptance criterion`) although implement, review and the follow-up all ran and the checks passed. A leading `cd <dir> &&` and a trailing `2>&1` are now ignored on both sides; any other chaining, a command substitution in the directory, or `cd` alone still does not match. Limitation, stated plainly: the directory is not checked against the reviewer's worktrees.

Result of the Haiku run itself: **FAILED** (implement SUCCEEDED, review APPROVED, follow-up APPROVED, 72 observed actions). Replaying its recorded citations against the new matching shows every command criterion would now be established; this is a replay, not a new native run. The reviewer also cited `N/A` and a chained `git log; git diff` for non-command criteria, which only need evidence and are unaffected. Usage (provider-reported, all haiku-4-5): implement 6,279 input / 634,789 cache read; review 4,612 / 269,089; follow-up 3,249 / 133,293. No cost is reported.

Evidence: `~/.ae-acceptance/2026-12-03/n01/` (`n01b-haiku.log`, `n01b-retry.log`, `aep06-execution-after-retry.json`). Claude native telemetry export for this run has not been inspected yet, so it remains unverified. A third native run has not been done.

## Not done in this pass

- Native Claude/Codex runs (N01 to N08, B01 to B05 native): 0 invocations, unverified.
- Rounds 1 to 9 as scripted fixtures ran as automated tests in temp directories. On the owner's app only the five-issue `owner-acceptance.mjs` flow was run, not each scenario fixture.
