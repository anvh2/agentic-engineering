# Response to the strategy cross-reviews

Reviews: `product-review-of-strategy.md` (P-1..P-20) and `engineering-review-of-strategy.md` (E-1..E-15, N1-N4). Both approved the direction with blocking fixes. Files changed: `strategy/strategy-proposal.md`, `strategy/pdrs.md`, `executive-summary-vi.md`, `users/validation-kit.md` §6.3.

## Blocking
| Item | Resolution |
|---|---|
| P-1 kill criteria not quoted in full | SP §7 now quotes kit §5 for H1, H2, H3 (request reduction as the gating item), H5; the lab's own extra criterion is labelled as not in the kit |
| P-2 plan samples differ from kit | SP §7 uses 150 qualified / ≥60 SEG-A, adds 6 SEG-C interviews, same-vendor arm, up to 48 paid executions; O3 evidence quotes H2; O5/O7 thresholds marked new, to pre-register before day 61; PDR-005 lists ~34 interviews, ~$1.6-2.2k + $500 draw, execution cap |
| P-3 Vietnamese summary | Stop criteria added (§6); PDR-005 is decision 8; inference no longer stated as fact; "tự tài trợ" replaced by vendor-funded wording |
| P-4 personas | Marked hypothetical composites; Lan's pain "(to test, H4)"; success lines illustrative |
| E-1 NSM | SP §6 uses the 14-day-lagged proxy with caveats; query added to kit §6.3; PDR-004 says it is a proxy until the defect record exists |
| E-2 state-machine changes | O6 is a scripted benchmark runner outside the app; O3 escalation is a UI-only state from the recorded cause; PDR-003 keeps persisted WAITING conditional |
| E-3 PDR-007 depends on PDR-012 | Stated in PDR-007, PDR-003 and the keep/improve table |

## Should-fix (all applied unless noted)
- P-5..P-16: vendor-app wording with S-ids; U-S08 caveats (shares sum to 102%, method unpublished, H6); inference labels in Q2/Q3/Q5/Q7 and the value proposition; Benchmark V1 1.1-2.9x tokens added beside F-006; ICP requires paying for both plans, seniority from interviews; Augment Intent and Entire added, Q4/Q6 scheduled in days 1-30 with a re-decision rule; vendor tripwire paragraph in §8; Option E added with PDR-020; V1.1 moved to Now/days 1-30 and PDR-005 timing reconciled; PDR format line and §-references fixed; Option B/D wording softened; Vietnamese wording ("nhà sáng lập", "nghiệm thu" throughout, jargon explained, **Đề xuất** label, "hơn 20").
- E-4..E-15: PDR-006 options replaced with the reviewer's four; acceptance summary marked as mostly existing (2-4 days); defect record = reopen reason; Codex estimate 3-5 days, plan share by diary, ADR-006 "proposed"; "Claude $" is the CLI's API-price estimate; no acceptor identity stored; F-006 predates #207, V1.1 in days 1-30; M2 readiness caveat; shadow logging only once the defect record exists; #197 reduces to the Codex estimate; Option A cost 5-8 engineer-weeks; "688 pass, 20 fail, 4 skip"; Benchmark V1 anecdote added in Q7.
- Nits N1-N4 applied (recommend WARN; "refuses to accept or deliver a tree that changed after the approved review"; Vietnamese "chưa merge"). N2 (attempt still shows FAILED on escalation) is noted in the UI-only escalation design for Alex, not in the summary.
- P-17..P-20 nits applied where they touched changed text.

## Not changed
- The recommendation itself (A with C, B deferred, D conditional) stands; both reviewers' steelman sections support a bounded 90-day bet, now stated as such.
