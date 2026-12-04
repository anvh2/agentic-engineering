# PR83 final acceptance audit

Date: 2026-12-05. Branch: `feat/v2-runtime-efficiency-observability`. Audited code revision: `093751bcbcf4d4543b77719772d005d263344535`. Approved knowledge contract: `engineering-knowledge/main@4a278a7f1ee2d0ec195b18419e8b12e7e23eda75` (`manifest.json` and applicable Go, testing, delivery, security and autonomy standards). The local knowledge checkout was not changed.

This audit used code, tests, CI and sanitized fixtures. It did not run Claude or Codex inference, modify the owner database or application, change global harness settings, merge PR83 or close issues. `PASS` means the stated deterministic criterion has evidence; it never implies native acceptance. `PARTIAL` means only some required behavior is evidenced. `FAIL` means source contradicts the criterion. `UNVERIFIED` means the required observation was not made.

## Issues #84–#93: each acceptance criterion

Each issue has three criteria: AC1 is its behavior-specific criterion; AC2 requires repository and approved-knowledge compliance, reuse, and removal of confirmed obsolete code; AC3 requires exact-head evidence and disclosed blockers. The second and third criteria do not certify an incomplete AC1.

| Issue | AC1 | AC2 | AC3 | Code, test evidence and limit |
| --- | --- | --- | --- | --- |
| #84 Native parsing/boundaries | **PARTIAL** | **PARTIAL** | **PASS** | `app/internal/external/agent/{requests,model,observe}.go`, `app/internal/service/issues/{workflow,trace}.go`; `app/tests/execution/request_trace_test.go` and lifecycle scenarios pass. `RequestLedger.Observe` still decodes raw events separately; no removal of all duplicate parsing paths or dependency-direction proof. |
| #85 Session correlation/memory | **FAIL** | **PARTIAL** | **PASS** | `app/internal/service/tracing/recorder.go:607` binds a session to the latest turn, so a delayed record with only a session ID can be assigned to the wrong turn. `app/internal/external/agent/requests.go:62` retains every request and tool for a long stream without a cap. OTLP tests cover immediate correlation and dedup, not delayed ambiguous attribution or ledger retention. The recorder queue is bounded, but that does not bound this ledger. |
| #86 Budget accounting | **PARTIAL** | **PASS** | **PASS** | `app/internal/service/issues/budget.go` uses `ObjectiveSpend` rather than a 500-turn page and fails closed on unreadable HARD settings/spend. `app/internal/store/sqlite/spend_test.go` covers more than 500 turns; `app/tests/execution/hard_budget*` covers stop, retry, warn and unmeasurable spend. Partial reported coverage can proceed under HARD with `REPORTED_ONLY`; the limit is logged but cannot guarantee total spend. |
| #87 Preflight/model/blockers | **PASS** | **PASS** | **PASS** | `app/tests/execution/{preflight_probe,effective_model,review_blocked}_test.go`, `app/internal/external/agent/model_test.go`; exact model parsing avoids substring matches, and invalid preflight stops before dispatch. Codex effective model remains `UNAVAILABLE` when its stream names none. |
| #88 Persistent sessions/delta | **PASS** (AgentMock) | **PASS** | **PASS** | `app/internal/external/agent/claude_session_test.go`, `app/tests/execution/persistent_sessions_test.go`, `workflow.go:reviewDelta`; covers reuse, crash, idle cleanup, interruption and changed launch configuration. Native CLI 2.1.59 compatibility and persistent usage are **UNVERIFIED**; feature remains default `OFF`. |
| #89 Knowledge/tool access | **PARTIAL** | **PASS** | **PASS** | `docs/v2/evidence/bootstrap-payload-audit-2026-12-04.json`, `app/internal/service/issues/context_builder.go`, `app/internal/service/core/messages.go`, `app/tests/core/core_test.go` show manifest selection and bounded message pages. Native tool output remains outside runtime control; global `AGENTS.md` inheritance and native token effects are unverified. LEAN preserves native skills and MCP. |
| #90 Runtime verification | **PARTIAL** | **PASS** | **PASS** | `app/internal/verification/{executor.go,executor_test.go}` rejects unapproved argv and stale HEAD and persists exit/digest evidence; `app/internal/service/issues/verification.go` rejects unobserved reviewer commands. No approved isolation backend or production wiring exists. The prototype is not a security sandbox and does not prove production false-pass rejection. |
| #91 Execution tracing | **PARTIAL** | **PASS** | **PASS** | `app/internal/handler/otlp/ingest_test.go`, `app/tests/execution/{request_realtime,request_trace,scenario_duckdb}_test.go`, `app/frontend/src/observability/Tracer.tsx` cover fixture correlation, realtime events and replay. Native telemetry export/correlation and dedicated UI interaction under a native run remain unverified; ambiguous session events have the #85 limit. |
| #92 Cleanup/settings | **FAIL** | **PARTIAL** | **PASS** | No complete affected-path symbol/LOC/largest-function audit or Settings-section refactor was performed. Diff from `935fbe8` through audited code changes about 2,058 production, 1,496 test, 8 generated and 312 docs lines (adds plus deletes, path-based classification); this is not a full LOC inventory. Existing contracts and migrations were preserved. Broad cleanup was outside this finalization request. |
| #93 Final gate/Experiment 2 | **PASS** (deterministic) | **PARTIAL** | **PASS** | Exact-head local checks and all three PR CI checks pass (below); migration/recovery fixtures pass. Experiment 2 and native inference are pending owner authorization. Confirmed obsolete paths were not comprehensively removed (#84/#92). Historical AEP-07 snapshots and evidence were not changed. |

## Correctness review

- **Budget:** store aggregation removes the 500-turn truncation. Unreadable HARD settings or spend stop the next turn. With partial cost coverage, HARD protects only the reported estimate and cannot be treated as a full cap (`budget.go:88,141`).
- **Correlation:** W3C trace ID takes precedence. Session-only telemetry is attached to the latest binding; delayed records across resumed turns are ambiguous and may be misattributed (`recorder.go:607`). Session bindings are bounded to 256 entries, but request/tool ledger memory is not bounded (`requests.go:62`).
- **Model identity:** Claude init model is observed and compared by structured identity; Codex exec does not expose an effective model, so it stays `UNAVAILABLE` (`agent/model.go`, `app/tests/execution/effective_model_test.go`).
- **Execution boundaries:** production reviewer verification requires observed success; the offline executor verifies HEAD before/after but executes a permitted command without an approved isolation backend. It is not wired into production (`verification/executor.go`, `issues/verification.go`).

## Verification and CI

Checks for code revision `093751b` were executed on macOS arm64 with local Go 1.26.11. `GOCACHE` was set under `/private/tmp` because the default cache was unavailable in the sandbox. Local loopback tests used the necessary environment permission. No native inference was started.

| Command | Exit | Evidence |
| --- | ---: | --- |
| `npm run typecheck` (`app/frontend`) | 0 | Frontend type check |
| `npm run build` (`app/frontend`) | 0 | Production frontend bundle |
| `go vet ./...` (`app`) | 0 | Default Go packages |
| `go test -race -count=1 ./...` (`app`) | 0 | Full Go suite, including AgentMock and recovery; local log `/private/tmp/pr83-final-race.log` |
| `go test -race -count=1 ./tests/execution` (`app`) | 0 | Full AgentMock execution scenarios |
| `go test -race -count=1 -tags duckdbintegration ./internal/store/duckdb ./tests/integration/duckdb` (`app`) | 0 | DuckDB integration |
| `wails build -skipbindings -s -m -nosyncgomod -nopackage` | 0 | macOS production build in a temporary `git archive` export, not launched; local log `/private/tmp/pr83-final-wails.log` |

SQLite upgrade tests from schemas 011, 021, 023, 024 and 025 to latest include migration 027/028/029 compatibility and run in the full race suite; `app/tests/recovery` also passed there. An earlier read-only immutable query of the owner database showed schema 29; no owner database was changed in this audit. This request did not inspect or restart the owner process.

CI for `093751b`: `Project checks` **PASS** (18m26s), `integration (macos-latest)` **PASS** (1m45s), `integration (ubuntu-latest)` **PASS** (1m53s). PR: https://github.com/anvh2/agentic-engineering/pull/83 .

Expected skips in the default suite: native acceptance requires explicit authorization (`app/tests/execution/execution_test.go`); optional real-database copy (`AE_MIGRATE_COPY`), real knowledge checkout audits (`AE_AUDIT_KNOWLEDGE_ROOT`, `AE_KNOWLEDGE_ROOT`), and the stand-in harness helper are skipped when their inputs are absent. The symlink test skips only where symlinks are unavailable. These were not presented as passes.

## Human review blockers

1. Decide an actual isolation backend and owner command policy before connecting production verification. The offline executor cannot be accepted as isolated verification.
2. Decide whether #85's ambiguous delayed session telemetry and unbounded request ledger must be fixed before PR83 acceptance. Current trace coverage is partial.
3. Review incomplete #84 parsing consolidation and #92 cleanup/Settings work as separate scoped changes if still required; this finalization did not start an architectural refactor.
4. Native persistent Claude 2.1.59 protocol, per-turn versus cumulative usage, Codex persistent app-server, resume cache-miss cause and global `AGENTS.md` inheritance remain unverified. Experiment 2 has not run and no measured native token saving is claimed.

Do not merge PR83 or close #84–#93 before Human review.
