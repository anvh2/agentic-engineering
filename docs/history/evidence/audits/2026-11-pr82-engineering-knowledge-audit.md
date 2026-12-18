# PR #82 Engineering Knowledge Audit

> **Historical** (dated 2026-11-29). Kept as evidence; may not match `master`. Current docs: [map](../../../README.md).

- **Author:** Codex
- **Date:** 2026-11-29
- **Branch:** `feat/v2-m1-runtime-hardening`
- **Scope:** Full current V2 application in `app/` (126 tracked files at audit time), V2 requirements/evidence, repository instructions, and all storage migrations. Historical V1 source was treated as reference-only per repository instructions; unrelated V1 code was not restructured.
- **Knowledge source:** `anvh2/engineering-knowledge/main`, manifest version `1.0.0`; database standard blob observed at `68faa6bef163094917953d8d7deda00fc985c36d`.

## Summary

The audit found a compile failure in issue execution and gaps in the desktop schema migration path. The issue execution code used `team.Profile.Handle` after the Team contract had moved to `Username`. The previous migration test did not represent the old JSON-only desktop schema and therefore did not prove upgrade compatibility. Schema comments, constraint names and enum normalization also needed to follow the current database standard.

The implementation updates issue execution to use `Username`, documents each table and column in the SQLite migration, gives new checks/foreign keys/unique constraints names, and adds migration 005 to import records from the old JSON-only desktop tables. The importer normalizes legacy status and priority labels and retains the source tables as recovery evidence. Explicit indexes without matching storage queries were removed; current lookups use primary/unique constraints. The full-module lint pass also exposed ignored SQL/process errors and unused helpers; those were corrected or removed without changing accepted runtime behavior.

## Findings and disposition

| Finding | Evidence and resolution |
| --- | --- |
| DB-23 schema documentation | `app/internal/storage/migrations/004_desktop_records.sql` now documents each table and column with synthetic examples. JSON fields include valid examples. SQLite has no separately queryable object comments, so the comments live in the versioned SQL migration as required by the SQLite schema documentation guide. |
| Compilation errors | `app/internal/issues/workflow.go` referenced the removed `team.Profile.Handle` field. All affected participant, message-routing, ownership and prompt references now use `Username`, which remains the username passed to the core participant handle contract. |
| Migration compatibility | `app/internal/storage/migrations/005_import_legacy_desktop_records.sql` imports data from the version-4 JSON-only `desktop_agents`, `desktop_issues` and `desktop_agent_snapshots` schema. The migration runner creates the normalized target schema for this legacy upgrade. Existing legacy tables remain intact. `TestMigrationFromReleasedSchema` now constructs the released shape and checks imported records. |
| Constraint naming | New schema constraints in migration 004 use DB-14 names: `uq_*`, `fk_*` and `chk_*`. Existing constraints in older migrations were left unchanged because they are outside this schema change. |
| Legacy enum migration | Migration 005 maps legacy title-case values such as `In Progress` and `No priority` to `IN_PROGRESS` and `NO_PRIORITY` in relational columns and the compatibility JSON record. The old JSON tables remain available if an unsupported value requires recovery. |
| Index rationale | Removed explicit indexes in migration 004 that had no matching query in `internal/storage/desktop.go`. Issue reads use the unique public UID; comment/activity and run snapshot writes rely on their named uniqueness constraints. No query currently filters by project/status, assignee/status, comment timestamp or agent-only snapshot lookup. DB-17 favors adding such an index alongside the query that needs it. |

## Engineering Knowledge feedback

See [Engineering Knowledge feedback](2026-11-pr82-engineering-knowledge-feedback.md) for findings in the required format: source/rule, actual context, interpretation and decision, and a proposed knowledge improvement. No Engineering Knowledge source files were changed.

## Audit and verification boundaries

- Repository-level instructions and `docs/v2/PROGRESS.md`, decisions, PR acceptance/evidence documents and M1 contracts were inspected before code changes.
- The full current V2 application tree was included in static discovery. The task-specific implementation review concentrated on `internal/issues`, `internal/team`, `internal/storage`, migrations and frontend enum persistence because those are the affected runtime contracts.
- Migration behavior was checked with the actual legacy schema fixture and a fresh database through storage tests.
- Automated Go checks, frontend checks and build results are recorded in the final delivery report after execution. Environment-denied checks are not reported as passing.
- Authenticated native Claude/Codex desktop E2E remains outside this audit's evidence; this audit does not claim M1 acceptance.

### Executed checks

| Check | Result |
| --- | --- |
| `gofmt` on changed Go files and repository Go formatting check | Pass |
| `go test -mod=mod -race ./...` in `app/` | Pass on macOS/arm64 after all implementation and lint changes. |
| `go vet -mod=mod ./...` in `app/` | Pass |
| `go build -mod=mod ./...` in `app/` | Pass |
| `npm run typecheck` in `app/frontend/` | Pass |
| `npm run build` in `app/frontend/` | Pass; Vite emitted dependency `"use client"` directive warnings. |
| `GOFLAGS=-mod=mod wails build -clean` in `app/` | Pass on darwin/arm64; Wails reported `Not found: time.Time` during binding discovery but completed generation, frontend compile, app compilation and packaging. |
| `GOFLAGS=-mod=mod golangci-lint run ./...` | Pass with golangci-lint v1.64.8 after fixing the reported errcheck issues and removing unused V2 helpers. No repository lint configuration or npm lint script is present. |
| Plain `go test ./...` in `app/` | Could not complete because automatic vendor mode cannot resolve `modernc.org/sqlite` from the checked-in vendor tree. The same suite passes with `-mod=mod`. |
| `git diff --check` | Pass |

## Remaining risks

- The migration deliberately retains legacy JSON tables. A later cleanup requires a separately reviewed retention/removal decision.
- Unknown legacy enum values fail migration constraints rather than being guessed. The pre-migration snapshot and retained source tables provide recovery evidence.
- `go test ./...` currently selects vendor mode but the checked-in vendor tree cannot resolve `modernc.org/sqlite`; `-mod=mod` is used for reproducible local verification. See delivery evidence for sandbox and network restrictions.
