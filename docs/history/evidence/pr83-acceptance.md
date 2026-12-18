# PR83 acceptance evidence

> **Historical** (dated 2026-12-04). Kept as evidence; may not match `master`. Current docs: [map](../../README.md).

Final issue-by-issue audit, correctness findings, exact SHA, skipped checks and CI: [pr83-final-audit.md](pr83-final-audit.md).

Date: 2026-12-04. Branch: `feat/v2-runtime-efficiency-observability`.

## Implemented

- Preserved and pushed Claude's four local commits through `1de64e2`.
- Added an offline verification executor with exact owner-approved argv matching, worktree-root and HEAD checks before and after, controlled child environment, timeout and process-group kill, bounded captured output, actual exit code, SHA-256 of full output and executable, and durable private JSON evidence. It is not connected to the production workflow. A worktree and argv allowlist are not a sandbox.
- Added a Tracer request/tool/cache view over stored events, with cache efficiency, historical replay, live polling for open attempts, and `UNAVAILABLE` when evidence is absent. Claude's per-request stream is supported; Codex per-request evidence remains unavailable when its stream does not expose it.
- LEAN now preserves configured native skills and MCP servers. It adds short filter-first reading guidance to manifest-first knowledge. Runtime-owned `read_messages` pages cap message bodies at 64 KiB while retaining the remaining messages in SQLite and advancing the cursor only through returned entries. Native tool outputs cannot be intercepted by this runtime.
- Shortened review verification instructions after the full AgentMock suite found a compact handoff regression; all status, blocker and command-reporting semantics remain in the instructions.

## Executed checks

The frontend build preceded Go verification. The pinned local Go toolchain was 1.26.11, with `GOCACHE` under `/private/tmp` because the default build cache was not writable in the sandbox. Loopback tests required the environment permission that allows local listeners. No native Claude or Codex inference was run.

| Check | Exit | Evidence |
| --- | ---: | --- |
| `npm run typecheck` and `npm run build` | 0, 0 | Frontend compile and production bundle |
| `go vet ./...` | 0 | All default packages |
| `go test -race -count=1 -tags duckdbintegration ./internal/store/duckdb ./tests/integration/duckdb` | 0 | DuckDB storage and integration fixtures |
| `go test -race -count=1 ./tests/execution` | 0 | Full deterministic AgentMock execution scenarios |
| `wails build -skipbindings -s -m -nosyncgomod -nopackage` | 0 | Production macOS arm64 binary in a temporary `git archive` export; it was not launched |
| `go test -race -count=1 ./...` | 0 | Final rerun on `093751b` passed all default packages, including the compact handoff scenario; log `/private/tmp/pr83-final-race.log` |

Existing upgrade tests cover additive migration defaults from schema 021 through 029; recovery scenarios run in the default race suite. Read-only inspection found no owner `wails dev` or app process. The owner database's immutable snapshot reported `MAX(schema_migrations.version)=29`; it was not modified.

## Open acceptance boundaries

- The production verification executor needs an owner-approved isolation backend and command policy. It remains disabled.
- Native persistent Claude protocol compatibility with CLI 2.1.59, per-turn versus cumulative persistent usage, Codex persistent app-server support, resume cache-miss cause, and global `AGENTS.md` inheritance are unverified.
- AgentMock and build evidence do not establish authenticated native E2E. Experiment 2 has not run. Captured payload reduction of 72% is not a measured native token saving.
- Do not merge PR83 or close related issues before human review.
