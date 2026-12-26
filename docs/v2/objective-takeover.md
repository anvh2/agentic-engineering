# Objective takeover: handoff record

The one progress and recovery record of the engineering takeover on PR #220 (`hardening/m1-alpha3`). Update it after each phase. On resume, read this file, `git log` and the working tree; do not repeat the audit.

## Mission in one paragraph

Make Antra simpler and dependable enough for real engineering work: Project -> Objective -> Issue, with the plan as a document of its objective; deterministic orchestration; two Owner decisions (approve, accept); separate agent sessions; all three objectives reconciled. No merge to `master`, no new PR, no live database edits, no paid agents, no approval or acceptance on the Owner's behalf.

## Status

| Phase | State |
|---|---|
| 0-1 Inventory and recovery of agent outputs | Done. AEP-7 kept (`34911a4d`), AEP-12 repaired (`cb0db3bb`), both pushed. Neither has a completed independent review of its final artifact |
| 2-3 Objective domain | In progress. Migration 063, models, contract and store are written; service, CLI, desktop, frontend and tests follow |
| 4 Context intelligence | AEP-1, AEP-2, AEP-7 done; AEP-3, 4, 5, 6, 8, 9 open |
| 5-6 Orchestration and governance | Designed with the domain; open |
| 7-12 Reconciliation, UX, cleanup, verification, report | Open |

## Engineering Knowledge baseline

- Authority: `anvh2/engineering-knowledge`, `main`, version **1.0.0**, commit **`4a278a7f1ee2d0ec195b18419e8b12e7e23eda75`**, 44 entries, all approved. Antra's own records name the same revision.
- A local checkout may be on an unmerged branch with uncommitted edits. Read documents with `git show 4a278a7f:<path>`, never from its working tree, and never change that repository here.
- Loaded so far: engineering DNA; the developer, architect, reviewer and lead roles; standards general, autonomy, security, delivery, architecture, database, go, testing, observability, typescript, code-review; guides database schema design, schema documentation, transactions and migrations, go-service 04 services and 05 persistence. Load others only when the work needs them.
- The project's own rules (`AGENTS.md`, `owner-baseline-pr207.md`, `decisions.md`) apply on top.

### Compliance review of the work so far

| Finding | Rule | State |
|---|---|---|
| A table for integration records, a fact about one execution's snapshot | DB-16, ARC-02 | Corrected: part of the execution's typed checkpoint, written only by the workflow service (ARC-07) |
| Dependencies kept in both `issues` and `document_links`; orchestration and follow-ups left as dead columns of `documents` | ARC-07, ARC-10 | Corrected: moved once, old columns removed |
| Same-project rule by trigger | Owner baseline: composite foreign key first | Corrected for `documents`. Exception for `issues`: SQLite adds a composite key only by rebuilding the most referenced table |
| 13 event kinds, several JSON-like columns, `ix_` index names, no index or JSON examples | GEN-01, DB-14, DB-23 | Corrected in the new schema; names of existing indexes are kept |
| Orchestration and follow-up changes without a declared transition table | ARC-07 (MUST) | Corrected in `models`; tests open |
| Struct literals of more than four fields with several on a line | GO-19 (MUST) | Corrected in the new store files and `nav_test.go`; other files changed by AEP-12 follow as they are adapted |
| `document` service hides logging in a helper | GO-11, GO-18, Owner rule | Open: corrected when the service is split |

## Decisions that shape the remaining work

- `objectives` and `objective_events` are the only new tables. The latest `APPROVED` event is the authority for execution and holds the exact snapshot.
- `issues.objective_id` groups; `issues.approval_id` authorizes. Antra starts only planned issues of a running objective.
- An imported objective keeps its plan's UUID, so start keys and note keys do not change and nothing starts or is reported twice after the upgrade.
- A dependency is released when it is done, or when it is planned, reviewed and its exact reviewed snapshot was found in the target branch.
- Lead, Developer and Reviewer keep separate native sessions; the Lead receives outcomes, not histories.
- The scope of the third original plan (`AEP-PLAN-3`, evidence and reports) exists in code but no plan record was found. It is a documented migration exception; no record is invented.

## Verification so far

| Check | Result |
|---|---|
| Race tests of every package AEP-7 and AEP-12 changed, `internal/store/sqlite` included | Pass at `cb0db3bb` |
| Frontend unit tests at `cb0db3bb` | Pass |
| Migration 063 on a private copy of a version 62 database | Applies; foreign key and integrity checks pass; dependencies, approvals and their dates unchanged |
| Tree with the objective work in progress | Store, models and contract build; the services above them do not yet |
| Lint, full Go suite, Wails build, CI on the pushed commits | Not checked yet |

## Next step

Create `internal/service/objective` from the orchestration, follow-up and link code of `internal/service/document`, then the CLI, desktop bindings and `cmd` wiring, until the tree builds and the migrated tests pass.
