# PR #207 hardening: findings and evidence

> **Historical** (dated 2026-12-13). Kept as evidence; may not match `master`. Current docs: [map](../../README.md).

Branch `refactor/service-modules`, 2026-12-13. Feature development was frozen; the pull request is not merged. Standards: [engineering-knowledge](https://github.com/anvh2/engineering-knowledge) at `4a278a7`. The structural refactoring is described in the pull request and in [system-baseline.md](../system-baseline-2026-12-13.md); this file records what the hardening loop on top of it found.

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
| The new issue form lost the first character typed into the title or description | application test, also on `master` | `c6499600`, test `86bd1530` | `frontend/tests/issue-composer.test.mjs` (jsdom) |
| Delivery gates and operations, settings, knowledge and role preferences were merged into generic or discriminator tables | Owner rule on typed schemas, 2026-12-13 | `9ef7bc73`, `53d86813` | `internal/store/sqlite` |
| Chat, usage and reviews were merged into `messages`, `conversations` and `usage` | the same rule | `acf6e79b` | `internal/store/sqlite/migrate_test.go`, `generations_test.go` |
| `Developer` and `developer` were two roles | Owner decision, was left as observed | `38910eea` | `roles_test.go` (upgrade merge keeps agents, configuration, preferences and instructions; unique ignoring case) |
| `.worktrees/` showed as untracked in a linked repository | Owner decision, was left as observed | `59dd7aef` | `internal/external/workspace/workspace_test.go` (local exclude; no tracked file edited) |
| The harness was `Claude`/`Codex` in the profile and `CLAUDE`/`CODEX` elsewhere; states and failure kinds crossed the boundary as mixed-case text (DB-20) | standards review | `512c0102`, `e4b9e44e` | `TestUpgradeStoresTheHarnessAsAnEnum`, discovery, acpclient and doctor tests |
| A test run after the enum change found three preflight reports and one environment check state still in the old spelling | test run | `5b323edb` | `tests/execution`, `tests/team` |
| Projects and repositories were keyed by generated text that seven tables repeated (DB-15) | standards review | `5b323edb` | `TestUpgradeGivesProjectsAndRepositoriesAnInternalKey` |
| An agent's profile was stored twice and only the effort was read back | schema audit | `d8fc7925` | `TestUpgradeMovesTheAgentEffortOutOfItsProfileCopy` |
| The Team registry asserted at run time that its repository implemented one of five optional interfaces | package audit | `326729fe` | `internal/service/team` |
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

A production `wails build` on macOS starts on an empty data directory at the current schema with a clean integrity and foreign key check (see Final verification).

## Upgrade from a released database

A private copy of a schema 37 database was upgraded to 51 with the final code: integrity check `ok`, no foreign key violation, and every compared table matched the original. The copy, its counts and its report stay outside the repository. The original file was not opened and its checksum did not change. Failure and recovery (process killed during the upgrade, restore from the snapshot) were exercised on copies with the code of `e8c8828d`; later migrations were checked with synthetic databases.

## Observed and left as they are

All of these behave the same on `master`; changing them is product work.

- With no role yet, the new agent form shows an empty Role list and does not say where to create one.
- Counts read "1 documents" and "1 agents"; delivery activity and usage show raw timestamps and enum values.

Open decisions are listed under "Open, needs the owner" in [system-baseline.md](../system-baseline-2026-12-13.md).

## Final verification

Head `5e906589` (the later commits change documents only). Run on the Owner's MacBook unless stated.

| Check | Result |
| --- | --- |
| `gofmt`, `go vet` (default, `integration duckdbintegration`, `agentmock` tags), `golangci-lint` | PASSED, 0 issues |
| `go generate ./...` | PASSED: reproduces every committed generated file |
| `go test -race` over all packages, plain and with `integration duckdbintegration`, and `tests/execution` (1,454 s) | PASSED |
| `agentmock` isolation and `cmd` mock tests with `-race` | PASSED |
| Frontend `npm run typecheck`, `npm test` (23 of 23), `npm run build` | PASSED; no lint is configured |
| Fresh install: production `wails build`, empty isolated data directory | PASSED: schema 51 in 1.2 s, integrity and foreign keys clean, about 143 MiB resident and 0 % CPU when idle |
| Upgrade 37 to 51 on a private copy of a released database | PASSED: integrity `ok`, 0 foreign key violations, every compared table equal (repositories, projects, links, issues, agents, effort, chat, roles, comments, activities, executions); the report counts only what the approved removal covers |
| Upgrade failure and crash recovery | PASSED earlier with the code of `e8c8828d` (60 `kill -9` runs); migrations 048 to 051 run in the same all-or-nothing path and are covered by synthetic upgrade tests; not repeated with real binaries |
| CI on the exact head | PASSED: 18 jobs, run 49057875240 |
| Scripted-agent workflows through the interface | UNVERIFIED for this head; they ran as Go suites, and the interface was last driven before the key and enum changes |
| Startup and memory against `master` | UNVERIFIED: measured on this head only |
| Native acceptance (Claude, Codex, on-demand knowledge in Chat, remote delivery) | BLOCKED on the Owner's budget: [plan](native-acceptance-plan.md) |
