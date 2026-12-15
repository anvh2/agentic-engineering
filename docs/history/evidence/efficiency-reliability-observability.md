# V2 execution efficiency, reliability and observability

> **Historical** (last changed 2026-12-05). Kept as evidence; may not match `master`. Current docs: [map](../../README.md).

Status: branch `feat/v2-runtime-efficiency-observability`. Baseline: the independent audit of AEP-07 attempts 11 and 12 (finding IDs F-01 to F-18 below refer to that audit; the report is kept outside the repository by the owner).

Update at `68d4a829f7374981f33dae56eb3992997ac139d9`: this document records the original design decisions. The current acceptance and remaining defects are tracked in [pr83-final-audit.md](pr83-final-audit.md). Claude and Codex now have opt-in persistent transports; both default OFF. Codex app-server lifecycle, interruption, crash recovery, model response and token deltas are exercised by a protocol simulator, not native inference. The original status table and design discussion below are historical where they say persistent sessions are unimplemented.

## Evidence rules used in this document

- **OBSERVED**: read from a native stream, a native log or a durable record.
- **DERIVED**: computed from observed values by a stated rule.
- **ESTIMATED**: a model, not a measurement.
- **UNAVAILABLE**: the source does not expose it. It is never shown as zero.
- **HYPOTHESIS**: a candidate cause with no confirming evidence. It is not a finding.
- No native Claude or Codex inference was run for this work. Everything below is verified with unit tests, AgentMock scenarios and analysis of existing logs. A passing AgentMock test proves the runtime's behavior against a scripted stream. It does not prove what a native CLI does.

## Status by workstream

| WS | Item | Status | Evidence |
| --- | --- | --- | --- |
| G | Review rounds restart on retry (F-01) | IMPLEMENTED | `6c8632d`, `tests/execution/retry_rounds_test.go` |
| G | Preflight checks the reviewer and each harness's own PATH (F-03) | IMPLEMENTED | `c0bd4b3`, `TestReviewerToolchainShadowedByLoginShellFailsBeforeDispatch`, mutation checked |
| G | Build identity and configured models in the trace (F-16, part of F-04) | IMPLEMENTED | `8f70b88`, `internal/pkg/buildinfo` |
| G/H | Effective model per run, mismatch warning (F-04) | IMPLEMENTED for Claude and Codex app-server responses; UNAVAILABLE for Codex exec | `agent/model.go`, `agent/codex_session_test.go`, `tests/execution/effective_model_test.go` |
| G | Budget enforcement with hard and soft limits and persisted decisions | IMPLEMENTED, opt-in | `e11ee78`, migration 027, `tests/execution/hard_budget_test.go`, mutation checked |
| G | Blocker classification that does not consume review rounds | IMPLEMENTED for reviewer-reported blockers | `ff583e7`, `tests/execution/review_blocked_test.go` |
| H | Provider telemetry correlated by native session | IMPLEMENTED, native behavior UNVERIFIED | `13e93db`, `internal/handler/otlp/ingest_test.go`, mutation checked |
| H | Per-request and per-tool trace events with derived cache state | IMPLEMENTED for Claude, UNAVAILABLE for Codex | `e186f83`, `tests/execution/request_trace_test.go` |
| F | Lean native profile | IMPLEMENTED, opt-in, effect UNMEASURED | migration 028; scoped knowledge and filter-first reads preserve native capabilities |
| D | Manifest-first knowledge states | EXISTING, reviewed, no change | see "Knowledge states" |
| C | Prompt cache | HYPOTHESIS refuted by repository evidence, no argv change | see "Cache decision" |
| B | Persistent native sessions | IMPLEMENTED, opt-in OFF; native compatibility UNVERIFIED | `agent/{claude,codex}_session.go`, protocol simulator tests; see current acceptance audit |
| E | Tool-output limits | IMPLEMENTED for runtime-owned message pages; native-tool outputs remain outside runtime control | `read_messages` 64 KiB body-page cap, `tool.call` events, `proposals/` |
| G | Runtime-run verification engine | OFFLINE PROTOTYPE only, production disabled pending an owner decision on isolation | `internal/verification`, see "Verification" |
| I | Experiment 2 | READY, NOT RUN | `experiment-2-readiness.md` |

## Capability matrix

What each surface passes to the native process, taken from `internal/external/agent/{claude,codex}.go` and `claude --help` of the installed CLI (Claude Code 2.1.59, codex-cli 0.161.0). Nothing here was run.

| Capability | Interactive (VS Code) | Headless, runtime today | Headless, new in this work |
| --- | --- | --- | --- |
| Process lifetime | long-lived (inferred from its cache behavior, not read from the extension) | one process per turn (`claude -p`, `codex exec`) | opt-in persistent Claude stream and Codex app-server, default OFF |
| Session continuity | in memory | `--resume <id>` per turn | compatible live process reuse, then native resume after crash |
| Role bootstrap | the user's own configuration | `--append-system-prompt`, new sessions only | unchanged |
| MCP servers | all configured, including connectors | `--mcp-config` plus every other configured server | LEAN preserves them |
| Skills | all installed | all installed | LEAN preserves them |
| Tool permissions | interactive prompts | `--allowedTools` for this app's tools, sandbox settings, `acceptEdits` for implementation | unchanged |
| Spend cap | none | none | `--max-budget-usd` (Claude, HARD only) |
| Model | selected in the UI | `--model` when the Team profile names one | effective model read from the init event |
| Telemetry | not applicable | OTLP target for Claude, none for Codex | session-based correlation |

Interactive parity measurement. This conversation's own log was analyzed with the same request accounting the runtime now uses (unique message ids, largest usage per id, prompt = input + cache read + cache write): 250 requests, 248 cache HITs, 1 partial break and 1 warm start. Cache reads were 55.7M tokens against 0.63M written. A persistent process keeps its cache warm. The audit's three resumed headless turns each began with `cache_read = 0` and a full rewrite although only about two minutes had passed and the cache lifetime is one hour. This is OBSERVED on both sides. The cause on the headless side is still a HYPOTHESIS.

## Decisions

### Cache decision: `--append-system-prompt` is not changed

The audit hypothesized that the cold start after resume comes from `--append-system-prompt` being passed only for new sessions. Repository evidence argues against it: `docs/v2/claude-native-evidence.md` E4 and E7 recall an appended codeword after resume without re-passing it, and re-passing worked too, with duplication cost unmeasured. That evidence was recorded with Claude Code 2.1.332 (E1), and the CLI on this machine reports 2.1.59, so it is not re-verified for the installed version either.

Candidate causes that remain, none of them confirmed:

1. The system prompt of a new process embeds values that change between turns, such as the working tree state or the date.
2. Reconstructing the resumed transcript changes the prefix.
3. The appended prompt is re-evaluated on resume.

Changing argv on an unconfirmed cause could double the bootstrap tokens. The runtime therefore does not change it. It now records, per turn, `first_request_cache_state`, `cache_breaks`, `prompt_growth_tokens` and `resume_cache_cold`, so the cause can be separated from evidence when native runs are authorized (see `experiment-2-readiness.md`).

### Persistent sessions: original design, implemented behind opt-in

The interactive measurement above motivated independent live Developer and Reviewer processes. Claude uses stream-json input/output; Codex uses the app-server stdio protocol. Both are wired behind a setting that defaults OFF, with per-turn fallback before a persistent turn is accepted. Deterministic tests cover process reuse, interruption and crash recovery. The following native questions remain unanswered because no inference was authorized:

- the stream protocol for a second user message, including how a turn boundary and a result event are delimited;
- how cancellation, a crashed process and a stuck turn surface;
- whether `--max-budget-usd`, `--session-id` and `--resume` combine with it;
- whether the context window and native compaction behave the same for a process that never exits.

Design constraints that already hold in this codebase and must survive it: the lease and token are per turn, a turn is durable before the process starts (`OnStart`), and a crash before the first native id cannot resume (`runner.go`). A persistent process must therefore be an optimization over the current per-turn path, with the current path as the recovery fallback, and the Reviewer must keep its own independent process. The new request ledger is the measurement gate: the feature is accepted only if first-request cold starts and total prompt tokens fall on a native run.

### Budget

`BudgetCents` keeps its meaning of an estimated cost per issue. The new `budget_enforcement` setting defaults to WARN, so existing databases behave exactly as before. Under HARD the runtime refuses to start the next turn once the harness-reported estimate reaches the budget and passes the remaining amount to Claude as `--max-budget-usd`. A turn already running is not interrupted by the runtime. Claude's own cap bounds it, and Codex has no cap.

Costs are API-equivalent estimates reported by the harness, never a bill. A turn whose harness reports no cost is counted as unreported, not as zero, and a HARD budget that cannot be measured says so in the Execution Log instead of pretending to protect the issue. Each distinct decision is recorded once per attempt as an activity entry, a budget snapshot and a `budget.decision` event, and the Tracer derives its enforcement label from the recorded policy event. A trace from before this change has no policy event and can only have warned.

### Review blockers

A rejection whose structured verdict contains `BLOCKED` and no `FAILED` criterion is classified as an obstacle to verification. It uses no review round, requests no revision and stops the attempt with a typed error. The submitted change stays awaiting review, so a retry re-reviews it. The rule reads the structured verdict only. It never inspects free text, and a `FAILED` criterion still counts as a defect. What it does not cover: a reviewer that reports an environment problem as `CHANGES_REQUESTED` with `FAILED` criteria is still treated as a defect, and a runtime-observed environment failure is not yet classified.

### Knowledge states

The context trace now records the requested states separately. The earlier table below described the initial implementation; migration 006 adds the precise state while retaining the legacy action for older readers.

| State | Where it is recorded |
| --- | --- |
| AVAILABLE | `available_documents` on the turn, `ContextMetrics.AvailableDocuments` |
| SELECTED | `selected_documents`, `ContextMetrics.SelectedDocuments`, context components with action SELECTED |
| INJECTED | `injected_bootstrap_bytes`, `InjectedDocuments`, components with action INJECTED |
| REUSED | compatible resumed bootstrap, recorded on the turn instead of another injection |
| READ | `KnowledgeAccess` rows from `ContextMeter.Reads()`, observed `Read` and explicit `cat` calls only |
| SKIPPED | an available on-demand document with no observed read during the turn |

Selected, injected and read stay distinct, and an available document is never presented as read. SQLite remains the source of truth for knowledge assignment. DuckDB holds only the trace of what happened.

### Verification

Today the Reviewer runs the build and test commands in its own sandbox. The runtime observes them from the native stream and downgrades a `PASSED` criterion whose cited command was not observed to succeed in that turn (`establishedEntry`). That already means a reviewer cannot pass a command that visibly failed or never ran.

An offline executor prototype can run exact approved argv in a pinned worktree and persist command, directory, executable digest, exit code, duration, output digest and snapshot SHA. It is not connected to the runtime. Running repository code outside an approved isolation backend would bypass the native sandbox boundary; `environment.go` still never executes repository scripts. Production needs an owner decision on isolation and command policy. The preflight verifies the toolchain the Reviewer will resolve, which removes the failure that triggered this item in the audit.

### Token accounting semantics

One definition is used everywhere in the new code:

- A **request** is one model API call, identified by the provider message id. A message arrives as several stream events with growing output counts, so the largest value of each counter is the request's usage.
- **Prompt tokens** of a request are `input + cache_read + cache_creation`. The audit's 29K to 153K growth is this figure.
- **Turn totals** come from the harness's final result and feed the usage ledger. Per-request figures are trace events only, so nothing is counted twice.
- **Cumulative** counters (Codex reports session totals) are converted to a per-turn share by core, as before.
- **Cost** is a provider-reported, API-equivalent estimate or UNAVAILABLE. It is never summed with a guess.
- **Context bytes** measured by the runtime are serialized sizes of what the runtime injected, not tokens, and never claimed as savings.

### Tool output

A runtime cannot intercept what a native harness feeds its model, so output limits cannot be enforced at the runtime level for native tools. The runtime records their result size and a short digest, flags results over 16 KiB, and keeps that beside the request. The runtime-owned `read_messages` tool now returns at most 64 KiB of message bodies per page, retaining the rest in SQLite with `has_more` and a cursor. LEAN turn guidance asks for filtered CLI searches and scoped reads without disabling configured native capabilities. Permanent knowledge changes remain proposals in `docs/v2/proposals/`.

## Schema changes

| Migration | Store | Change | Compatibility |
| --- | --- | --- | --- |
| 027 | SQLite | `desktop_settings.budget_enforcement` (`WARN`, `HARD`) | additive, default `WARN`, covered by an upgrade-from-021 test |
| 028 | SQLite | `desktop_settings.native_profile` (`NATIVE`, `LEAN`) | additive, default `NATIVE`, covered by the same tests |
| 029 | SQLite | manifest-first knowledge setting | additive, covered by migration compatibility tests |
| 006 | DuckDB | precise context action alongside the legacy action | additive; old rows retain their original action |

DuckDB has no migration. New evidence is events with attributes on existing tables, and run fields are added to the checkpoint JSON, so an older checkpoint loads with empty values.

## Not done, and why

- Persistent sessions, a runtime verification engine, a native baseline and Experiment 2 need either native runs or an owner decision. They are listed above with the evidence that would unblock them.
- OTLP correlation by session is tested against synthetic records. Whether Claude Code actually exports `session.id` on its log records is UNVERIFIED. The audit's DuckDB held no provider telemetry. In the code, a record could only be attached through its W3C trace id and there was no session fallback. Whether the native records lacked trace ids is a HYPOTHESIS.
- The Tracer screen shows the new events through its existing event list. A dedicated request and cache view was not built.
- Work was done in the main checkout with `wails dev` watching it (the Wails bindings were regenerated while editing). The owner's application therefore may have restarted and applied migrations 027 and 028 to its live database. This was not verified, and no data was edited or deleted by hand.
