# PR #207 hardening: findings and evidence

Branch `refactor/service-modules`, 2026-12-13. Feature development was frozen; the pull request is not merged. Standards: [engineering-knowledge](https://github.com/anvh2/engineering-knowledge) at `4a278a7`. The structural refactoring is described in the pull request and in [system-baseline.md](../../architecture/system-baseline.md); this file records what the hardening loop on top of it found.

## Findings fixed

| Finding | Where it came from | Commit | Regression test |
| --- | --- | --- | --- |
| The schema upgrade could stop half way, and execution-less history blocked it | upgrade audit | `e8c8828d` | `internal/store/sqlite/upgrade_test.go` |
| A crash could leave a half-written record that every start then tripped on | test run | `711dede2` | beside the code |
| New tables, columns and indexes had no comment (DB-23); the SQLite pool limits were not configurable (DB-07) | standards review | `218260fb` | `config/config_test.go` |
| `Manager.Close` returned while an adapter installation was still running (GO-06) | standards review | `9cf58ffa` | `internal/external/acpadapter` |
| Struct literals built inside calls (GO-20), nested error handling and loggers chained at the call site | standards review | `089c0517`, `f7a81271` | none, style only |
| The first-run Overview lost its page padding | application test | `762fa1fd` | `frontend/tests/readiness.test.mjs` |
| "No repositories linked." was shown beside repositories found in a scanned folder | application test, also on `master` | `f486165d` | `frontend/tests/projects.test.mjs` |
| The knowledge preview reported role documents that a custom role never receives | application test, also on `master` | `291ef92f` | `frontend/tests/knowledge-source.test.mjs` |
| The trace dropped the run's cause and every turn limit: the store refused the record and reported the pipeline degraded | application test, also on `master` | `bd78e301` | `tests/execution/tracing_test.go` |
| The new issue form lost the first character typed into the title or description | application test, also on `master` | `c6499600` | **none**: the frontend tests have no DOM library; checked by hand in the running app |
| Variables shadowing imported packages (GO-02); a telemetry lookup on an uncancellable context (GO-05); a decision record naming a renamed test file (ARC-06) | standards review | the commit that adds this file | existing tests |

## Application test

The desktop app ran with scripted agents (`-tags agentmock`, no native process and no paid inference) on an isolated `HOME` and data directory, against two scratch repositories. Driven through the interface:

| Area | Exercised | Result |
| --- | --- | --- |
| Project | create, scan a folder, switch between two projects | pass; issues, traces and conversations stay in their project |
| Team | roles, two agents, deactivate and reactivate, delete an agent with history | pass; the delete is refused with the reason |
| Knowledge | sync the public pack (44 documents), open a document, per-agent preview | pass after `291ef92f` |
| Settings | cost budget, both enforcement modes | pass; a hard budget that cannot be measured stops before the turn and says why |
| Working and execution | preflight failure, retry, fresh start, review with changes requested, stop, Director changes, missing reviewer | pass |
| Delivery | local commits and patch export, checked with git | pass; `main` untouched, the patch applies |
| Observability | executions, usage and cost, tracer | pass after `bd78e301` |
| Chat | one direct message | pass |
| Restart | restart with finished work; application killed during a turn | state kept; the execution returns as interrupted and completes on retry |

Not exercised: a native Claude or Codex turn, pull request delivery (needs a remote), Jira and GitHub import (marked "Coming soon").

A production `wails build` on macOS starts on an empty data directory at schema 50 with a clean integrity and foreign key check.

## Upgrade from a released database

A private copy of a schema 37 database was upgraded to 50 with the final code: integrity check `ok`, no foreign key violation, and every compared table matched the original. The copy, its counts and its report stay outside the repository. The original file was not opened and its checksum did not change. Failure and recovery (process killed during the upgrade, restore from the snapshot) were exercised on copies with the code of `e8c8828d`; the later changes to migrations 044–050 are comments only.

## Observed and left as they are

All of these behave the same on `master`; changing them is product work.

- With no role yet, the new agent form shows an empty Role list and does not say where to create one.
- Importing a pack adds `Developer` beside a custom `developer`: two roles differing only in case.
- A linked repository that does not ignore `.worktrees/` shows it as untracked.
- Counts read "1 documents" and "1 agents"; delivery activity and usage show raw timestamps and enum values.

Open decisions are listed under "Open, needs the owner" in [system-baseline.md](../../architecture/system-baseline.md).

## Final verification

Recorded in the pull request for the exact head commit.
