# Research cycle 2 (December 2026): audit, market, users, strategy

Status: **proposals for the founder.** Nothing here changes Antra's direction, roadmap or code until the founder decides the Product Decision Records. Written 15-16 Dec 2026 against master `51554ae5`.

| Deliverable | File |
|---|---|
| Executive summary (Vietnamese) | [executive-summary-vi.md](executive-summary-vi.md) |
| Engineering audit report | [audit/audit-report.md](audit/audit-report.md), [findings.csv](audit/findings.csv), test evidence in [audit/test-output/](audit/test-output/SUMMARY.md) |
| Market and competitive landscape | [market/market-landscape.md](market/market-landscape.md), [sources](market/sources.csv) |
| User segmentation and discovery | [users/evidence-review.md](users/evidence-review.md), [users/user-segments.md](users/user-segments.md), [users/validation-kit.md](users/validation-kit.md) |
| Product strategy proposal | [strategy/strategy-proposal.md](strategy/strategy-proposal.md) |
| Product Decision Records (proposed) | [strategy/pdrs.md](strategy/pdrs.md) |
| Cross-reviews between the engineering and product roles | [reviews/](reviews/) |

Notes for readers:
- Paths written as `aerl/...` (for example `aerl/findings/F-006`) refer to the research lab's own workspace, which is not in this repository.
- Tests ran on Linux only. macOS, the Wails build and native harness runs were not run. Large raw logs (`coverage.out`, full race logs) are kept in the lab workspace; this folder carries their summaries.
- Third-party figures carry their source and who funded them. "None found" in the market report is not proof that none exists.
