# Engineering takeover: final report

Date: 2026-12-27. Branch `hardening/m1-alpha3`, PR #220 (draft). For the Owner, who decides on acceptance and merge.

**Result.** The code of all three objectives is on PR #220. Antra now works as Project -> Objective -> Issue with two Owner decisions: approve and accept. Nothing was merged, approved or accepted on the Owner's behalf.

**What is not proven.** No independent reviewer has read the takeover's changes. No real Claude or Codex agent has run on them, and nobody has gone through the Wails window. One benchmark target is missed.

**Before anything else:** the first objective, AEP-OBJ-1, is *running*. Pause it before integrating AEP-1 or AEP-2; section G says why.

## A. Takeover summary

| Topic | Outcome |
|---|---|
| Recovered agent work | AEP-7 kept after correction (`34911a4d`). AEP-12 repaired (`cb0db3bb`), then absorbed by the objective model. AEP-1 and AEP-2 were already integrated |
| New work | Objective model, Project Memory, context manifest and tools, discovery in the Tracer, evidence in the Overview, reviewed outcomes |
| Size since `a6e8d701` | Hand-written Go +10,600/−1,900 lines; frontend +1,100/−540; tests +9,800/−1,600 |
| Live database | Migrated by the Owner's own build at its normal start on 2026-12-27. Integrity and foreign key checks pass; Antra made its own backup first |
| Agent sessions | Lead, Developer and Reviewer keep separate native sessions. No path copies a parent's history. A test shows that the Lead's context does not grow with the work of its issues |

## B. Architecture simplification

A plan document used to be the initiative: it held the state, the conversation and the issues. Now the objective does, and the plan is one of its documents (ADR-027).

```mermaid
flowchart LR
  P[Project] --> O[Objective]
  O --> D[Documents: plan, design, report]
  O --> I[Issues]
  O --> C[Primary conversation]
  D --> E[Evidence of the plan]
  I --> X[Executions: Developer, Reviewer]
```

```mermaid
flowchart LR
  A[Owner approves] --> S[Antra starts ready issues]
  S --> R[Independent review]
  R --> G[Lead integrates, Antra verifies]
  G --> S
  G --> T[Delivery report]
  T --> Z[Owner accepts]
```

| Before | Now |
|---|---|
| Orchestration state on every document | On the objective only; the old columns are removed |
| Dependencies stored in two places | On the issue only |
| The Owner accepted every issue of a plan | One acceptance covers the report and all reviewed issues |
| "Reviewed" and "integrated" were reported by the Lead | Antra compares the reviewed change with the target branch |
| A restart or provider limit left work stopped | It continues by itself, without using up an attempt |

Two tables are new for objectives; nothing derived is stored. No workflow engine, event bus, broker or background indexer was added.

## C. Objective migration

| Objective | From | State in the live database |
|---|---|---|
| AEP-OBJ-1 Project context and repository intelligence | AEP-PLAN-1 | **Running**, follow-ups off, AEP-1 to 9 and 15 |
| AEP-OBJ-2 Objective management | AEP-PLAN-2 | Paused, follow-ups off, AEP-10 to 14 |
| Evidence and reports | AEP-PLAN-3 | **No objective.** The plan is named in code and commits, but no record of it was found, and none was invented |

- Approvals, dates, authors, documents, issues and executions are unchanged. Description and scope of both objectives are empty, because they are not guessed.
- Each objective keeps its plan's identifier, so nothing starts or is reported twice.
- Both objectives share one conversation, as their plans did. The Owner can separate them on the Objectives page.

## D. Implementation coverage

"Done" means implemented and tested on this branch. **It does not mean independently reviewed**; only AEP-1 and AEP-2 have an approving review.

### AEP-OBJ-1

| Requirement | Issue | Implementation | Verification | Outcome |
|---|---|---|---|---|
| CI repaired at the cause | AEP-1 | `06e910ff` | Review approved; CI | Done, awaits acceptance |
| Benchmark baseline | AEP-2 | `a6e8d701` | Review approved; two equal runs | Done, awaits acceptance |
| Section index, statuses, supersession | AEP-3 | `32a9c2e3`, migration 064 | Index equals its rebuild; upgrade tests | Done |
| Search and section reads in the CLI | AEP-4 | `32a9c2e3` | CLI tests; older calls keep working | Done |
| Context manifest and continuity | AEP-5 | `72d64f85` | Each continuation is told only what its session lacks | Done |
| Two read-only MCP tools, turn budget | AEP-6 | `72d64f85`, `3bc5b80d` | Both duties and both harnesses; other projects refused | Done |
| Repository map and navigation | AEP-7 | `34911a4d` | Links, tokens, limits, no process left behind | Done |
| Discovery in graph and Tracer, one guide | AEP-8 | `d1db622a` | DuckDB and frontend tests | Done |
| After-benchmark, role matrix, security | AEP-9 | `c89b4121`, [benchmark](context-benchmark-after.md) | Four roles, two harnesses, chat and execution | Done, **one target missed** |
| Integrated issues release dependents | AEP-15 | `5322d9e6`, `a2b3e04d` | Objective runs in order across a restart | Done |

**Missed target:** agents read 64% of the baseline bytes; the plan asked for at most 50%. The new search answers all 30 queries instead of 20, and those ten extra answers cost bytes. On the 20 queries both can answer, bytes fall by 59%. Prompt bytes rose by 35%.

### AEP-OBJ-2

| Requirement | Issue | Implementation | Verification | Outcome |
|---|---|---|---|---|
| Entity, migration, membership, CLI | AEP-13 | `5322d9e6`, migration 063 | Upgrade keeps every row; missing approval, another project and a cycle are refused | Done |
| One home conversation, notes delivered there | AEP-12 | `cb0db3bb`, then the objective model | Notes appear once and follow a move | Done |
| Approve, impact, lifecycle, accept | AEP-10 | `5322d9e6`, `2e428811` | Changed scope, report or review is refused; repeating accepts nothing twice | Done, two deviations below |
| Reviewed outcomes for the same objective | AEP-10 | `7a437dd8` | Scripted agents: a sibling issue finds it, an unrelated one does not | Done |
| Approval and acceptance views, card | AEP-11 | `2e428811` | Frontend tests | Done |
| Evidence in the Overview | AEP-11 | `26b292d6` | Binding and frontend tests; viewed in Chrome with sample data | Done |
| Composer, properties, board filter and groups | AEP-14 | `2e428811` | Frontend tests | Done |

Deviations from the plan's text:

1. The Owner cannot relabel a change from material to minor. The Owner approves the change instead, which has the same effect in one step.
2. The acceptance names the report revision and each issue's review, but not the evidence numbers. Evidence added while the page is open does not stop it.

### Evidence and reports (scope of AEP-PLAN-3)

Work recovered from PRs #250 and #251 (AEP-42, AEP-43): append-only evidence, CI results that Antra reads itself, and report documents with a verdict. The Overview now shows the latest ten records. Screenshots are listed but not displayed.

## E. Code integration

- All commits are on PR #220. No force-push, new PR or merge.
- **CI on `26b292d6`:** at the time of writing, every finished job passes, including the macOS package; the SQLite race job was still queued. Later commits are checked on the PR.
- Three earlier macOS package runs ended as "failure" because GitHub had no runner within 15 minutes. They did not run.

| Local check on the final code | Result |
|---|---|
| `go vet ./...`, `gofmt`, layer and mock-isolation checks | Pass |
| SQLite store; `tests/execution` (212 tests); chat, CLI, `cmd` and workflow tests; DuckDB | Pass |
| Race detector on memory, handlers, chat and context benchmark | Pass |
| Frontend typecheck, 145 tests, build | Pass |
| Lint, vulnerability scan, secret scan, full race run | CI only |
| Real providers, Wails window | **Not run** |

Some tests have fixed time limits and can fail when the whole machine is busy; each passed when run alone.

## F. Disk recovery

| | Before | After |
|---|---:|---:|
| Free space at the start of the takeover | 31 GiB | |
| Free space before and after the cleanup | 26 GiB | **45 GiB** |
| Go build cache | 18 GB | 0 |
| npm cache | 2.6 GB | 1.9 GB |
| Worktrees registered besides the main checkout | 14 | 4 |

- **Removed:** six old worktrees of the AEP-01 and AEP-02 trials. No Antra record names them, and each matched its saved snapshot first.
- **Not removed by the takeover:** the folders `50438165`, `m1-completion`, `pr79` and `pr82-m1-completion` were already gone, deleted two minutes after they were saved. Only their stale Git entries were pruned. Files that Git ignores in them were not saved.
- **Kept:** the worktrees of AEP-1, 2, 7 and 12, which Antra's records use; every branch; and `.worktrees/ENGINEERING_KNOWLEDGE_BENCHMARK_CLAUDE.md`, which is in no commit.
- **Restore:** `git worktree add <path> refs/takeover/<name>`. These references are local only.
- The next Go build is slower once, while the cache fills again.

## G. Acceptance readiness

**Ready for the Owner's acceptance test, not for merge.** Do the steps in this order.

1. **Pause AEP-OBJ-1** on the Objectives page. While it runs, integrating AEP-1 or AEP-2 would release their dependents, and Antra would start paid agents on work that is already on this branch.
2. **Rebuild from the head of PR #220 and restart.** The running build lacks the evidence section and reviewed outcomes. No new migration runs; the search index is rebuilt once at the start.
3. **Try it in the window:** open both objectives, the board grouped by objective, a new issue with an objective, a chat, Workspace, Code Review and the Tracer.
4. **Decide on review.** The takeover's code has no independent review. Recommended: have it reviewed before the merge.
5. **Close the implemented issues.** With both objectives paused, move AEP-3 to 9 and 15, then AEP-10 to 14, to Done. They then have no outcome in Project Memory, because no execution was accepted.
6. **Get one delivery report per objective.** Ask the Lead for it; this is a paid chat turn. The verdict should be `LIMITATIONS`: the missed target and the missing native run.
7. **Accept each objective**, which also accepts AEP-1 and AEP-2. Then decide on the merge.

Known limits:

- Objectives that change the same files are not detected; order them with a dependency.
- Follow-up turns run only while Antra is open.
- A reviewed change that was altered during integration is not recognised.
- There is no QA role; QA uses the Reviewer's access.

## H. Next dogfooding scenario (proposal only)

**Objective:** show evidence screenshots in the objective Overview. It is small, visible, and uses the whole path.

| Issue | Depends on |
|---|---|
| Read one evidence record with its image through the desktop | none |
| Show the image in the Overview | the first |

Write the plan with the Lead, approve once, and turn follow-ups on. Restart Antra once while an issue is running.

It succeeds if the Owner decides only twice, the second issue starts by itself after integration, the restart costs no attempt, and the second Developer finds the first issue's reviewed outcome.

## Engineering Knowledge compliance

- **Baseline:** `anvh2/engineering-knowledge` 1.0.0, commit `4a278a7f1ee2d0ec195b18419e8b12e7e23eda75`, 44 entries, all approved. It is the revision Antra's own records name. It was read only.
- **Applied:** the engineering DNA; roles developer, architect, reviewer and lead; standards general, autonomy, security, delivery, architecture, database, go, testing, observability, typescript and code-review; the database guides; go-service guides 04 to 09b.
- **Not loaded:** go-service guides 03 and 10, the team profile and the code-review skill.

| Violation found and corrected | Rule |
|---|---|
| Orchestration changed state without a declared transition table | ARC-07 |
| Dependencies and orchestration stored twice | ARC-07, ARC-10 |
| A separate table for a fact of one execution | DB-16, ARC-02 |
| Error logging hidden in a helper | GO-11, GO-18 |
| Several fields of a long literal on one line | GO-19 |
| Documentation described the old model | ARC-06 |
| The repository map listed file names that hold a secret | Security standard |
| An objective depended on another module's notification to wake up | ARC-07 |

| Remaining exception | Reason |
|---|---|
| Same-project rule of `issues` enforced by trigger, not a composite key | SQLite would have to rebuild the most referenced table |
| Existing `ix_` index names | Renaming gives nothing and adds migration risk |
| Hand-written test fakes (TST-08), error catalog in `internal/pkg/erp` (GEN-06) | Existing structure, outside this mission |
| No independent review | Paid agents were not authorized |

Decisions and limits are in [ADR-027 and ADR-028](../decisions.md); the working record is [objective-takeover.md](../objective-takeover.md).
