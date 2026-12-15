# 7. Product value assessment

> **Historical** (dated 2026-12-14, PR #207 head `035bff08`). Kept as evidence; may not match `master`. Current docs: [map](../../../README.md).

Revision: `035bff08199a2ca92a49149083bfc189f43a6c7a`. This assesses what the evidence shows, not what the product intends. Recommendations only: nothing is proposed for deletion or redesign.

Labels: HIGH VALUE, VALUABLE, LOW VALUE, NEGATIVE VALUE, UNVALIDATED. **Measured** means observed in a run in this QA pass; **estimated** means inferred. No claim is made that Antra beats a bare native harness: the same tasks were not run on a bare harness, so that comparison is UNVALIDATED.

## The ten questions, applied to each capability

1 Problem solved. 2 User who needs it. 3 What a bare Claude or Codex session gives instead. 4 Measured effect. 5 Cost to the user (tokens, time, steps). 6 Failure behaviour. 7 Observed evidence. 8 What was not tested. 9 Risk if it is wrong. 10 Recommendation.

| Capability | Label | 1 to 3 (problem, user, bare alternative) | 4 to 7 (measured, cost, failure, evidence) | 8 to 10 (untested, risk, recommendation) |
|---|---|---|---|---|
| Isolated worktrees per execution | VALUABLE | Agents edit a copy, never the Owner's checkout. A bare harness edits the checkout in place. | Measured: canonical repository unchanged in 5 of 5 native tasks and in the isolation check of stress group 3. No extra tokens. | Untested: huge repositories, submodule-heavy repositories in native runs (hermetic tests cover submodules). Risk is low. KEEP. |
| Developer and reviewer loop across harnesses | VALUABLE | A second model checks the first. A bare session reviews its own work. | Measured: one real defect caught in 5 reviews (T1), fixed without a human; 4 approvals; independent hidden tests passed on all 5 (T4 after a QA test correction). Review costs 0.2 to 0.7 M input tokens per task. | Untested: reviewer sensitivity (one genuine catch is anecdotal), effect on bug rate, review of large diffs. Risk: false approval; a rejection was never staged. Recommend measuring catch rate on seeded defects before claiming it. |
| Stop, restart, retry and resume | HIGH VALUE | Long runs die with the app or the provider. A bare session loses the process. | Measured: T5 restart kept work, conversation and usage and resumed as attempt 2 in seconds; T1 retried only the reviewer after a provider failure, saving a full re-run (about 0.5 M developer tokens avoided, estimated). 100 iterations of failure and recovery with no invariant violation. | Untested: kill -9 with a native child alive in a native run (hermetic crash tests cover it), multi-hour runs. KEEP. |
| Usage and cost accounting | VALUABLE, partial | One place to see tokens and cost per issue, turn and model. | Measured: one usage row per turn, partial usage kept for interrupted and failed turns, unknown cost never shown as a number. Codex reports no cost, so about half of the native turns have no cost and a hard budget fails closed for Codex. | Untested: accuracy against provider invoices. Risk: users read the Claude-only sum as the total. Recommend showing "unknown" prominently in the dashboard. |
| Hard and warn budgets | UNVALIDATED in native, validated with mock | Stop before the next turn when a limit is hit and resume after raising it. | Measured with mock (stress and `TestHardBudgetStopsBeforeTheNextTurnAndResumesAfterARaise`); not triggered natively. | Untested natively. Costs of the turn in flight are not capped. |
| Knowledge bootstrap and role context | UNVALIDATED | Give the agents engineering standards and role context. | Measured: delivered (agents received the pack), but no run without the pack, so effect on quality is unknown. | Needs an A/B on the same tasks. Do not claim quality gains. |
| Delivery (accept, patch, branch, pull request) | UNVALIDATED natively | Turn an accepted result into a branch or patch. | Measured with hermetic tests only; the native tasks used a no-commit policy and were left for the Owner to accept. | Run one native accept and delivery before release. |
| Dashboard and run evidence | UNVALIDATED | See what ran, what it cost and why it stopped. | Measured: data is complete (conversation, turns, usage, evidence logs). Reading it in the UI is the Owner's review and was not judged here. | Owner review of the QA project in the real UI. |
| Provider failure explanation | VALUABLE after D-4 | The user knows to wait for a limit reset. | Measured: found by a real failure, fixed, verified by tests. | Not re-run natively. |
| Multi-harness choice per role | VALUABLE | Use the cheaper or stronger harness where it fits. | Measured: both harnesses worked in both roles. No comparison of quality or cost between them. | Untested: which pairing is better. |

## Overall

Core orchestration (isolate, execute, review, recover, account) works and is measured. Claims about better quality, lower cost or better outcomes than the harnesses used directly are not supported by this evidence. Product value verdict: **PARTIALLY VALIDATED**.

## What would validate the rest

1. The same five tasks on bare Claude and bare Codex sessions, scored by the same hidden tests, with tokens and time. 2. A seeded-defect review benchmark for catch and false-approval rates. 3. A with-and-without knowledge pack run. 4. One native accept plus delivery. 5. The Owner's dashboard review.
