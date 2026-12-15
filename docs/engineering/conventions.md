# Engineering conventions

Status: **Current**, 2026-12-15. The short, binding rules for people and agents are in [AGENTS.md](../../AGENTS.md); this page explains them and says which ones a tool enforces. Standards come from [engineering-knowledge](https://github.com/anvh2/engineering-knowledge/tree/main) and the Owner's decisions ([ADR-018](../architecture/decisions.md#adr-018--one-go-application-organised-by-owning-module), [PR #207 baseline](../history/pr207/owner-baseline.md)).

## Enforced by a tool

| Rule | Enforced by |
|---|---|
| Go formatting | `gofmt` (golangci-lint formatter, CI `Go lint, vet and build`) |
| Lint: `errcheck`, `govet`, `ineffassign`, `staticcheck` (SA, S1), `unused` | `app/.golangci.yml`, golangci-lint v2.15.0 in CI |
| Import direction between layers and modules | `app/tools/dependencies.go`, `TestProductionDependencyBoundaries` and `TestModuleBoundaries` ([overview](../architecture/overview.md#import-rules-enforced)) |
| One `<file>_test.go` per `<file>.go`, same build constraint | `app/tools/layout.go`, `TestEveryTestFileBelongsToACodeFile` (covers `cmd`, `internal`, `db`, `tools`) |
| The exact set of Wails-bound methods | `cmd/wails_bindings_test.go` |
| Migration checksums and contiguous history | `store/sqlite` at startup and in its tests |
| Frontend types | `npm run typecheck` (`tsc --noEmit`) |
| Known vulnerabilities, leaked secrets | `govulncheck` v1.1.4 and Gitleaks v8.30.1 in CI |

## Code

- **English** for code, documentation, commits, reports and handoffs.
- **All of `app/` is actively developed**, not legacy. When you change a file, bring it up to the current standards; keep unrelated changes out of the same review.
- **Go:** group related declarations (`var ( … )`); propagate `context.Context` and cancellation; verify error paths. A service logs the errors it produces (`logger := s.log.WithName("Type.Method")` once at the top) and its callers do not log them again. No wrapper that only forwards one call, no compatibility aliases, no explanatory comments in hand-written code (generator annotations, build directives, `nolint` and SQL column comments stay). Struct literals put one field per line.
- **Types:** persisted models only in `internal/models`; cross-module and UI contracts in `app/api/<module>`; everything else unexported in the package that uses it (`types.go` for types shared inside a package). No `dto`, `common`, `shared` or `types` packages.
- **Persistence:** see [database conventions](../architecture/database.md#persistence-conventions). Never edit generated query sets; migrations are forward-only and checksummed.
- **Frontend** (`app/frontend`): Go owns all state; every mutation calls a Go binding and renders the result; nothing is written to browser storage; enum values arrive in `UPPER_SNAKE_CASE` and labels are made at the UI edge ([frontend boundaries](../../app/frontend/src/ARCHITECTURE.md)).

## Tests

- One test file per code file, beside it. Tests that span files or need a build tag the code does not have go in `app/tests/`. When a test file grows too long, split the code, not the test.
- Distinguish evidence classes: **mock** (AgentMock replaces only the native CLI), **integration** (real SQLite, workflow, MCP and Git), **build** (compile, vet, package) and **native** (authenticated Claude or Codex through Antra). Never report a result from a class that was not run, and never claim an unrun test passed. Details: [testing](testing.md).

## Safety and authority

The binding rules are in [AGENTS.md, Rules](../../AGENTS.md#rules): native harness first, the Director's acceptance and knowledge approval as human boundaries, no paid inference without the Owner's authorization, limits on other checkouts and on `master`, and the public-repository rule. They are not restated here so that the two cannot drift. No tool enforces them; review does. The secret scan in CI (Gitleaks, see [CI/CD](ci-cd.md)) catches credentials committed under `app/`, not the Owner's data or paths.

## Documentation

- Mark every page **Current**, **Planned** or **Historical** ([documentation map](../README.md)).
- A Current page states the commit it was checked against. When code and a page disagree, fix the page in the same change as the code.
- Dated reports go to [`docs/history/evidence/`](../history/evidence/README.md) and are not edited afterwards except to fix links.
- Decisions are ADRs in [decisions.md](../architecture/decisions.md); add a new ADR rather than rewriting an old one.
