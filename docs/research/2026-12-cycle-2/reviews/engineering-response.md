# Engineering response to the cycle-2 cross-reviews

Written 2026-12-15 by the Engineering role. Covers every item addressed to Engineering in:

- `reviews/product-review-of-engineering.md` (D1-D12 for the docs PR, A1-A12 for the audit, and the notes in its "Facts versus inference" paragraph);
- `reviews/engineering-review-of-product.md`, section 7 "Docs PR technical accuracy" (its D1-D6, written here as ER-D1..ER-D6 to avoid a clash), and the three product limitations its summary names.

Results:
- Docs branch `docs/consolidate-2026-12`: new head `d2fa8929`, one commit on top of `c561e341`, documentation only. Link checker: 442 relative links, 0 broken.
- Bundle and patch regenerated in `docs-pr/`. `PR.md` has a new "Review" section. `discrepancies.md` has new rows 22-24.
- Audit: `audit/audit-report.md` and `audit/findings.csv` updated (A-17 raised to Medium, A-20 added).

Every code claim added in response was re-checked at `51554ae5` before it was written.

## Docs PR: product review

| Item | Severity | Result | What was done / why |
|---|---|---|---|
| D1 `release.md` says existing data is kept | blocking | **Applied** | The line now says a pre-057 data directory is emptied on first launch, that a `.bak` and report are left and the app does not say so, and that a fresh install is unaffected. I added one point the review's wording did not have: putting the `.bak` back does not help with this build, because the next launch upgrades it again, so the old rows can be read only with an earlier build or SQLite tools. The paragraph says it must be revised after the A-01 decision. |
| D2 history pages without a banner | blocking | **Applied** | A recount found **59** of 68 pages without a real banner (the review counted 49; some pages only contain the word "historical" further down, such as `pr83-final-audit.md`, which calls itself "the single authoritative current report"). All 59 now start with `> **Historical** (dated …). Kept as evidence; may not match master. Current docs: [map](…)`. The date comes from the filename or header, PR #207 QA pages say "2026-12-14, PR #207 head 035bff08", and 11 pages with no date use their last content commit ("last changed …"). Bodies unchanged: the diff adds 119 lines and removes 0. `history/README.md` now describes the banner accurately, so `docs/README.md:3` is true as written. |
| D3 "small team lead" | should fix | **Applied** | Single user per installation, no shared projects or team review. Stated as intended, not measured. |
| D4 known limitations | should fix | **Applied, extended** | New "Known limitations (Current)" section with code citations: Codex cost unknown and refused under a HARD budget (and the app's own suggestion is HARD); Claude cost is an estimate; knowledge pack and two agents required (with the checklist gap); cross-vendor review not enforced; `gh` required and maybe not found from Finder; Benchmark V1 token overhead; NO-GO for unattended use; no exportable evidence record; first launch over older data; licence #132; Apple Silicon only. |
| D5 what has been measured | should fix | **Applied** | Benchmark V1 and PR #207 QA, dated, with links and no interpretation; notes neither was repeated on master. |
| D6 install and first run | should fix | **Applied** | Section in `product/overview.md`, linked from the map and the release checklist. The Gatekeeper and log steps say they are pending A-03 and A-05. The Gatekeeper wording is marked as standard macOS behaviour, not checked on this build. |
| D7 release checklist; "CI on master" | should fix | **Applied** | Tag after CI on the merged PR's head and a native run recorded for the SHA. Two checklist items added (install over older data; Finder launch through to a draft PR), plus a check that the install steps still match. |
| D8 README requirements | nit | **Applied** | |
| D9 "different Reviewer" | nit | **Applied** | In README and overview: different agent, same or different harness; Antra does not require a different harness. |
| D10 duplicated rules | nit | **Applied** | `conventions.md` and `knowledge.md` now point to AGENTS.md. I did not write new "why" text for each rule, because no source in the repository states the reasons and inventing them would be worse than leaving them out. |
| D11 `decisions.md` title; `codex-analysis.md` | nit | **Applied, corrected** | H1 renamed. The review says `codex-analysis.md` was "never committed"; git history shows it was added in `6cc2ec8c` and removed in `d38646ac` (2026-12-12). The note says that. |
| D12 labels | nit | **Applied** | `acp-adapter-licenses.md` is labelled Current; the Benchmark V1 report has a Historical banner. |

## Docs PR: engineering review, section 7

| Item | Severity | Result | What was done / why |
|---|---|---|---|
| ER-D1 AGENTS.md race timeout | should fix | **Applied** | `go test -race -timeout 45m ./...`, with the reason and the Linux note. |
| ER-D2 understated durations | should fix | **Applied** | `testing.md` uses the figures from `audit/test-output/SUMMARY.md`, checked against the raw `go test -json`: `internal/store/sqlite` 880 s, `tests/execution` 2031 s (1938 s with `-tags integration`), whole race suite 2229 s. It says these were measured on 4 CPUs with overlapping runs, so they are an upper bound. README and `app/README.md` give the whole-suite figure. |
| ER-D3 ADR-018 D3 and ADR-008 vs migration 057 | should fix | **Applied as instructed** | ADR text not rewritten. There are dated "Status note (2026-12-15)" lines under ADR-008 and ADR-018, a status note under the status index, and both index rows point to it. The notes cite `057_target_models.sql:290,318-330,358-359`. The index header now says the notes exist. |
| ER-D4 Linux failures not in READMEs | nit | **Applied** | README, `app/README.md`, `testing.md` (20 tests, the error text). |
| ER-D5 `cmd/acceptance.go` | nit | **Applied** | |
| ER-D6 `tests/fixtures` | nit | **Applied** | |

## Audit: product review

| Item | Severity | Result | What was done / why |
|---|---|---|---|
| A1 one go/no-go, define internal alpha | blocking | **Applied** | Summary point 6 and the readiness section now give one verdict and one must-have list (1, 2, 3, 4, 5, 7, 9, 10). It defines founder-only, internal (invited) and external alpha, and a column says what a founder-only alpha could defer. "Each is a small change" was removed. A founder checklist (Decide / Approve spend / Engineering does) gives effort estimates labelled as Inference. |
| A2 new first-run finding | should fix | **Applied (verified)** | **A-20 (Medium)** in the report and CSV. Verified at `51554ae5`: `overview.ts:50-53` (the review said 49-53; the steps array starts at 50), `done: agents.length > 0`; `start.go:283-305`; no knowledge source by default (`context_builder.go:170-178`); messages at `errors.go:116-117`. Should-have (criterion 12). |
| A3 default knowledge pack as a must-have | should fix | **Applied** | Criterion 10 is a must-have with status Unknown. A-07 explains why: knowledge is required, so a failing pack blocks every Go Execute. The code fixes stay Medium. |
| A4 budget guidance as a must-have | should fix | **Applied** | Criterion 9 is a must-have (text change only). A-06 stays Medium. Fixed a line reference (`readiness.ts:56`, not 55). |
| A5 A-05 depends on the audience | should fix | **Applied** | Must-have for invited testers, should-have for founder-only. The impact is narrowed to startup and the generic error. |
| A6 who A-01 affects | should fix | **Applied** | Only pre-057 data directories are affected (founder, internal testers). The finding lists what can and cannot be re-created. |
| A7 decision 1 trade-offs | should fix | **Applied, extended** | Five options, each with its trade-off and effort: (a) new directory, (b) notice, (c) silent (not acceptable), (d) carry setup through 057, and (e) (a) plus an explicit one-time export and import of setup, which is the path that keeps the founder's setup without reversing 057. Recommendation: (a), or (e) rather than (d) if keeping the setup matters. |
| A8 value column is judgement | should fix | **Applied** | Column renamed "Engineering judgement (Inference; no user evidence)". The cells that asserted user behaviour were reworded, and the Acceptance cell now agrees with A-17. |
| A9 A-17 to Medium | should fix | **Applied** | I agree. Moved to Medium (product), not a release blocker; CSV updated; should-have criterion 13. |
| A10 plan-limit cost, licence #132 | should fix | **Applied** | Both added to Product limitations. Readiness criterion 11 (licences, external alpha). |
| Facts vs inference: "costs a few dollars", "looks hung" | (note) | **Applied** | Marked as an estimate and as an Inference. |
| A11 severity scale | nit | **Applied** | Defined under Method, including "Medium (product)". |
| A12 paths after the docs PR | nit | **Applied** | Mapping added under Method. |

## Audit: product limitations named by the engineering review

| Item | Result | Evidence checked |
|---|---|---|
| Cross-vendor review not enforced | **Applied** (Product limitations) | `start.go:283` checks only assignee ≠ reviewer |
| Codex cost stored UNKNOWN; Claude cost an estimate | **Applied** | `budget.go:79-82`; `codex_test.go:98` asserts no cost estimate |
| No exportable evidence record | **Applied** | `delivery/engine.go:396`, a one-line PR body naming the snapshot |

## Not applied

Every item was applied, fully or with a correction. Partial points:
- D10: no rationale text was invented (see above).
- D11 and D2: the review's facts were corrected (the file was committed once; the number of pages without a banner is 59, not 49).
- ADR-018 and ADR-008 were left unchanged in substance, as instructed.
