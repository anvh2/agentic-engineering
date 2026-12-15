# 10. Release readiness report

> **Historical** (dated 2026-12-14, PR #207 head `035bff08`). Kept as evidence; may not match `master`. Current docs: [map](../../../README.md).

Revision verified: `035bff08199a2ca92a49149083bfc189f43a6c7a` on `refactor/service-modules` (PR #207). Date: 2026-12-14. PR #207 was not merged by this pass. The Owner's database and data directory were not touched.

## Independent verdicts

| Area | Verdict | Basis |
|---|---|---|
| Database and core integrity | **GO** | 95 schema, migration, store and recovery tests pass; upgrade is all or nothing; invariants held after 230 stress iterations (364 executions); no invariant violation anywhere. Gaps: no production-size upgrade, no disk-fault injection ([8](08-database-core-integrity.md)) |
| Runtime reliability | **GO** | Three data races found by `-race` and the stress groups, all fixed with regressions; after the fixes groups 1, 2, 3 passed 100/100, 100/100, 30/30 with no leak (goroutines, descriptors, children); full `go test -race ./...` passes ([4](04-agentmock-stress-report.md)) |
| Native agent execution | **GO** | Five real tasks through Claude and Codex in both roles reached review and passed independent hidden tests, `gofmt`, `go vet` and `-race`; restart recovery worked; the canonical repository stayed unchanged. Caveats: one run per task, native runs are not bound to a recorded SHA, Codex cost unknown ([5](05-native-acceptance-report.md)) |
| Product value | **PARTIALLY VALIDATED** | Orchestration, isolation, recovery and accounting are measured; benefit over a bare native harness, knowledge effect, delivery and dashboard are UNVALIDATED ([7](07-product-value-assessment.md)) |
| Packaged application | **GO for local use on the build machine; NO-GO for distribution to other machines** | Builds from the exact revision, launches through LaunchServices, migrates, shuts down on SIGTERM. Strict signature verification fails (D-7), the bundle identifier is generic (D-8), nothing is notarized ([9](09-packaging-verification.md)) |
| PR merge readiness | **GO from QA** | No open P0 or P1; open items are P2 D-7 (distribution only) and P3 D-8 to D-11. The merge itself needs the Owner's approval; before it, review the QA project in the dashboard, and decide when to run migration 057 on the real database |

## Commands that passed on this revision

| Check | Result |
|---|---|
| `gofmt -l` on repository Go files | clean (the 139 files that `gofmt -l .` lists are all under `vendor/`) |
| `go vet ./...`, and `go vet -tags 'stress nativeacceptance' ./tests/...` | exit 0 |
| `go test -race -count=1 -timeout 40m ./...` | 41 packages pass, 0 fail; 682 top-level tests, 678 passed, 4 skipped by precondition; 392 subtests |
| `npm run typecheck`, `npm run build`, `npm test` in `app/frontend` | pass; 22 of 22 tests |
| Stress group 1, groups 2 and 3, store contention (`-race -tags stress`) | pass |
| `wails build -platform darwin/arm64` with the revision stamp | built; smoke tests in [9](09-packaging-verification.md) |

## Not run, stated plainly

Scripted UI flows (`app/tests/ui`), 3 knowledge tests that need the real engineering-knowledge checkout and 1 helper-process test (skipped), native hard-budget and native delivery, a bare-harness comparison, Gatekeeper on a downloaded copy, Intel and other macOS versions, a production-size database upgrade.

## Open defects

D-7 (P2, signature), D-8 to D-11 (P3). Details in the [register](06-defect-register.md).

## What must be re-run if the source changes

| Change | Re-run |
|---|---|
| Anything under `app/internal`, `app/api`, `app/cmd`, `app/db` | `go test -race ./...`, the three stress groups, rebuild and re-smoke the package, new checksum |
| `app/internal/service/execution`, `internal/external/agent` or workspace code | additionally native T1 and T5 |
| Migrations or models | the upgrade tests, then the DB assessment |
| `app/frontend` | typecheck, build, tests, rebuild the package |
| Only documentation | nothing |

Evidence classes are not interchangeable: a mock pass does not stand for a native pass, and a build does not stand for a launch.
