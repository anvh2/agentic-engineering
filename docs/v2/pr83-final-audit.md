# PR83 final acceptance audit

## Continuation checkpoint (2026-12-05)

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

## Issues #84–#93: each acceptance criterion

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

## Correctness review

- **Budget:** store aggregation removes the 500-turn truncation. HARD stops when settings, persisted spend or cost coverage cannot support a limit; it also rejects Codex turns before dispatch because that adapter reports no cost and offers no native dollar cap. Cost evidence is `REPORTED_ONLY`, never guaranteed total provider spend (`budget.go`).
- **Correlation:** a known W3C trace ID takes precedence; an unknown one is not replaced by a session hint. A reused session has ambiguous turn ownership, so session-only records remain uncorrelated and counted. Request records are compacted after trace emission; unmatched tools are capped at 512 with an explicit unresolved marker, and late results keep `UNAVAILABLE` correlation (`recorder.go`, `ingest.go`, `requests.go`, `trace.go`). Recorder queue/persistence loss is observable; old duplicate replay beyond the bounded recent-ID window is a remaining limit.
- **Model identity:** Claude init model is observed and compared by structured identity; Codex exec does not expose an effective model, so it stays `UNAVAILABLE` (`agent/model.go`, `app/tests/execution/effective_model_test.go`).
- **Execution boundaries:** production reviewer verification requires observed success; the offline executor verifies HEAD before/after but executes a permitted command without an approved isolation backend. It is not wired into production (`verification/executor.go`, `issues/verification.go`).

## Verification and CI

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

## Human review blockers

1. Decide an actual isolation backend and owner command policy before connecting production verification. The offline executor cannot be accepted as isolated verification.
2. Review #85's remaining native delayed-telemetry and replay-beyond-window limits. Session-only records after a reused binding are intentionally unresolved; the recorder remains best effort and reports persistence loss.
3. Review incomplete #84 repository-wide parsing consolidation and #92 cleanup/Settings work as separate scoped changes if still required; this fix did not start an architectural refactor.
4. Native persistent Claude 2.1.59 protocol, per-turn versus cumulative usage, Codex persistent app-server, resume cache-miss cause and global `AGENTS.md` inheritance remain unverified. Experiment 2 has not run and no measured native token saving is claimed.

Do not merge PR83 or close #84–#93 before Human review.
