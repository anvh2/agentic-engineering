# Objective takeover: handoff record

The one progress and recovery record of the engineering takeover on PR #220 (`hardening/m1-alpha3`). Update it after each phase. On resume, read this file, `git log` and the working tree; do not repeat the audit.

## Mission in one paragraph

Make Antra simpler and dependable enough for real engineering work: Project -> Objective -> Issue, with the plan as a document of its objective; deterministic orchestration; two Owner decisions (approve, accept); separate agent sessions; all three objectives reconciled. No merge to `master`, no new PR, no live database edits, no paid agents, no approval or acceptance on the Owner's behalf.

## Status

| Phase | State |
|---|---|
| 0-1 Inventory and recovery of agent outputs | Done. AEP-7 kept (`34911a4d`), AEP-12 repaired (`cb0db3bb`), then superseded by the objective model. Neither has a completed independent review of its final artifact |
| 2-3 Objective model | Done in code: migration 063, models, store, service, CLI, desktop, frontend, Lead guides, ADR-027. The Owner's own build of 2026-12-27 migrated the live database at its normal start |
| 4 Context intelligence | AEP-1 to AEP-9 done in code. One target of the plan is missed: bytes read are 64% of the baseline, not half ([benchmark](evidence/context-benchmark-after.md)) |
| 5-6 Orchestration and governance | Done with the objective model: two Owner decisions, verified integration, automatic resume after interruptions, follow-ups on by default. Session audit done: no path clones a parent's history. Each execution and chat starts or resumes a native session of its own; `/btw` is a one-shot session with a recap of about 3 KB and at most 4 KB of the running turn's output |
| 7 Reconciliation, traceability matrix | Done, in the final report. One gap was found and closed: reviewed outcomes for the same objective (AEP-10) |
| 8 UX | Objectives as a view of Working, documents grouped by objective, one decision at a time, evidence of the plan in the Overview (ADR-029) |
| 9 Cleanup | Done: six unused worktrees and the Go build cache. Every removed worktree is kept under the local references `refs/takeover/*` |
| 10-12 Verification, CI, final report | Done locally; CI of the last commit is on the PR. Native acceptance is the Owner's |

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
| Orchestration and follow-up changes without a declared transition table | ARC-07 (MUST) | Corrected in `models` |
| Struct literals of more than four fields with several on a line | GO-19 (MUST) | Corrected in every Go file changed since `a6e8d701` |
| `document` service hides logging in a helper | GO-11, GO-18, Owner rule | Corrected when the service was split |
| Documentation described the plan model | ARC-06 (MUST) | Corrected: ADR-027, system baseline, CLI and storage documents, Lead guides |
| The orchestration worker relied on another module's notification to wake an objective that waits for a dependency of another one | ARC-07 | Corrected; the regression test fails without the fix |

## Decisions that shape the remaining work

- `objectives` and `objective_events` are the only new tables. The latest `APPROVED` event is the authority for execution and holds the exact snapshot.
- `issues.objective_id` groups; `issues.approval_id` authorizes. Antra starts only planned issues of a running objective.
- An imported objective keeps its plan's UUID, so start keys and note keys do not change and nothing starts or is reported twice after the upgrade.
- A dependency is released when it is done, or when it is planned, reviewed and its exact reviewed snapshot was found in the target branch.
- Lead, Developer and Reviewer keep separate native sessions; the Lead receives outcomes, not histories.
- The scope of the third original plan (`AEP-PLAN-3`, evidence and reports) exists in code but no plan record was found. It is a documented migration exception; no record is invented.

## Verification so far

State of the tree on 2026-12-27, macOS, unless a row says otherwise.

| Check | Result |
|---|---|
| Frontend typecheck, 139 tests, build | Pass. The two Chrome layout tests can time out when the whole machine is busy; both pass alone and in CI |
| Every Go package without the race detector, `tests/execution` (207 tests) and the SQLite store included | Pass |
| Race detector: handlers, objective, document, chat, repository, workspace, `cmd`, `tests/cli` | Pass |
| Race detector: whole `tests/execution` and store | In CI only; too slow for one local run |
| `go vet ./...` with and without `agentmock`, `gofmt` | Pass |
| Context manifest and tools (AEP-5, 6): all Go packages, `tests/execution` (210 tests), the store, the DuckDB and AgentMock suites; race detector on the changed packages | Pass. `TestNativeChatIsStoredAcrossRestarts` failed once when the machine was busy (its login probe has a fixed time limit) and passes 3 of 3 alone |
| Codex chat tools (AEP-6): changed packages with the race detector, `tests/chat`, `tests/collaboration`, DuckDB context test, frontend | Pass |
| Discovery stage and guide (AEP-8): all Go packages, `tests/execution` in four parts, DuckDB, frontend (144 tests, build) | Pass |
| Role matrix, secret and access tests, benchmark (AEP-9): `tests/chat`, `tests/contextbench`, the role matrix, repository and handler packages | Pass; two benchmark runs agree |
| Evidence in the Overview: frontend typecheck, 145 tests, build; handler and `cmd` packages; section looked at in Chrome with sample data | Pass |
| Reviewed outcomes (AEP-10): store, `tests/execution` (212 tests), chat, CLI, workflow, DuckDB; race detector on memory, handlers and chat; benchmark repeated with equal ranks, counts and bytes | Pass |
| Working, Objectives and Documents simplified (ADR-029), frontend only: typecheck, 150 tests, build; screens looked at in Chrome with sample data at 1280, 900 and 700 px | Pass |
| Migration 063 on a private copy of a version 62 database | Applies; foreign key and integrity checks pass; dependencies, approvals and their dates unchanged |
| Live database after the Owner's start (read-only copy) | Schema 64; integrity and foreign key checks pass; Antra made its own backup first |
| Native run with real providers, Wails window | Not run; the Owner's acceptance |

CI on `2e428811` failed on tests that only fail on Linux without a Git identity, on test data without the new column, and on the missed wake-up named above. All three are corrected. The macOS package job of that commit got no runner and was cancelled by GitHub after 15 minutes.

## Before anyone integrates AEP-1 or AEP-2

After the upgrade the first objective is running. `antra issue integrate` on AEP-1 or AEP-2 would release their dependents, and Antra would start paid agents on issues whose work is already on this branch. Pause that objective first, settle the implemented issues, then integrate and accept.

## Next step

The implementation, the reconciliation of the issues and the cleanup are done; the [final report](evidence/objective-takeover-report.md) has the coverage per issue. What remains is the Owner's: section G of that report. If CI of the last commit shows a regression, fix that first.
