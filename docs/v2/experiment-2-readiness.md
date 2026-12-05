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

- One Claude Developer and one Claude Reviewer on a pinned model, the same issue and the same snapshot for every arm. Arms: NATIVE, LEAN. Repeat each arm at least twice before drawing a conclusion, because one run is an anecdote.
- Set a HARD budget only for an eligible Claude per-turn arm; inspect preflight eligibility before dispatch. For other arms, record the selected mode and its actual guarantee. A reported-only estimate is not a provider billing cap.
- Do not run arms in the same quota window as other work. The audit found two quota windows and warned against adding their drops. Read the percentage before and after each arm and report them separately.
- Stop after the first arm if a turn fails for an environment reason, and classify it from the Execution Log before spending the second arm.
- Report only measured values. Anything inferred is labeled DERIVED or HYPOTHESIS, and cost is the harness's API-equivalent estimate.

## Out of scope

Persistent Claude and Codex transports are opt-in and default OFF. Protocol simulators exercise lifecycle and per-turn accounting, but their native behavior and token savings remain unverified. Keep persistent mode OFF during the baseline arms; run a separate owner-authorized protocol check before considering it for a measured arm.
