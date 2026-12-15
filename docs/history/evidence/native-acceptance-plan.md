# Native acceptance plan for PR #207

> **Historical** (dated 2026-12-13). Kept as evidence; may not match `master`. Current docs: [map](../../README.md).

Status: proposed, 2026-12-13. Nothing here has run. No paid inference starts until the Owner approves the budget below. Scripted-agent (AgentMock) results are not native acceptance and are not used as evidence for it.

## Rules

- A scratch repository with a trivial, deterministic task (for example one function and its test). No private code, no real remote of a product repository.
- Authenticated native Claude Code and Codex on the Owner's machine; native permissions untouched.
- A hard budget in Settings (`HARD`, per issue) so the application stops before a turn that would pass it.
- Cheapest model each harness offers, and the lowest effort that completes the task.
- A new isolated data directory; the Owner's database is not opened.
- Stop at the first failure and report it; do not retry to turn a failure into a pass.

## Journeys

| # | Journey | Inference | Pass when |
|---|---|---|---|
| N1 | Claude chat reply, usage recorded | 1 short turn | The reply streams, `chat_usage` holds the reported usage, or "unreported" is shown, never zero |
| N2 | On-demand knowledge in Chat ([#198](https://github.com/anvh2/agentic-engineering/issues/198)) | 1 short Claude turn that must open one on-demand document | The observed tool read names the document, shown apart from "available" and "injected" |
| N3 | Claude implements, Codex reviews, Director accepts | 1 execution, about 2 to 4 turns | Verdict, handoff, usage per turn, acceptance and the trace agree with the native sessions |
| N4 | Codex implements, Claude reviews | 1 execution, about 2 to 4 turns | The same, with Codex's own usage and launch metadata |
| N5 | Remote delivery of N3 as a draft pull request | none | A draft PR on the scratch remote with the reviewed head; merge is never authorized |
| N6 | Stop during a turn, restart, recover | part of one turn | The execution returns as interrupted and completes on retry |

## Budget

Estimates, not measurements: they come from the cost the application recorded for earlier native turns on the Owner's machine, scaled down for a trivial task and the cheapest models.

| Item | Estimate |
|---|---:|
| N1, N2 | 0.10 to 0.50 USD |
| N3, N4 (each) | 1 to 3 USD |
| N6 | 0.50 to 1.50 USD |
| **Total** | **about 3 to 8 USD; ceiling 10 USD** |

The ceiling is enforced by the per-issue hard budget (3 USD) and by running one journey at a time. The Owner approves the ceiling, or a lower one, before N1.
