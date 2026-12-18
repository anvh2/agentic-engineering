# 1. QA test strategy

> **Historical** (dated 2026-12-14, PR #207 head `035bff08`). Kept as evidence; may not match `master`. Current docs: [map](../../../README.md).

## Objective

Decide whether Antra at the release candidate can be packaged and used for real work, from evidence the QA pass produced itself. The Owner's database is never touched; migration 057 deletes legacy rows by design.

## Scope and groups

| Group | Area | Primary evidence |
|---|---|---|
| A | Database and data integrity | `internal/store/sqlite`, `tests/store`, invariants after every stress scenario |
| B | Issue and execution lifecycle | `tests/execution`, `tests/core`, workflow service tests, stress group 1 |
| C | Agent collaboration (mailbox, handoff, review, knowledge) | `tests/core`, `tests/collaboration`, `tests/chat`, `tests/knowledge` |
| D | Runtime reliability and fault injection | `tests/acceptance`, `tests/recovery`, `tests/stress`, native T5 |
| E | Workspace and delivery | `internal/external/workspace`, `tests/execution` delivery tests, native isolation checks |
| F | Usage, cost and budget | `tests/observability`, budget tests, usage rows checked by invariants |
| G | UX and observability | frontend typecheck, build and 22 tests; dashboard review by the Owner |
| H | Security and authorization | MCP principal, redaction, path escape and symlink tests |
| I | Packaging and application lifecycle | build, bundle inspection, packaged smoke run |

## Evidence classes

1. **Mock**: AgentMock replaces only the external harness. Real SQLite store, workflow service, MCP server, workspaces and recovery run unchanged.
2. **Integration**: hermetic Go tests with real store and git.
3. **Native**: real Claude and Codex through the real runtime (`app/tests/native`, build tag `nativeacceptance`), with independent verification: the lab repository is copied, a hidden test the agents never saw is added, then `gofmt`, `go vet`, `go test -race` and a structure check run on the copy.
4. **Build and package**: `go vet` (default and tagged), frontend typecheck and build, `wails build`, bundle inspection and a launch of the packaged app.

## Stress design

- Group 1, core lifecycle, 100 iterations. Group 2, failure and recovery, 100 iterations. Group 3, concurrent randomized, 30 iterations of 4 concurrent issues (seeded, `AE_STRESS_SEED`).
- After every scenario `execfixture.CheckInvariants` runs: SQLite `integrity_check` and `foreign_key_check`, one open execution per issue, no running turn when idle, session state matches execution outcome, turn timestamps, attempt numbering, message ownership, one usage row per turn and model, unknown cost never stored as a number, counters non-negative, mailbox cursor bound, review verdicts, delivery only for accepted attempts.
- Resource checks per group: goroutines before and after (limit +8), open file descriptors, child processes.
- Everything runs under the race detector.

## Native design

Five tasks on a purpose-built Go lab repository (`T1` feature, `T2` bug fix, `T3` refactor, `T4` strict criteria, `T5` interrupted execution and recovery). Both harnesses act as developer and as reviewer. The lab, its hidden tests and the reference solutions were validated before use; the validation found mistakes in the QA's own specifications, which were corrected (see the native report). Paid inference was limited to the five tasks plus one retry; no extra rounds.

## Entry and exit criteria

Entry: committed revision, clean tree for the packaged build. Exit for GO: no open P0 or P1, race-clean stress groups, every invariant holds, native tasks verified independently, package built from the exact revision and launched.

## Out of scope or not run

Notarization, Developer ID signing, the UI scripts in `app/tests/ui` (need a live window and Chrome DevTools), tests that need the real engineering-knowledge checkout (3 skipped), the fake-Claude helper process test (1 skipped), a second macOS version, Intel Macs.

## Re-run rule

Any change under `app/internal`, `app/cmd`, `app/api` or `app/db` invalidates: the full race run, the three stress groups, the packaged build. A change to `app/frontend` invalidates the frontend checks and the package. Native results stay valid only for the runtime code they ran against; a runtime change in the execution path requires at least T1 and T5 again.
