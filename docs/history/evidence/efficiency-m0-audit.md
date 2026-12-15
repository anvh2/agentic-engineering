# Execution Efficiency M0: Audit and Baseline (#139)

> **Historical** (dated 2026-12-08). Kept as evidence; may not match `master`. Current docs: [map](../../README.md).

Status: approved by the owner on 2026-12-08 as a descriptive baseline of the historical corpus, subject to the limitations in §9. Nothing was implemented, refactored or rerun.
Parent: #138. Date: 2026-12-08.

Scope: the measurements describe executions recorded before and during PR #83 and PR #137. They do **not** represent the runtime after PR #137 (`944de57`). Code references in §2 and §6 describe `944de57`; the numbers in §4 do not.

Evidence labels used below:

- **MEASURED**: read from a durable record (SQLite, DuckDB copy, native turn log).
- **DERIVED**: computed from measured values by a stated rule.
- **ESTIMATED**: a model, not a measurement.
- **UNAVAILABLE**: the source does not record it. It is never counted as zero.
- **CODE**: what the code on `944de57` does, found by reading it. Not observed in a run.

## 1. Revision and environment

| Item | Value |
|---|---|
| Repository | `anvh2/agentic-engineering` `master` = `origin/master` = `944de57902c474e89df3e73d0de14ef876340d8d` (merge of PR #137, 2026-12-08T00:08:45+07:00), working tree clean |
| Approved knowledge | engineering-knowledge 1.0.0 at `4a278a7` (the runtime's pinned version; all recorded runs used it, per `stabilization-f01-f08-report.md`). The local engineering-knowledge checkout is on `feat/modular-monolith-engineering-compliance` (`a804093`) and was **not** used as policy. |
| Host | macOS Darwin 24.6.0 arm64, Go 1.26.11 |
| Native harnesses in the records | Claude Code 2.1.59 and 2.1.332; codex-cli 0.161.0 and 0.174.0 (`sessions.binary_version`) |
| Owner settings (live) | `persistent_sessions=ON`, `knowledge_loading=MANIFEST_FIRST`, `native_profile=NATIVE` (LEAN unused), `budget_cents=0`, `budget_enforcement=WARN` |
| Runtime data | `~/Library/Application Support/agentic-engineering/v2/`. SQLite opened `mode=ro`. DuckDB was locked by the running app (PID 74296), so a point-in-time **copy** in the session scratchpad was read. Native logs `evidence/trn_*.jsonl` were read. Nothing was written. |
| Inference | No native Claude or Codex inference was run. No tests were run. |

Native corpus: every issue with native (non-AgentMock) turns. That is AEP-05, AEP-06, AEP-07, AEP-08 and M1A-06: **25 attempts, 46 native turns** (23 developer, 23 reviewer), **1 accepted attempt** (AEP-08 attempt 3). M1A, M1F and QA issues with `agentmock` binaries report simulated usage (1,200 / 340 per turn) and are excluded from every metric.

## 2. Current execution flow (CODE)

1. `Start` freezes the request. `prepare` (`internal/service/issues/workflow.go:158`) checks the knowledge version, creates the worktrees and the objective, and runs the preflight. A failed preflight costs 0 turns.
2. Each participant gets one native session. Session instructions (`workflow.go:1396`) are the role identity, worktrees, rules, the knowledge bootstrap (DNA, role, matching standards) and the on-demand index. They are injected **once per session**. On resume they are re-applied to Claude's process but not counted as injected again.
3. Developer `implement` turn (`implementPrompt`, `workflow.go:1469`): get the objective, claim, change, "run the relevant tests", `update_task SUBMITTED` with free-text test evidence, `send_message` handoff.
4. Runtime `capture` snapshots the tree. Reviewer `review` turn (`reviewPrompt`, `workflow.go:1494`): "run the tests yourself", `submit_review` with structured `{id,status,evidence,command}` verification (`verificationInstructions`, `verification.go:92`).
5. `establishedEntry` (`verification.go:208`) downgrades a PASSED command criterion unless that exact command was observed to succeed **in the same reviewer turn**, or in the review turn directly before a `complete verification` turn (`reviewCommandPassedForRun`, `verification.go:295`). If anything is not established, the runtime sends the reviewer back once (`verificationFollowUpPrompt`, `workflow.go:1576`): "run it again now".
6. On CHANGES_REQUESTED: `revise` (findings from the latest blocking review only), then a re-review. The reviewer's own continued session gets a delta prompt (`reReviewPrompt`, `workflow.go:1539`), which still says "run the tests yourself". A fresh reviewer session gets the full prompt plus the delta (`reviewDelta`).
7. Termination: 3 review rounds; an identical tree rejected twice escalates; reviewer-reported blockers and `OWNER_VERIFICATION` do not consume rounds.
8. Retry (`recoveryPrompt`, `workflow.go:1443`): a compact checkpoint (≤24 changed files, verification ≤200 chars each). Finished developer work is not repeated; native sessions resume.
9. Persistent transport (opt-in, ON here): one Claude stream-json process and one Codex app-server per participant, idle-evicted after `DefaultSessionIdle = 5m` (`internal/external/agent/claude_session.go:34`). Per-turn `--resume` is the fallback.

## 3. Existing optimization capabilities (reuse, do not rebuild)

| Capability | Where | Evidence of effect |
|---|---|---|
| Manifest-first bootstrap, 24 KB budget, on-demand index | `knowledge/`, `context_builder.go` | MEASURED: 13.6–15.4 KB bootstrap, 4 injected documents per session |
| Bootstrap injected once per session, REUSED on resume | `instructions`, run `context` | MEASURED: `injectedBootstrapBytes=0` on all 26 resumed turns |
| Native session resume across turns and attempts | `runner.go`, sessions | MEASURED: 26/46 turns ran in a resumed native session |
| Persistent processes with per-turn fallback | `agent/{claude,codex}_session.go`, `session_pool.go` | MEASURED: route recorded for 16 runs: 4 REUSED, 12 STARTED |
| Incremental retry (no repeat of finished work) | `recoveryPrompt`, `next` | MEASURED: AEP-05 a2, AEP-07 a12 and a16 started at review or revise |
| Delta re-review for a continued reviewer | `reReviewPrompt`, `reviewChanges` | CODE; prompt sizes 2.0–4.5 KB |
| Only the latest blocking findings in a revise prompt | `actionableRevision`, `latestFindings` | CODE |
| Verification-parent reuse of review commands | `verification.go:284-310` | CODE |
| Request and tool trace (cache state, prompt growth, result size, >16 KiB flag) | DuckDB `span_events` | MEASURED: 582 `model.request`, 686 `tool.call` |
| Usage ledger with coverage, budget WARN/HARD, LEAN profile, bounded `read_messages` pages (64 KiB) | `usage_records`, migrations 027/028 | Ledger MEASURED; LEAN and HARD unused, effect UNMEASURED |
| Task-aware knowledge selection (E2), resolved paths in the index (E1), stable knowledge directory (R1) | Phase 4 / R1 remediation in `AEP-08-attempt-3-audit.md` | AgentMock/fixture only; no native run since |
| Offline verification executor (exact argv, pinned HEAD, digests) | `internal/verification` | Disconnected from production; owner decision pending |

## 4. Baseline metrics

### 4.1 Tokens and cost (MEASURED, `usage_records`, native corpus)

| Provider | Turns with usage | Uncached in | Cache read | Cache write | Output | Reasoning | Cost (API-equivalent estimate) | Cache share of input |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| Claude | 15 | 103,504 | 31,199,673 | 1,218,901 | 187,977 | 3,512 | $13.83 | 95.9% |
| Codex | 20 | 751,421 | 35,741,312 | 0 | 114,488 | 44,992 | UNAVAILABLE | 97.9% |
| **Total recorded** | **35 of 46** | | | | | | **≥ $13.83 (lower bound)** | |

Recorded total input plus output: **69,317,276 tokens**. This is a lower bound, because 11 turns have no usage: 8 completed turns and 3 interrupted turns (§9).

| Issue | Attempts (with turns) | Turns | Recorded tokens | Claude cost | Accepted |
|---|---:|---:|---:|---:|---|
| AEP-05 | 2 (2) | 6 | 4,506,786 | $1.80 | no |
| AEP-06 | 2 (1) | 3 | 1,185,858 | $0.34 | no |
| AEP-07 | 17 (9) | 25 | 52,645,887 | $11.04 | no (delivered outside the runtime, PR #131) |
| AEP-08 | 3 (3) | 10 | 9,450,954 | $0.37 | attempt 3 |
| M1A-06 | 1 (1) | 2 | 1,527,791 | $0.28 | no (stopped) |

- **Per accepted issue**: one native data point. AEP-08 attempt 3: 2 turns, 1,286,747 input including cache plus 10,861 output, Claude $0.365, Codex cost UNAVAILABLE, 3m54s (`AEP-08-attempt-3-audit.md` §1–2, matches SQLite). All three AEP-08 attempts: 9.45M recorded tokens, but attempt 2 lacks its 3 Claude turns (about 9.52M real per the AEP-08 remediation report).
- **Per attempt** (12 attempts with recorded usage, DERIVED): median 2.9M tokens, range 1.16M–21.6M; maximum AEP-07 a14 at 21.6M and $7.55 (Claude only, one Claude turn missing).
- The heaviest single turn is AEP-07 a14 implement: 7.46M cache read and $5.59 in one 984 s Claude turn.

### 4.2 Duration, turns, retries (MEASURED, `turns`)

| Metric | Value |
|---|---|
| Reviewer turn time vs developer turn time | 4,659 s vs 5,832 s overall (developer includes the 1,606 s interrupted a13 turn). AEP-08: reviewer 74%; AEP-05: 59%; AEP-08 a3: 180 s vs 44 s |
| Turns per attempt with turns | 1–7. Expected 2 (approve) or 4 (one revision). AEP-08 a2: 7; AEP-07 a11 and a14: 6 |
| Attempts with zero turns | 9 of 25 (AEP-07 a1–a8 preflight, AEP-06 a1). They cost 0 tokens |
| Retries per issue | AEP-07: 17 attempts; AEP-08: 3; AEP-05 and AEP-06: 2 |
| Attempt wall time | Not usable: `execution_attempts.updated_at` includes waiting for the Director (for example AEP-08 a3 shows 7,177 s against 224 s of turns) |

### 4.3 Sessions and cache

| Metric | Value | Label |
|---|---|---|
| Native session reuse (turn ran in a resumed session) | 26 / 46 = 57% | MEASURED |
| Process reuse under persistent ON (AEP-07 a14–a17) | REUSED 4 / 14 recorded runs = 29%; AEP-08: 2 STARTED, 8 unrecorded (before instrumentation) | MEASURED |
| Claude first request of a turn | COLD_START 11 of 13 observed (sonnet-4-6 9/9; sonnet-5-5 2 cold, 2 warm) | MEASURED (DuckDB copy) |
| Codex first request of a turn | WARM_START 7 of 7 | MEASURED |
| All requests | HIT 558, WARM 9, COLD 11, BREAK_PARTIAL 3, BREAK_FULL 1 (582) | MEASURED |
| Cold-start rewrite cost | AEP-08 a2 Claude: 83,504 cache-creation tokens on 3 first requests | MEASURED (report §10) |
| Claude prompt growth within a turn | 19.7K → 27.1K (implement), 23.5K → 40.3K (revise 1), 40.4K → 49.8K (revise 2) in AEP-08 a2; later peaks of about 134K per request | MEASURED |

### 4.4 Tool use, reads and tests (DERIVED from 46 native logs; exact-string normalization, so repeats are a lower bound)

| Metric | Value |
|---|---|
| Tool calls per turn | 4–128 (AEP-07 a13 implement: 128 calls, 61 reads, 17 duplicate reads) |
| File reads (Read tool + shell `cat/sed -n/head/rg/grep`) | 330, of which 44 (13%) repeat an identical read within the same turn |
| Read-tool re-reads of a path already read in an earlier turn of the same session | 19 / 132 (14%) |
| Full `go test … ./...` runs (no `-run`) | Reviewer **21** in 23 turns; developer 8 in 23 |
| Scoped `go test` runs | Reviewer 55; developer 37 |
| `npm run build/typecheck/test` | Reviewer 21; developer 6 |
| Identical test command repeated across turns of one attempt | 31 commands in 6 attempts. Example, AEP-07 a14: `go test -race ./...`, `go vet ./...`, `go build ./...`, `npm run build` and `npm run typecheck` in all 3 review turns; AEP-08 a2: 10 |
| Full race suite for a Markdown-only artifact | AEP-08 a2 review turn 1 (report F-07) |
| Tool results > 16 KiB | 18 of 686 `tool.call` events (2.6%) carry 536 KB of 1.56 MB result bytes (34%). The DuckDB copy may include AgentMock traces |
| `ToolSearch` calls | 30. Claude Code loads each MCP schema separately, about 5 per session (AEP-08 a3 estimate: ~3 extra requests, ~20% of that turn's cache read) |

### 4.5 Context (MEASURED from the run `context` in checkpoints)

| Item | Value |
|---|---|
| Bootstrap per session | 13,560–15,394 bytes, 4 injected documents; 9–20 available, 4 selected |
| Phase prompt | 569–4,511 bytes; revise prompts with findings up to 9,104 bytes (AEP-07 a14) |
| `knowledgeReads` recorded | 0 in every run, although logs show reads (D3, fixed later in code, no native run since) |
| AE-visible injected context, AEP-08 a2 | ~9,290 estimated tokens in total across 7 turns (ESTIMATED, report §12): small compared with 8–9M cumulative input |

## 5. Confirmed bottlenecks, ranked by impact

Ranking criterion: measured share of turn time and cumulative tokens it drives, times how often it occurs.

| # | Bottleneck | Evidence | Impact |
|---|---|---|---|
| **B1** | **Reviewer re-runs the full verification every round, and developer evidence is never reused.** | Reviewer: 21 full Go suites, 21 frontend builds, 55 scoped runs; 31 identical commands repeated across turns; reviewer is 59–74% of turn time where measured | Highest: drives reviewer duration and the request count (each test output adds context to every later request) |
| **B2** | **Non-converging review loops multiply every other cost.** | 7 turns vs 4 expected (AEP-08 a2), 6 (AEP-07 a11, a14); AEP-07 17 attempts | High, but mostly root-caused and fixed by stabilization (OWNER_VERIFICATION, termination M2, preflight). Kept here only as a multiplier to re-measure |
| **B3** | **Cumulative input is dominated by long turns re-sending a growing prompt.** | Cache read is 96–98% of input; one turn reached 7.46M cache read and $5.59; prompts grow 2.5x within an execution; 2.6% of tool results carry 34% of result bytes | High in tokens, low in cost per token (cache read). Grows with B1 and with exploration |
| **B4** | **Claude cold starts and process churn despite persistent ON.** | Claude first request COLD 11/13; REUSED only 4/14; the reviewer turn (2–13 min) usually outlasts the developer's 5 min idle window | Medium: 20–40K cache-creation tokens per turn at write price, plus process start time |
| **B5** | **Exploration and knowledge-discovery overhead.** | AEP-08 a3 reviewer: ~14/27 commands were repeated checks or knowledge-directory discovery; 13% duplicate reads within a turn; 14% re-reads across turns; 30 ToolSearch calls | Medium-low per turn; concentrated in a few turns (AEP-07 a13) |
| **B6** | **Telemetry gaps prevent measuring B1–B5 natively.** | Usage for 35/46 turns; Codex cost UNAVAILABLE on 20/20; `knowledgeReads` 0 everywhere; DuckDB unreadable while the app runs | Blocks acceptance of any optimization (M1–M5 and #145) |

Not bottlenecks (measured as already efficient): bootstrap size and re-injection, preflight failures (0 tokens), retry repeating finished developer work.

## 6. Root causes and code locations

| # | Root cause | Location (CODE on `944de57`) |
|---|---|---|
| B1a | Review and re-review prompts ask for "run the tests yourself" with no scope, so each round reruns everything. | `workflow.go:1494-1507` (`reviewPrompt`), `workflow.go:1539-1556` (`reReviewPrompt`) |
| B1b | Verification instructions say "Run each build/test command yourself"; there is no notion of checks already proven at the same tree. | `verification.go:92-113` |
| B1c | A command counts only if observed in the same reviewer turn (or the immediately preceding review turn); the follow-up says "run it again now". | `verification.go:208-223`, `265-310`; `workflow.go:1576-1601` |
| B1d | Developer test evidence is free text in `update_task`, not bound to a tree, so it cannot be checked or reused. | `implementPrompt` `workflow.go:1469-1477`; `revisePrompt` `1479-1486` |
| B1e | No runtime-run deterministic gate: the executor prototype is disconnected. | `internal/verification` (see `efficiency-reliability-observability.md` "Verification") |
| B2 | Mostly fixed: blocker classes, OWNER_VERIFICATION, termination on an unchanged tree, preflight. Open: a retry delivers stale Director messages (AEP-07 a17). | `stabilization-f01-f08-report.md` "AEP-07: why HEAD changed" |
| B3 | Native transcript growth is outside runtime control; the runtime only measures result sizes. Test and build output (`command:zsh` results 659 KB, `Read` 469 KB) is the largest contributor. | DuckDB `tool.call`; `efficiency-reliability-observability.md` "Tool output" |
| B4 | Fixed 5 min idle eviction for every participant; a Claude process released at an attempt end starts again. | `agent/claude_session.go:34`, `session_pool.go:127-150`; AEP-07 audit §2 "Process route" |
| B5 | Before E1, the index named no resolved paths; MCP schemas are deferred natively (E3 deferred); `selfCheckRule` says "do not reread" only in dispute prompts. | `workflow.go:1567-1572`; `AEP-08-attempt-3-audit.md` §4–5 |
| B6a | A persistent Claude turn after the first may still be recorded as unverified: `finish` uses `turnScoped`, which needs `modelUsage` to equal the turn sum, while `modelUsage` is cumulative in a reused process. The D-18 fix (`41800ed`) scopes resumed per-turn usage but does not change this gate. **HYPOTHESIS until a recorded-fixture test confirms it**; #125 is open. | `agent/claude_session.go:360-363`, `agent/claude.go:290-311` |
| B6b | No Codex price table (D6). | `usage_records.cost_kind` |
| B6c | The knowledge version is checked only in `prepare`; later turns and retries can use changed content silently. | `internal/service/issues/knowledge.go` (`pinnedKnowledgeVersion`); stabilization report "Execution consistency gap" |

## 7. Recommended optimizations

Impact is ESTIMATED from the baseline above. None is implemented.

| ID | Change (reuses) | Estimated impact | Complexity | Risk |
|---|---|---|---|---|
| R1 | Structured developer evidence: tree SHA, argv, exit code, duration, output digest, through the existing `update_task` and checkpoint `Commands` model | Enables R2/R3; no saving alone | M | Low |
| R2 | Reviewer verifies evidence bound to the exact tree, reruns only missing, stale or risk-selected checks; re-review reruns checks affected by the delta and the ones that failed | Remove most of the 31 cross-turn repeats and many of 21 reviewer full suites; reviewer time −30–50% on revision rounds | M | **Medium**: independence must be kept. The reviewer must still run at least one risk-based check itself, and the runtime gate stays authoritative |
| R3 | Accept verification-parent commands at the same tree in the follow-up turn, and stop saying "run it again now" when the parent observed success | Removes reruns in `complete verification` (AEP-05 a2, AEP-07 a16) | S | Low |
| R4 | Risk scopes (lightweight/standard/critical): documentation-only changes need no Go suite; affected packages by default; full suite only for critical changes or the final gate | Removes cases like F-07; bounds developer full-suite runs (8) | M | Medium: wrong scope can miss regressions, so escalate when unsure |
| R5 | Connect the existing executor as the final deterministic gate on the accepted tree, once the owner approves isolation | One authoritative full run instead of N agent runs | L | Medium (sandbox boundary) |
| R6 | Keep the developer's process alive while its reviewer works (idle bound per execution phase, still capped) | Claude cold starts 11/13 → target ≤ 1 per participant per attempt; −20–40K cache writes per turn | S | Low-medium (memory, lease retention per #128) |
| R7 | Prompt hygiene: one batched `ToolSearch select:` hint, "do not reread files already in context" in revise and re-review prompts, filtered test output (`-run`, `tail`) | −3 requests per Claude session; fewer duplicate reads | S | Low |
| R8 | Freeze knowledge `{version, revision}` per execution (the stabilization proposal, items 1–3 first) | Correctness of incremental retry; no token change | S–M | Low |
| R9 | Telemetry prerequisites: confirm and fix B6a with a recorded fixture (#125), Codex price or explicit UNAVAILABLE in totals, a read-only DuckDB snapshot path for audits | Makes M1–M3 measurable | S–M | Low |
| R10 | Code-intelligence experiment (ripgrep, ast-grep, LSP) on recorded tasks only | Unknown; current evidence shows exploration-heavy turns are rare (1 of 46 above 100 tool calls) | M | Low (offline) |

Not recommended now: a shared repository index, a vector or graph store, or a new orchestration layer. Existing evidence does not show that the current tools are insufficient (§8, M5).

## 8. Mapping to roadmap

| Roadmap | Issue | Recommendations | Rationale from the baseline |
|---|---|---|---|
| M0 | #139 | this report | — |
| (prerequisite) | #125 | R9 | Without full Claude usage coverage, no M1–M3 saving can be accepted |
| M1 | #140 | R6, R7, R8 | Cold starts, duplicate reads, bounded context, incremental retry consistency |
| M2 | #141 | R1, R2, R3 | B1 is the largest measured bottleneck |
| M3 | #142 | R4, R5 | Risk scopes and the deterministic gate; reuses the #90 runner and executor |
| M4 | #143 | R10 | Run, but keep small: exploration is a minor share of measured cost |
| M5 | #144 | none yet | Conditional; current evidence does not justify it |
| Final | #145 | benchmark | Identical tasks, model, effort and base revision |

## 9. Missing evidence and limitations

- **Usage coverage 35/46 turns; 35/43 completed turns (81%).** Completed turns without usage (8): Claude turns of AEP-08 a1 (×1) and a2 (×3), before the D-18 and 622ff67 fixes; persistent Claude turns after the first of AEP-07 a14 (revise 1), a16 (×2) and a17. Interrupted turns without provider usage (3): M1A-06 review, AEP-07 a9 and a13; their usage is UNAVAILABLE, not zero. Totals are lower bounds.
- **Codex cost UNAVAILABLE** on all 20 Codex turns. Cost per attempt and per accepted issue is a Claude-only lower bound.
- **One accepted native issue** (AEP-08 a3, a 20-line Markdown smoke test). No accepted code-change baseline exists. AEP-07 was delivered outside the runtime.
- **Mixed versions.** The corpus spans Claude Code 2.1.59 and 2.1.332, Codex 0.161 and 0.174, sonnet-4-6, sonnet-5-5 and haiku-4-5, per-turn and persistent transports, and runtime builds before and after the PR #83 fixes. Cross-attempt comparisons are confounded, so the numbers are a descriptive baseline, not a controlled benchmark.
- **DuckDB** was read from a copy taken while the app held the lock. Rows written after its last checkpoint (file mtime 2026-12-07 22:37) are not covered, and the copy may include AgentMock traces in tool-size aggregates.
- **Repeat detection** uses exact command strings and paths: commands that differ only in environment prefixes (`GOCACHE=…`) or `cd` are counted as different. Repeats are under-counted.
- **Not measurable from the records:** native system prompt and tool-schema size, how much of global instruction files the harness loads, whether a test rerun found anything new (no outcome-per-check record), quota (owner observations only), and time to first patch (no event marks it).
- E1, E2, R1, D2 and D3 fixes and the persistent-transport remediation have **no native run since**. Their effect is unmeasured.
- The `turnScoped` gate finding (B6a) comes from reading the code, not from a reproduction.

## 10. Proposed acceptance criteria for M1–M3 and #145

Each must be measured on identical tasks, model, effort and base revision, with AgentMock for regression tests and owner-authorized native runs for the numbers.

1. **Measurement gate (before any saving claim):** usage coverage = 100% of **completed** native turns (persistent Claude included). An interrupted turn keeps whatever provider usage was observed and is reported as incomplete coverage, with the missing part UNAVAILABLE and never zero. Codex cost is shown as a figure or explicitly UNAVAILABLE in totals. Tracer, SQLite and DuckDB agree per turn.
2. **Reviewer duplication:** zero identical test commands repeated across review turns at an unchanged tree, unless the evidence was missing or stale; a re-review runs only delta-affected and previously failed checks plus at least one independent risk-based check.
3. **Evidence integrity:** stale or mismatched (tree SHA) developer evidence is rejected with a test; a changed dependency invalidates reuse; the runtime gate stays authoritative.
4. **Scope:** a documentation-only change triggers no Go or frontend suite by default; full suites run only under the critical scope or the final gate.
5. **Sessions:** at most one Claude COLD_START per participant per attempt under persistent ON; REUSED ≥ 80% of continued turns; no cross-execution or cross-worktree reuse (existing isolation tests stay green).
6. **Context:** no growth in bootstrap bytes; duplicate reads within a turn ≤ 5%; the knowledge `{version, revision}` stays frozen across turns and retries.
7. **Outcome (#145):** median reviewer turn time and total cumulative input reduced by a stated target (proposal: −30%) with **no** loss in acceptance rate, review findings or regressions, reported with the same evidence labels as this report.

## Appendix: how the figures were obtained

- SQLite (`mode=ro`): `execution_attempts` ⨝ `execution_runs` ⨝ `turns` ⨝ `sessions` ⨝ `usage_records`, restricted to issues whose sessions use a native binary. Per-run `context`, `processRoute` and `transport` come from `executions.checkpoint`.
- DuckDB (copy): `span_events` with `name in ('model.request','tool.call')`; the first-request cache state is `ordinal = 1`.
- Native logs: Claude `assistant.tool_use` (Read, Bash) and Codex `item.completed` (`command_execution`, `mcp_tool_call`). A test command matches `go test|go vet|go build|npm run build|typecheck|test`. A full suite is `go test … ./...` without `-run`.
- Existing reports reused: `AEP-07-attempt-15-16-audit.md`, `AEP-08-attempt-2-report.md`, `AEP-08-attempt-3-audit.md`, `aep-08-attempt-2-remediation.md`, `efficiency-reliability-observability.md`, `stabilization-f01-f08-report.md`.
