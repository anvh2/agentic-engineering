# History

Status: **Historical**. Everything under this folder is a dated snapshot. It was true at its date and is kept as evidence: measurements, decisions in context, audits and lessons. Package names, table names, schema versions and line references may no longer match the code. For the system as it is, start at the [documentation map](../README.md).

Files keep their content; only their location and link targets changed in the 2026-12-15 consolidation (most came from `docs/v2/`). A banner at the top of every page gives its date and links back to the current documentation; some banners also say what has changed since.

| Page | Date | Why keep it |
|---|---|---|
| [progress.md](progress.md) | 2026-11-26 to 2026-12-13 | The V2 progress log, newest first. Opens with a note on the state at 2026-12-15. |
| [system-baseline-2026-12-13.md](system-baseline-2026-12-13.md) | 2026-12-13 | Architecture before the final PR #207 model change. Its measurements (section 8) and simplification audit (section 7) are still cited. |
| [pr207/owner-baseline.md](pr207/owner-baseline.md) | 2026-12-13 | The Owner's decisions that shaped the current models and conventions. |
| [pr207/owner-review-register.md](pr207/owner-review-register.md) | 2026-12-13/14 | Why the merged code looks as it does: decisions, deviations and behaviour changes of PR #207. |
| [pr207/qa/](pr207/qa/README.md) | 2026-12-14 | QA and release qualification of PR #207: strategy, inventory, traceability, defects, packaging. |
| [sqlite-architecture-v55.md](sqlite-architecture-v55.md) | 2026-12-13 | Table inventory at schema 55, migration history and DuckDB measurements. |
| [m1-extensibility-hardening.md](m1-extensibility-hardening.md) | 2026-12-12 | Decided proposal; H1 became ADR-016. |
| [m1-acceptance-runbook.md](m1-acceptance-runbook.md) | early 2026-12 | M1 native acceptance runbook; replaced by [testing](../engineering/testing.md). |
| [evidence/](evidence/README.md) | 2026-11-26 onwards | Dated audits, acceptance reports, native run records and approved designs, indexed by topic. |

Decisions that are still in force are the ADRs in [architecture/decisions.md](../architecture/decisions.md), not these pages.
