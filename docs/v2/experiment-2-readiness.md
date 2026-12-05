# Experiment 2 readiness (prepared, not run)

No native inference was run to prepare this. Running it needs the owner's explicit authorization, a quota check and a decision on which of the questions below to answer. AEP-07 and its attempts 11 and 12 are not touched, and the experiment starts from the owner's snapshot `fe3cf178b3` as the audit planned.

## Preconditions (audit G.1) and where they stand

| Precondition | State |
| --- | --- |
| Review rounds restart per attempt (F-01) | done, tested |
| Reviewer toolchain verified before dispatch (F-03) | done, tested, mutation checked |
| Effective model recorded and a mismatch flagged (F-04) | done for Claude. Codex names no model on its stream, so its effective model stays UNAVAILABLE and must be read from Codex's own session record if needed |
| Build identity recorded (F-16) | done. A dirty or unstamped build is visible in the trace configuration |
| Per-request prompt growth, cache state and tool result sizes recorded | done |
| Budget enforcement | available, opt-in. HARD is eligible only where native per-turn capping and complete reported cost coverage are available; Codex is rejected before dispatch under HARD. The estimate is reported-only, not a total-spend guarantee |
| Provider telemetry reaches the trace | correlation by session added, native behavior UNVERIFIED |

## Questions the run can answer

1. **Why does a resumed turn start cold?** Compare `first_request_cache_state` and `resume_cache_cold` for a resumed turn when the working tree changed between turns against one where it did not. A cold start only when the tree changed supports candidate cause 1 in the decisions document. A cold start in both is evidence against it.
2. **Does the lean profile shorten the prompt?** Same issue, NATIVE against LEAN, comparing the first request's prompt tokens. Native baseline and lean runs are never merged.
3. **How much of the cost is history growth?** `prompt_growth_tokens` per request and `max_prompt_tokens` per turn.
4. **Do provider logs carry `session.id`?** Count records with `correlation = session` against uncorrelated ones in the ingest stats.
5. **Do large tool results explain the growth?** `large_tool_results` and `tool.call` result sizes.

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
