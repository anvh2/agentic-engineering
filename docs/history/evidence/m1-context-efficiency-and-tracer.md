# M1 closeout: context and token efficiency, and the Execution Tracer

> **Historical** (dated 2026-12-03). Kept as evidence; may not match `master`. Current docs: [map](../../README.md).

- **Branch / PR:** `feat/v2-m1-runtime-hardening`, PR #82 (draft), tracking issue #78. Do not merge; do not start M2.
- **Written:** 2026-12-03. Evidence here is limited to what was run. **No native Claude or Codex inference was run** for this work, so nothing below is a native token, cost or savings claim.

Evidence classes: **mock** (AgentMock, scripted), **unit/integration** (Go tests, DuckDB integration), **build**, **native** (authenticated Claude/Codex; none here).

## 1. Context and token efficiency principles

1. **Minimum sufficient context.** Send what the next turn needs to act correctly, no more. Prefer a compact index plus on-demand reads to injecting documents.
2. **Role, language and assignment scope.** Bootstrap is the engineering DNA, the matching role and the applicable standards within the 24 KB body budget. Skills, references, profiles, guides and lessons are on demand and scoped; never inject every assigned document.
3. **Phase awareness.** A revision turn carries the reviewer's findings and the delta, not the transcript. Verification carries the criteria and commands. A compatible resumed native session does not get the bootstrap resent (fingerprint compatible).
4. **Measure before claiming.** Selected, available, injected and observed tool reads are separate facts. An available document is not a read document. Byte counts are estimates; provider usage is the only token authority.
5. **Unknown is not zero.** Usage and cost are nullable end to end. A missing figure renders as unknown, never `0`.
6. **Usage semantics are explicit per provider.** Claude usage is per invocation (`result.modelUsage` invocation totals, normalization version 3); Codex usage is cumulative per thread and is differenced. Aggregates across turns are not a context-window size and not subscription quota. Replays and resumes must not double count (unique per span and provider request).
7. **Cost is labelled.** Reported (provider) vs estimated (API-equivalent) vs unavailable. Scripted AgentMock usage is flagged simulated and is never provider billing.
8. **Observation is deterministic.** The efficiency observer reads files and tool outputs; no LLM polls another LLM.
9. **No savings claim without a native run.** Mock baselines show composition and plumbing, not provider tokens.

## 2. What exists (verified)

| Item | State | Evidence |
| --- | --- | --- |
| Usage accounting per provider, replay-safe | Implemented | unit tests in `internal/service/core`, `internal/external/agent` |
| Usage visibility in Tracer (uncached, cache read, cache creation, output, reasoning; coverage; simulated flag) | Implemented | tracer service tests, UI typecheck/build, UI acceptance (mock) |
| Deterministic environment preflight (AgentMock vs native requirements) | Implemented (salvaged `environment.go`) | `environment_test.go` |
| Context telemetry on the tracer (bootstrap, prompt, tool/MCP bytes, knowledge reads) | Implemented as span/context records | `tests/execution/tracing_test.go` (duckdbintegration) |
| Task-aware knowledge selection | Implemented; on-demand `quality` capability is phase aware | `knowledge/select_test.go` |
| Phase-aware turn context | Implemented in workflow prompts; bootstrap not resent for compatible resume | `tests/execution` |
| MCP response efficiency (objective projection) | Implemented | `mcp/objective_projection_test.go` |
| Deterministic observer, benchmark preparation | Implemented, prepare-only | `tests/efficiency/test_*.py`, run in CI |

### Deterministic context baseline (no inference)

`tests/efficiency/measure` builds the knowledge context with no model and no application database. Against `engineering-knowledge` `origin/main`:

| Role | Bootstrap bytes | Index bytes | Estimated tokens | Selected |
| --- | --- | --- | --- | --- |
| Developer | 8,955 | 3,185 | 3,035 | ENGINEERING, developer role, autonomy, general, security |
| Reviewer | 8,688 | 3,427 | 3,029 | ENGINEERING, reviewer role, autonomy, general, security |

Phase (implement, review, revise, verify) does **not** change this selection when only the role's mandatory bootstrap applies; phase changes the on-demand `quality` capability and the per-turn prompt. Estimated tokens are byte-based estimates, not provider tokens. This is a baseline, not a saving.

## 3. Gate for M1-19 (context and token efficiency)

M1-19 stays **partial** until the following are met. Items 1 to 4 are met by mock/unit evidence; 5 to 7 need owner-approved native runs.

1. Provider usage is stored with explicit semantics, nullable, replay-safe. **Met (unit).**
2. Selected, available, injected and read are traced separately. **Met (integration).**
3. Context preflight is deterministic and separates AgentMock from native requirements. **Met (unit).**
4. Benchmarks B01 to B05 are reproducible and prepared without launching a native CLI. **Met (prepare-only).**
5. Native benchmark runs B01 to B05 for standalone, current and optimized configurations, one run each, no automatic retry. **Not run; requires owner approval.**
6. Native usage reconciles with the SQLite ledger and the Tracer. **Not run.**
7. Savings, if any, are reported with provider-reported tokens only. **Not claimable.**

## 4. Compact native-integration scope proposal (not applied)

Goal: let a native Claude or Codex turn use the project's MCP tools and skills without changing user-global configuration.

- **Project-scoped MCP.** Claude: a per-run `--mcp-config` file under the run's cache directory pointing at the loopback MCP endpoint. Codex: a per-run profile `ae-otel-<nonce>` with a lease file (already implemented) carrying only the MCP server and OTLP settings.
- **Project-scoped skills.** Materialize the selected skills into the run's worktree cache directory and reference them by path in the bootstrap index; do not write `~/.claude`, `~/.codex` or global npm packages.
- **No global change.** The ACP adapters used by Chat are global npm packages and need the owner's separate confirmation.
- **Cleanup.** Per-run files are removed with the run; orphaned Codex profiles are only removed through the guarded path in section 6.
- **Approval boundary.** Enabling any of this against the native CLIs is a native run and needs the owner's explicit approval first.

## 5. Execution Tracer status

| Block | State |
| --- | --- |
| B1 to B3 schema, identity, privacy | Implemented (DuckDB, immutable rows, replay fingerprints, attribute allowlist) |
| B4 append-only outcomes | Implemented (migration 005): spans and traces finalize through outcomes |
| B5 crash recovery | Reconciliation implemented: startup resolves unfinalized traces from authoritative SQLite phase |
| B6 correlation and dedup | Implemented: deterministic IDs, idempotent start, resume across processes |
| B7 async persistence | Implemented: bounded queue, single writer, merge per trace, bounded retry, drops counted, flush on close; telemetry failure never fails an execution |
| B8 runtime instrumentation | Implemented for execution, run, preparation, context, agent, review, revision, verification, delivery and model spans. No fabricated provider spans |
| B9 usage/cost normalization | Implemented: integer micro-USD, nullable, simulated flag for AgentMock |
| B10 query API and Wails bindings | Implemented: `ExecutionTracer.GetExecutionTrace(issueId, attempt)` |
| B11 E2E via AgentMock | Implemented in `tests/execution/tracing_test.go` and `tests/ui/ui-e2e.mjs` |

The Tracer screen now reads only persisted data. The fixture is a development-only preview and is excluded from production builds.

## 6. Codex profile crash recovery (C02)

Implemented and tested with mock subprocesses: ownership lease per profile, discovery of unlocked candidates, and guarded removal (`RemoveConfirmedCodexOrphan`) that requires an exclusive lease plus an independently established absence of native users, never prefix, PID or age alone.

**Intentionally not wired to startup.** No automatic caller is installed because native child liveness cannot be established reliably without observing a real native run. Recovery candidates are discovered and reported, never deleted automatically. This remains a **blocked-by-native-evidence** item.

## 7. Reconciliation with the final handoff (`handoff-m1-final-to-codex.md`)

| Item | State at this head | Evidence class |
| --- | --- | --- |
| CI on the exact head | Checked on the final pushed SHA; see the final report | CI |
| N01 to N08 native acceptance | **Not run, blocked on owner approval.** N01 evidence from 2026-12-02 stays as recorded | none new |
| OBS-01 trace propagation | **Implemented.** The AGENT span's W3C `traceparent` is exported to the native child as `TRACEPARENT` and `AE_TRACE_ID` (only when well formed). The trace ID is the attempt's deterministic 32-hex trace ID and no schema change was needed. Whether a native CLI forwards it to its own tools is **unverified** | unit |
| DB-15 integer keys plus `uid` for coordination tables | **Not implemented, decision still open.** The DuckDB observability store already uses internal BIGINT ids with public UIDs; the SQLite coordination tables keep public text IDs because tokens, evidence paths and the UI embed them | decision |
| ARC-10 two native event decoders | **Open.** Needs sanitized replay fixtures from real native evidence, which needs native runs | blocked |
| E2E-10 recovery after abrupt termination | Reconcile-on-startup covers traces; app-level `kill -9` recovery runs only in an isolated instance | integration |
| Tracer UI over persisted data | **Done** (this pass), asserted by `E2E-TRC` in `tests/ui/ui-e2e.mjs` | mock UI |
| `.worktrees/m1-remaining` (`app/cmd/e2e.go`, `execfixture`) | Not cherry-picked. The needed `execfixture` option (`Options.Tracer`) was re-implemented on this branch; `e2e.go` is superseded by `tests/ui` and `tests/execution`. The worktree is untouched | n/a |

## 8. Known limits

- Owner-app acceptance with AgentMock ran **after the owner approved a restart** of their `wails dev` with `-tags agentmock` against their own data directory (section 9). The owner's app stays a mock build until they restart it normally. Scripted agents only; no native inference.
- Native gates (N01 to N08, B01 to B05 native) are unverified.

## 9. Owner-app AgentMock acceptance (2026-12-03, mock evidence)

Method: with the owner's approval their `wails dev` was stopped and restarted from the canonical checkout with `-tags agentmock`, same data directory. `tests/ui/owner-acceptance.mjs` then added a project and five issues through the Wails bridge, started them by dragging cards on the board, stopped and freshly restarted one, and the Director accepted one through the UI. No database was edited directly. A pre-run copy of both stores is in `~/.ae-acceptance/2026-12-03/db-backups/` (outside Git, mode 0600). The earlier owner data (project `p1`, agents, AEP issues) was not modified; the selected project was restored to `p1`.

| Issue | Issue UID | Trace ID | Attempts | Outcome |
| --- | --- | --- | --- | --- |
| M1A-01 Execution Lifecycle | 111a80ef-f0e8-421a-9c6b-101ad01f0e51 | edc79058537a38728e97f5cd6e41ef7a | 1 | Accepted by the Director in the UI |
| M1A-02 Review and Revision (defect) | f746d3fc-dec4-4886-825a-93d0ea375e27 | 156630c669ae4a4c0d36a2e8f5cc4f1e | 1 | 2 reviews, 1 revision, In Review |
| M1A-03 Context Efficiency | 649b1917-7c9d-4cc1-89e9-76b073757007 | d7924b58008c49d9059321a4c614f353 | 1 | In Review |
| M1A-04 Execution Tracer | f720b0df-69d7-4f64-9476-838781974613 | 3a36cf5875c4c9aa4797554a07218591 | 1 | In Review |
| M1A-05 Attempt Comparison | 09c52af0-0e37-41ae-995f-6fd7ac05762e | 14a675e5d5bc8c5054062d6a2e98a4e3 | 2 (stopped, then fresh start) | In Review |

Screenshots: `~/.ae-acceptance/2026-12-03/shots/` (`owner-*.png`). Result: 21 of 22 checks passed on the first run; the one failure (`OWN-08`) was the script reading the phase 1.5 s after clicking Accept, and the UI Accept itself succeeded (phase ACCEPTED) on retry; the script now polls. Usage shown is simulated and costless; no price is shown for it.
