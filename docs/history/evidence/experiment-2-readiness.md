# Experiment 2 readiness (prepared, not run)

> **Historical** (dated 2026-12-05). Kept as evidence; may not match `master`. Current docs: [map](../../README.md).

No native inference was run to prepare this. Running it needs the owner's explicit authorization, a quota check and a decision on which of the questions below to answer. AEP-07 and its attempts 11 and 12 are not touched, and the experiment starts from the owner's snapshot `fe3cf178b3` as the audit planned.

## Preconditions (audit G.1) and where they stand

| Precondition | State |
| --- | --- |
| Review rounds restart per attempt (F-01) | done, tested |
| Reviewer toolchain verified before dispatch (F-03) | done, tested, mutation checked |
| Effective model recorded and a mismatch flagged (F-04) | done for Claude. Codex exec names no model on its stream, so its effective model stays UNAVAILABLE; the opt-in Codex app-server transport reports it in the thread response |
| Reasoning effort configured, requested and effective (2026-12-05) | done. Validated per harness before dispatch; effective effort only from a provider report (Codex app-server), otherwise UNAVAILABLE. Claude reports no effective effort on its stream |
| Build identity recorded (F-16) | done. A dirty or unstamped build is visible in the trace configuration |
| Per-request prompt growth, cache state and tool result sizes recorded | done |
| Budget enforcement | available, opt-in. HARD is eligible only where native per-turn capping and complete reported cost coverage are available; Codex is rejected before dispatch under HARD. The estimate is reported-only, not a total-spend guarantee |
| Provider telemetry reaches the trace | correlation by session added, native behavior UNVERIFIED |
| Request/tool evidence complete and deduplicated (2026-12-05) | done (deterministic). Exact per-turn dedup up to 65,536 native IDs, then PARTIAL; keyed trace events are durably idempotent for identical replays; DuckDB no longer rejects request, tool and summary attributes |
| Re-review context (2026-12-05) | done (deterministic). A reviewer resuming its native session receives only the delta since its previous review; a new session receives the full prompt with the latest findings. The token effect is a question for the run, not a claim |
| Native compaction observed (2026-12-05) | done (deterministic). Claude `compact_boundary` and Codex `thread/compacted` are counted per turn as `native_compactions`; the runtime never triggers compaction |

## Questions the run can answer

1. **Why does a resumed turn start cold?** Compare `first_request_cache_state` and `resume_cache_cold` for a resumed turn when the working tree changed between turns against one where it did not. A cold start only when the tree changed supports candidate cause 1 in the decisions document. A cold start in both is evidence against it.
2. **Does the lean profile shorten the prompt?** Same issue, NATIVE against LEAN, comparing the first request's prompt tokens. Native baseline and lean runs are never merged.
3. **How much of the cost is history growth?** `prompt_growth_tokens` per request and `max_prompt_tokens` per turn.
4. **Do provider logs carry `session.id`?** Count records with `correlation = session` against uncorrelated ones in the ingest stats.
5. **Do large tool results explain the growth?** `large_tool_results` and `tool.call` result sizes.

## Instrumentation per turn (what the trace records)

Every figure below is read from the trace store; none is computed by the experiment harness.

| Metric | Source attribute or event | Evidence |
| --- | --- | --- |
| Initial context size | `bootstrap` context component (`content_bytes`, `estimated_tokens`), first `model.request.prompt_tokens` | bytes measured, tokens provider-reported |
| Context growth | `model.request.prompt_growth_tokens`, turn `max_prompt_tokens` | provider-reported |
| Newly injected context | context components with action `INJECTED` (bootstrap on a new session, each prompt part with size and digest) versus `REUSED` | measured |
| Native tokens, cache read and write | MODEL span usage and `model.request` cache counters | provider-reported; unknown stays null |
| Request count | turn `requests_observed`, one `model.request` per native message ID | observed; `native_id_dedup` says EXACT or PARTIAL |
| Compaction frequency | turn `native_compactions`, `context.compacted` events with `trigger` and `pre_tokens` | observed |
| Recovery frequency | runs with transport `FALLBACK` and their reason (execution view and Execution Log; not yet a trace attribute) | AE runtime |
| Reuse rate | turns whose bootstrap is `REUSED` divided by turns | derived from measured actions |
| Cost | MODEL span `cost_micro_usd` with cost kind | harness API-equivalent estimate; Codex reports none |
| Latency | span durations (turn, attempt), tool `latency_ms` | measured |
| Model and effort identity | turn `requested_model`, `effective_model`, `model_check`, `configured_effort`, `requested_effort`, `effective_effort`, `effort_check` | AE runtime plus provider report |

## Resource limits (Codex has no native dollar cap)

HARD budget enforcement stays fail-closed and is never bypassed. Codex reports no cost and offers no per-invocation dollar cap, so a Codex turn is rejected before dispatch under HARD; that rule does not change for the experiment. Arms that include Codex therefore run under WARN with a separate, owner-approved resource-limit policy, recorded in the attempt before dispatch:

1. **Turn count:** a fixed maximum of agent turns per attempt (the configured review rounds bound reviewer turns; the operator stops the attempt at the turn limit).
2. **Wall-clock:** a fixed maximum duration per attempt and per turn; a turn past it is stopped through the runtime's Stop, never by killing native processes by hand.
3. **Tokens:** a ceiling on provider-reported input plus output tokens per attempt, read from the trace between turns. Codex reports tokens, so this is the only spend signal for Codex arms; it is a reported-only bound, not a billing cap.
4. **Quota window:** the provider quota percentage read before and after each arm, as the protocol below requires.

Any limit reached stops the arm, preserves the attempt and records the limit and the observed value. The policy needs owner approval before the first paid arm, and no limit is enforced automatically by the runtime for Codex today: it is an operator protocol, stated as such in the report.

## Targets (hypotheses, not results)

Targets are what the run tests, never claimed outcomes: a resumed compatible turn should reuse its bootstrap (action `REUSED`) and start with a warm cache when the working tree did not change; LEAN should not raise first-request prompt tokens over NATIVE; request and tool evidence should show `native_id_dedup = EXACT` and zero persistence loss. Each is reported as measured, with its evidence label, whether it holds or not.

## Protocol

- Use AEP-07 from the preserved `fe3cf178b3` baseline. Keep attempts 11/12 and both historical snapshots read-only. Prepare fresh isolated attempts with the same issue text, acceptance criteria, worktree snapshot, knowledge revision, harness versions, Developer/Reviewer roles, pinned models, reasoning effort where supported, and budget policy. Record each resolved binary path and version before dispatch.
- Compare NATIVE and LEAN with one Claude Developer and one Claude Reviewer. Repeat each arm at least twice in alternating order. A second protocol study may compare per-turn and persistent transport only after owner-authorized native compatibility checks. Never pool the two studies or unequal quota windows.
- Capture the configuration snapshot and execution UID at start. At each turn record process and native session IDs, transport, resume versus reuse, requested and observed model, duration, review round, context composition and any unavailable capability. Capture request and tool events, per-request prompt/cache counters, turn usage and cost coverage. Keep raw evidence hashes and source paths; use the Tracer to replay and compare attempts.
- Use identical definitions: first request is the first provider model request of a turn; later requests are ordered by native request identity. Input, output, cache-read and cache-creation are provider-reported tokens. Prompt growth is the difference between consecutive observed prompt sizes. A cache miss is a measured cache state, not a root-cause finding. Context bytes are measured payload bytes; token estimates are explicitly estimates. Duration is measured from turn dispatch to terminal outcome. Review rounds count actual completed reviewer decisions. Delivery quality is evaluated against the same issue acceptance criteria by Human review.
- Set a HARD budget only for an eligible Claude per-turn arm; inspect preflight eligibility before dispatch. For other arms, record the selected mode and its actual guarantee. A reported-only estimate is not a provider billing cap.
- Do not run arms in the same quota window as other work. The audit found two quota windows and warned against adding their drops. Read the percentage before and after each arm and report them separately.
- Stop after the first arm if a turn fails for an environment reason, and classify it from the Execution Log before spending the second arm.
- Stop if preflight rejects the model, a budget decision denies a turn, evidence persistence degrades, the worktree differs from the pinned snapshot before an arm, or an owner process/credential boundary would be affected. Preserve the failed attempt and record the stop reason. Do not silently retry a paid arm.
- Report only measured values. Anything inferred is labeled DERIVED or HYPOTHESIS, and cost is the harness's API-equivalent estimate.

## Out of scope

Persistent Claude and Codex transports are opt-in and default OFF. Protocol simulators exercise lifecycle and per-turn accounting, but their native behavior and token savings remain unverified. Keep persistent mode OFF during the baseline arms; run a separate owner-authorized protocol check before considering it for a measured arm.
