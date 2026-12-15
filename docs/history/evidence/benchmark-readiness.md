# Benchmark readiness: AEP-08 smoke test and AEP-07 benchmark

> **Historical** (dated 2026-12-05). Kept as evidence; may not match `master`. Current docs: [map](../../README.md).

Audit only, 2026-12-05. No native inference, no AEP-07 or AEP-08 run, no change to the owner database, running application, global configuration or worktrees. The owner SQLite database was opened with `mode=ro`; the owner DuckDB file was not opened. Previous audits and the full test suite were not repeated; `pr83-final-audit.md` is the code baseline.

## Verdict

- **AEP-08: CONDITIONAL GO.** Everything it needs is configured. It starts only on the Director's explicit authorization of paid native inference (blocker B1).
- **AEP-07: NO-GO until B1 to B4 are closed.** B2 and B3 can be closed only by the Director or the AEP-08 result.

## Verified build identity and configuration

| Item | Observed | Source |
| --- | --- | --- |
| Code head | `ff3a806`, branch `feat/v2-runtime-efficiency-observability`, tree clean, equal to `origin` | `git` |
| Code change since the audited `ed75f1c` | 6 files: `launch.go`, `collaboration/runner.go`, `tracing/recorder.go` and their tests | `git diff --stat` |
| Exact-head CI (PR #83, draft, open) | `Project checks`, `DuckDB integration` (ubuntu, macOS): all SUCCESS | `gh pr view 83` |
| Running app | pid 70859, started 12:03 by `wails dev` (pid 70488); binary mtime 12:03, after the 11:36 HEAD commits | `ps`, file mtime |
| App build flags | `-tags=dev,devtools`, `-gcflags="all=-N -l"`, Go 1.26.11, **no `vcs.*` stamp** (`mod ... (devel)`) | `go version -m` |
| Go via login shell | `zsh -lc` resolves `/opt/homebrew/bin/go` first: 1.26.11 inside `app/`; `/usr/local/go/bin/go` 1.20.2 is second on PATH | `zsh -lc 'which -a go'` |
| `app/go.mod` | `go 1.26.11` | `go.mod` |
| Native CLIs | Claude Code 2.1.59, Codex CLI 0.161.0 (the versions the capability evidence names); `harness_settings` is empty, so discovery is automatic | `zsh -lc`, SQLite |
| Owner SQLite schema | version 29 | `schema_migrations` |
| Settings | `NATIVE`, `MANIFEST_FIRST`, persistent sessions **ON**, budget enforcement **WARN**, budget 0 (none) | `desktop_settings` |
| Agents in use | Developer `andrew`: Claude, `sonnet`, effort `high`. Reviewer `matthew`: Codex, `gpt-5.6-luna`, effort `high`. Lead `alex`: Claude, `haiku`, no effort. Seven `m1-*` agents are INACTIVE | `agents` |
| Issues | AEP-08 = issue 19, `TODO`, no execution row. AEP-07 = issue 18, execution `FAILED` at attempt 12 ("review rounds are exhausted"). Both: assignee `andrew`, reviewer `matthew`, `ISOLATED`, `NO_COMMITS`, project `p1`, repository `r1` (this checkout) | `issues`, `executions` |
| Review-round limit | `defaultMaxReviewRounds = 3`; nothing overrides it (`MaxReviewRounds` is set only in `service.go`) | source |

## Checklist

### 1. Runtime readiness

| Check | Status | Evidence and limit |
| --- | --- | --- |
| Exact-head CI | **PASS** | Three checks green on `ff3a806` |
| Running app matches HEAD | **UNVERIFIED** | Circumstantial only: the tree was clean, `wails dev` rebuilt at 12:03, after the last commit. The binary has no commit stamp, so equality cannot be proven. Its traces will record an unstamped build (F-16) |
| Go 1.26.11 through the login shell | **PASS** | `zsh -lc` in `app/` prints 1.26.11. The preflight probes inside the module with the reviewer's login PATH. A `zsh -lc 'go version'` from the repository root printed 1.25.10, so the module directory matters. The `PREFLIGHT_GO_VERSION` block seen earlier is gone |
| Execution preflight accepts the Go version | **UNVERIFIED** | Not run: it runs as part of AEP-08 dispatch, and a dry preflight would start execution |
| App is a release-like build | **FAIL (non-blocking)** | A debug build with `-N -l` and devtools. Wall-clock latencies are not comparable to a release build. Token counts are unaffected |

### 2. Configuration

| Check | Status | Evidence and limit |
| --- | --- | --- |
| `NATIVE`, `MANIFEST_FIRST`, persistent ON, `WARN` | **PASS** | `desktop_settings` row |
| Persisted models and effort | **PASS** (persisted) | `sonnet`/`high` and `gpt-5.6-luna`/`high` in `agents` |
| `gpt-5.6-luna` is a model Codex 0.161.0 accepts | **UNVERIFIED** | Needs a native call; preflight checks only effort support. Claude `--effort high` and Codex `model_reasoning_effort` are from installed help, not a run |
| Review-round limit | **PASS** | 3, from source. AEP-08 needs 2 reviews |
| Resource-limit policy for Codex | **FAIL** | `experiment-2-readiness.md` says it needs owner approval before the first paid arm, and that no limit is enforced for Codex under `WARN`. No approval is recorded |
| Persistent ON versus the written protocol | **FAIL (decision)** | The protocol keeps baseline arms OFF. The owner has it ON on purpose for AEP-08. Claude persistent usage is excluded from totals and HARD accounting (usage scope unverified), so the Developer's token total is incomplete while ON |

### 3. Benchmark isolation

| Check | Status | Evidence and limit |
| --- | --- | --- |
| AEP-08 is read-only by task | **PARTIAL** | The issue asks for a report and one revision only, and has `NO_COMMITS` plus `ISOLATED` worktrees. Nothing prevents a native agent from editing, so the post-run check below is the evidence |
| AEP-08 has no prior state | **PASS** | No `executions` row for issue 19 |
| Start Fresh resets state | **PASS** (deterministic) | `freshExecution` builds new worktrees, objective and native sessions, and restarts review rounds. Tests: `TestFreshStartContinuesAnExhaustedIssue`, `TestRetryAfterExhaustedReviewRoundsGetsFreshRounds`, `TestFreshStartWaitsForASurvivingProcess`. Not exercised natively |
| Earlier attempts and evidence preserved | **PASS** | Earlier worktrees, runs and evidence are kept by design. 9 `ae-aep-07-*` worktrees and `.bak` databases are still present |
| Baseline `HEAD` holds no previous solution | **PASS** | `acpclient/` and `service/chat/` are identical between `16d3f85` and `HEAD`; `git log 16d3f85..HEAD` for those paths is empty |
| Baseline pinned by `experiment-2-readiness.md` (`fe3cf17`) | **FAIL** | `fe3cf17` is the previous attempt's snapshot: +229 lines over `16d3f85` in `pool.go`, `pool_test.go`, `chat/service.go`. `1d4cd23` is the same kind of snapshot. Neither is an ancestor of `HEAD`. Do not use either as a baseline |
| Fresh worktree resolves to `HEAD` | **UNVERIFIED** | Inferred from `repository r1` being the current checkout and the dirty-checkout refusal test. The `snapshotCommit` of the new attempt must be read after dispatch |
| 30 `ACTIVE` session rows | **UNVERIFIED** | Rows from earlier attempts. No `claude` or `codex` process of AE is running now (`ps`). Whether they are stale rows is not proven |

### 4. Metrics integrity

| Check | Status | Evidence and limit |
| --- | --- | --- |
| Session, turn, request and execution correlation | **PASS** (deterministic) | Phase 3 and #85 in `pr83-final-audit.md`. Native telemetry `session.id` export is UNVERIFIED |
| Token and cache accounting | **PASS** (deterministic); native **UNVERIFIED** | Claude persistent usage scope and Codex app-server per-turn deltas are unconfirmed |
| Model identity | **PASS** (deterministic) for Claude (`init` model); Codex exec stays `UNAVAILABLE` unless the app-server transport reports it | |
| Effort provenance | **PASS** (deterministic) | `configured_effort`, `requested_effort`, `effective_effort`, `effort_check`. Claude never reports an effective effort |
| DuckDB persistence and dedup | **PASS** (deterministic, real DuckDB in CI) | `uid` is `UNIQUE` on every table. Conflicting replays are counted as an anomaly, not as loss |
| Anomaly reporting | **PARTIAL** | A legitimate post-restart redelivery is indistinguishable from a conflicting payload, and both count as `ConflictingReplays` |
| Owner `observability.duckdb` health | **UNVERIFIED** | Not opened: the app holds it. Its WAL (11:03) is older than the app start (12:03) |

Metrics that cannot be verified independently of AE: provider billing (cost is an API-equivalent estimate; Codex reports none), effective Claude effort, the Codex exec effective model, Claude persistent-session token scope, compaction `pre_tokens`, cache reuse after resume, and wall-clock under a debug build.

## Remaining blockers

| ID | Blocker | Owner |
| --- | --- | --- |
| B1 | Explicit authorization and a quota window for paid Claude and Codex inference | Director |
| B2 | Approve the Codex resource-limit policy (turns, wall-clock, tokens, quota window) for AEP-07 | Director |
| B3 | Decide how AEP-07 handles persistent ON. Either run AEP-07 OFF, or accept an incomplete Claude token total until AEP-08 shows the usage scope | Director |
| B4 | Correct the baseline in `experiment-2-readiness.md` from `fe3cf17` to the frozen `HEAD`, and do not commit on this branch between AEP-08 and AEP-07 | Director and engineer |
| N1 | Running app is an unstamped debug build, so equality with HEAD is unproven. A stamped `wails build` binary would fix it. Restarting needs the owner | Owner (non-blocking) |
| N2 | The Current Checkout workspace issue is recorded as non-blocking, as instructed. The repository `r1` is the working checkout, and the dirty-checkout refusal protects it | None |
| N3 | Verification isolation (#90) and PR83 merge stay with Human review | Human |

## Execution procedure (after authorization)

AEP-08, once:

1. Record before: the CLI quota, `git rev-parse HEAD`, `zsh -lc 'cd app && go version'`, and `Q1` below.
2. In the app, start AEP-08 (issue 19) with Run. Do not use Start Fresh: there is no earlier attempt.
3. Expect 4 turns (Developer, Reviewer with one revision request, Developer, Reviewer approval) and 2 native sessions reused on turns 3 and 4.
4. After it ends, run `Q1` to `Q6` and the source check: `git -C <each .worktrees/ae-aep-08-*> status --porcelain` must be empty and `git diff --stat <snapshotCommit>` must be empty.
5. Score each AEP-08 acceptance criterion from `Q2` to `Q5`, not from the agents' text. Stop on any environment failure and classify it from the Execution Log.

AEP-07, only after B1 to B4 and a passing AEP-08:

1. Confirm `git status` is clean and `HEAD` equals the recorded commit. Read `Q1` again to take a baseline row count.
2. In the issue view choose Start fresh (it asks for confirmation). Do not Retry: Retry keeps the exhausted worktrees and messages.
3. After dispatch read `snapshotCommit` of attempt 13 and confirm it equals `HEAD`; abort if it is `fe3cf17`, `1d4cd23` or any `Agentic Engineering snapshot` commit.
4. Do not stop the app or edit the checkout during the run. The Execution trace uses `execution_uid` plus `attempt` (attempt 13 onward), so earlier attempts stay separate.
5. After it ends run `Q1` to `Q6`, filtered to the new attempt. Report values as measured, with their evidence label.

## Read-only reconciliation queries

Run only on copies or with read-only handles, and never against the live DuckDB file while the app holds it. Take a copy with `cp observability.duckdb* <scratch>/` (including the `.wal`), then `duckdb -readonly <copy>`. SQLite: `sqlite3 'file:collaboration.sqlite?mode=ro'`. Replace `:execution` and `:attempt`.

```sql
-- Q1 (SQLite) Execution, turns and sessions for an issue key
SELECT i.issue_key, e.uid AS execution_uid, e.phase,
       json_extract(e.checkpoint,'$.view.attempt') AS attempt,
       p.username, p.model, s.id AS session_id, s.native_session_id, s.state,
       s.binary_version, s.workdir, t.seq, t.trigger, t.state AS turn_state,
       t.exit_code, t.started_at, t.ended_at
FROM issues i
JOIN executions e ON e.issue_id = i.id
JOIN participants p ON p.objective_id = e.objective_id
JOIN sessions s ON s.participant_id = p.id
LEFT JOIN turns t ON t.session_id = s.id
WHERE i.issue_key = 'AEP-08'
ORDER BY t.started_at;

-- Q2 (SQLite) Turn count and sessions per participant (expect 4 turns, 2 sessions for AEP-08)
SELECT p.username, count(DISTINCT s.id) AS sessions, count(t.id) AS turns,
       count(DISTINCT s.native_session_id) AS native_sessions
FROM executions e
JOIN issues i ON i.id = e.issue_id AND i.issue_key = 'AEP-08'
JOIN participants p ON p.objective_id = e.objective_id
JOIN sessions s ON s.participant_id = p.id
LEFT JOIN turns t ON t.session_id = s.id
GROUP BY p.username;

-- Q3 (SQLite) Runtime usage per turn, the independent ledger
SELECT t.id AS turn_id, t.seq, u.provider, u.model, u.uncached_input, u.cache_read,
       u.cache_write, u.output, u.reasoning, u.cost_usd_estimate, u.cost_kind, u.cumulative
FROM usage_records u JOIN turns t ON t.id = u.turn_id
WHERE t.started_at >= :since
ORDER BY t.started_at;

-- Q4 (DuckDB) Trace identity for the run
SELECT t.execution_uid, t.attempt, t.trace_id, t.status, t.started_at, t.ended_at
FROM traces t WHERE t.issue_uid = :issue_uid ORDER BY t.attempt;

-- Q5 (DuckDB) Per-turn model and effort provenance
SELECT s.name, s.attributes->>'requested_model' AS requested_model,
       s.attributes->>'effective_model' AS effective_model, s.attributes->>'model_check' AS model_check,
       s.attributes->>'configured_effort' AS configured_effort,
       s.attributes->>'requested_effort' AS requested_effort,
       s.attributes->>'effective_effort' AS effective_effort,
       s.attributes->>'effort_check' AS effort_check,
       s.attributes->>'requests_observed' AS requests_observed,
       s.attributes->>'native_id_dedup' AS native_id_dedup,
       s.attributes->>'native_compactions' AS native_compactions,
       s.attributes->>'resumed' AS resumed,
       s.attributes->>'first_request_cache_state' AS first_request_cache_state,
       s.attributes->>'resume_cache_cold' AS resume_cache_cold
FROM spans s JOIN traces t ON t.id = s.trace_id
WHERE t.execution_uid = :execution AND t.attempt = :attempt AND s.name = 'agent.turn'
ORDER BY s.started_at;

-- Q6 (DuckDB) Token totals per model: trace ledger versus Q3
SELECT u.model, count(*) AS records, sum(u.uncached_input_tokens) AS uncached_input,
       sum(u.cache_read_tokens) AS cache_read, sum(u.cache_creation_tokens) AS cache_write,
       sum(u.output_tokens) AS output, sum(u.reasoning_tokens) AS reasoning,
       sum(u.cost_microusd) / 1e6 AS cost_usd, any_value(u.cost_kind) AS cost_kind,
       count(*) FILTER (WHERE u.uncached_input_tokens IS NULL) AS unknown_input
FROM usage_records u JOIN traces t ON t.id = u.trace_id
WHERE t.execution_uid = :execution AND t.attempt = :attempt
GROUP BY u.model;

-- Q7 (DuckDB) Duplicates and orphans: every result must be 0 rows
SELECT 'dup_event_uid' AS check_name, uid FROM span_events GROUP BY uid HAVING count(*) > 1
UNION ALL SELECT 'dup_usage_request', provider_request_id FROM usage_records
  WHERE provider_request_id IS NOT NULL GROUP BY provider_request_id, span_id HAVING count(*) > 1
UNION ALL SELECT 'usage_without_span', u.uid FROM usage_records u LEFT JOIN spans s ON s.id = u.span_id WHERE s.id IS NULL
UNION ALL SELECT 'turn_without_outcome', s.uid FROM spans s JOIN traces t ON t.id = s.trace_id
  LEFT JOIN span_outcomes o ON o.span_id = s.id
  WHERE s.name = 'agent.turn' AND o.id IS NULL AND t.status <> 'RUNNING';

-- Q8 (DuckDB) Context actions: injected versus reused, per component
SELECT component_key, kind, coalesce(action_v2, action) AS action, count(*) AS n,
       sum(content_bytes) AS bytes, sum(estimated_tokens) AS est_tokens
FROM context_components c JOIN traces t ON t.id = c.trace_id
WHERE t.execution_uid = :execution AND t.attempt = :attempt
GROUP BY ALL ORDER BY bytes DESC;

-- Q9 (DuckDB) Configuration and budget snapshot at start
SELECT c.fingerprint, c.metadata, c.captured_at FROM configuration_snapshots c
JOIN traces t ON t.id = c.trace_id WHERE t.execution_uid = :execution AND t.attempt = :attempt;
SELECT b.coverage_status, b.known_spend_microusd, b.limit_microusd
FROM budget_snapshots b JOIN traces t ON t.id = b.trace_id
WHERE t.execution_uid = :execution AND t.attempt = :attempt;
```

Reconcile: Q6 totals against Q3 per model (a difference is a loss, and Claude persistent usage may be absent from both by design). Q2 against the acceptance counts. Q7 must be empty. The recorder's `Redelivered`, `ConflictingReplays` and `Failed` counters come from the in-app ingest stats, not from these tables. Turn spans are `kind = 'AGENT'`, `name = 'agent.turn'` (`workflow.go:754`); the attribute names come from `trace.go` `runIdentity` and `validate.go`. The queries were not executed against real data: inspect the first returned row before trusting any aggregate.

## Metrics verification matrix (targeted, before AEP-08)

Read-only inspection of source and the owner SQLite database. Nothing was executed against native harnesses, DuckDB or the Tracer. **Independent** means checkable against the raw native stream in `evidence/<turn>.jsonl` (mode 0600, SHA-256 in `turns.log_sha256`). Agreement between SQLite, DuckDB and the Tracer is only a consistency check: all three derive from the same AE adapter normalization.

Raw evidence retention (measured): all 45 `turns` rows have a log path. For the 21 non-mock turns, every file exists and its SHA-256 equals `log_sha256` (0 missing, 0 mismatched). Claude logs carry the `assistant`/`message` events with per-message `usage`; Codex logs carry `item.*` events. `usage_records.raw` keeps the provider's counters verbatim (45 of 45 rows). Not retained: raw provider OTLP telemetry (only its normalized DuckDB rows), and the Claude `init` model line unless it is in the turn log.

| Metric | Authoritative source | Persisted as | Aggregation rule | Verification method | Limits |
| --- | --- | --- | --- | --- | --- |
| Token and cache usage | Provider counters in the native stream | SQLite `usage_records` (+ `raw`, `cumulative`), DuckDB `usage_records`, MODEL span `model.usage` | Per `(turn, provider, model)`. Codex `session_cumulative` is stored as the difference from the session's previous report | Recompute from the raw log: sum Claude `message.usage` by message ID, and take Codex `total` minus the previous `total`. Compare with `Q3` and `Q6` | Claude persistent usage has unknown scope (`UsageUnverified`): not summed into totals or HARD. Raw log lets AEP-08 settle the scope after the run. Cost is an API-equivalent estimate; Codex reports none |
| Cumulative versus per-turn | Successive provider counters in the raw log | `usage_records.cumulative` (only 12 of 45 rows set), `raw` | Difference of consecutive session totals | Check that `raw` of turn 3 is, or is not, at least `raw` of turn 1 for the same session | Not yet established for Claude persistent. This is what AEP-08 measures |
| Session create, resume, reuse | Native session ID in the stream; AE process/transport decision | SQLite `sessions` (`native_session_id`, `state`), DuckDB turn attributes `resumed`, `native_session`, transport and fallback reason | One row per native session; turn `seq` per session | `Q1` and `Q2`; compare `native_session_id` across turns with the ID in each raw log | Resume-cache cause is UNVERIFIED. 30 old `ACTIVE` rows exist: filter by the new execution |
| Execution, turn and request correlation | AE ledger (`execution_uid`, `attempt`, `turn_id`); native message IDs for requests | SQLite `executions`/`turns`; DuckDB `traces.execution_uid`+`attempt`, `agent.turn` span attribute `turn_id`, `model.request` events keyed by provider request ID | Exact up to 65,536 IDs per set, then PARTIAL (`native_id_dedup`) | Count distinct message IDs in the raw log against `requests_observed` | Provider telemetry `session.id` export UNVERIFIED. Tool results can be correlated only while pending (512 cap) |
| Configured, requested, effective model and effort | AE profile (configured); AE launch args (requested); provider report (effective) | SQLite `agents`; DuckDB turn attributes `requested_model`, `effective_model`, `model_check`, `configured_effort`, `requested_effort`, `effective_effort`, `effort_check`; `model.usage` model | Per turn, never merged | Compare with the launch argv and the init/thread-response line in the raw log | Claude never reports effective effort. Codex exec names no model, so `UNAVAILABLE`. Codex `gpt-5.6-luna` acceptance UNVERIFIED |
| AE-injected versus native context | AE (bootstrap and prompt parts); provider (prompt tokens) | DuckDB `context_components` (`action`/`action_v2`, bytes, estimated tokens, digest); `session.context_text` and `context_digest` in SQLite | Per component and action; `REUSED` when the session is continued | Hash `sessions.context_text` against `context_digest`; compare the first request's `prompt_tokens` with bytes injected | AE bytes are measured; tokens are provider reports. Native-loaded context (skills, `AGENTS.md`, MCP) is only visible as tool reads and prompt size, never as an AE component |
| Dedup, persistence, aggregation | AE store | DuckDB `uid UNIQUE`; SQLite `UNIQUE(turn_id,provider,model)`; recorder `Redelivered`/`ConflictingReplays`/`Failed` | Insert-once by UID | `Q7` returns zero rows; ingest stats show `Failed = 0` | Counters live in app memory and are visible only in the app. A post-restart redelivery is reported as an anomaly |
| SQLite, DuckDB and Tracer consistency | The same AE normalization | Tables above; Tracer reads DuckDB | Join DuckDB `agent.turn.turn_id` to SQLite `turns.id`; totals `Q3` against `Q6` | Run `Q1`-`Q7` and compare with the Tracer screen | Proves internal consistency only, not native accuracy |

Blockers for meaningful AEP-08 metrics verification: **none**. The raw native stream is retained and hashed for every real turn, so each metric above has an independent check. Conditions:

1. Before the run, note the newest `evidence/trn_*.jsonl` and copy `observability.duckdb*` (with the `.wal`) only after the run, since the app holds the live file.
2. Judge token and cache figures from the raw log; do not accept `Q3` equal to `Q6` as proof, because both come from the same adapter.
3. Treat Claude persistent usage as unknown scope until the raw counters of turns 1 and 3 settle it.
4. Raw OTLP provider telemetry is not retained, so provider `session.id` correlation cannot be re-verified after the run.

## Update: workspace lifecycle fix

AEP-08 attempt 1 failed delivery ("no change") and Start fresh was then refused for up to 5 minutes by an idle persistent process holding the inherited worktree lease. This is fixed in the PR83 head after `ff3a806` (see `pr83-final-audit.md`, "Workspace lifecycle fix"). The running owner application still has the older build until the Owner rebuilds and relaunches it: **B5, rebuild the app from the fixed head before the next AEP-08 attempt**. AEP-08 now produces a Markdown artifact (the delivery contract is unchanged), and AEP-07 and AEP-08 stay in TODO until acceptance resumes. Go 1.26.11 is verified from `app/`; Go 1.25.10 at the repository root is not treated as a defect.

## Final recommendation

**AEP-08: CONDITIONAL GO.** Settings, models, effort, review limit, Go toolchain and CI are in place, and the issue has a clean slate. It needs only B1.

**AEP-07: NO-GO.** The Codex resource-limit policy is unapproved (B2), persistent ON leaves the Claude token total unreconcilable (B3), and the documented baseline `fe3cf17` contains a previous solution (B4). The current `HEAD` is a clean baseline, so B4 is a documentation and discipline fix, not a code defect.
