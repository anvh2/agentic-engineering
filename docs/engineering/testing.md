# Testing

Status: **Current**, checked against the code and `.github/workflows` at `51554ae5` (2026-12-15). How CI runs these suites: [CI/CD](ci-cd.md).

## Evidence classes

| Class | What is real | What is replaced |
|---|---|---|
| **Unit / package** | The package under test | Its collaborators, where the test says so |
| **Mock (AgentMock)** | SQLite, the workflow, MCP, Git worktrees, the runner and, for UI runs, the desktop | Only the native Claude and Codex processes (`app/tests/helpers/agentmock`, build tag `agentmock` for the desktop binary) |
| **Integration** | Real SQLite files, real MCP sockets on loopback, real Git repositories, real DuckDB | The native CLIs (scripted agents) |
| **Build** | Compile, vet, lint, package | Nothing runs |
| **Native** | Authenticated Claude Code and Codex through Antra; **paid inference** | Nothing |

A result counts only for the class that ran. A mock pass is not a native pass, and a build is not a launch.

## Everyday checks

From the repository root. The Go `frontend` package embeds `app/frontend/dist`, so build the frontend before any Go command.

```sh
cd app/frontend
npm ci
npm run typecheck      # tsc --noEmit
npm test               # node --test tests/*.test.mjs
npm run build          # tsc + vite build into dist/
cd ..
gofmt -l cmd config db internal api tests tools main.go mock_agents.go
go vet ./...
go test -race -timeout 45m ./...
go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0 run --timeout=5m ./...
```

- The default `go test -race ./...` is hermetic: it drives the issue workflow, retry, restart and crash recovery with AgentMock, temporary Git repositories and temporary SQLite files, and launches no native CLI.
- Slow packages: `internal/store/sqlite` takes 5 to 15 minutes under `-race` (CI gives it 25 minutes); `tests/execution` takes about 30 to 35 minutes on a 4-CPU machine, close to the 45-minute timeout, which is why CI splits the suite across six shards. Measured in the engineering audit of 2026-12-15 (Linux, 4 CPUs, overlapping runs, so an upper bound): `internal/store/sqlite` 880 s, `tests/execution` 2031 s (1938 s with `-tags integration`), the whole default race suite 2229 s.
- `internal/external/agent` and `internal/external/acpclient` read the macOS process table; run them on macOS. On Linux they fail (20 tests, "list processes: unsupported operation"), so exclude them there, as CI does.
- Layering and test layout only: `go test ./tools`.
- If a local `vendor/` directory is out of date, set `GOFLAGS=-mod=readonly`.

## Tagged suites

| Build tag | What it adds | Command (from `app/`) | Where CI runs it |
|---|---|---|---|
| `integration` | `tests/collaboration`: real MCP sockets and scripted agents | `go test -race -tags integration ./tests/collaboration` | Linux race shards (with every other package) |
| `agentmock` | The AgentMock desktop binary and its isolation guards (`cmd`, `external/agent`, `external/discovery`, `tests/mockisolation`) | `go test -race -tags agentmock ./tests/mockisolation` and `go test -race -tags agentmock -run Mock ./cmd/` | macOS tests |
| `duckdbintegration` | Real DuckDB: `internal/store/duckdb`, `tests/integration/duckdb`, DuckDB cases in `tests/execution` | `go test -race -tags duckdbintegration ./internal/store/duckdb ./tests/integration/duckdb` and `… -run DuckDB ./tests/execution` | macOS tests; Linux `DuckDB integration` workflow on relevant paths |
| `stress` | PR #207 QA scenarios: contention, busy timeout, shutdown retry (`tests/stress`) | `go test -race -tags stress ./tests/stress` | Not in CI |
| `nativeacceptance` | Paid native scenarios (`tests/execution/execution_test.go`, `tests/native`) and their wiring in `cmd/acceptance.go` | See below | Not in CI (CI only vets them) |

`app/tests/` also holds `acceptance`, `agent`, `chat`, `core`, `knowledge`, `observability`, `recovery`, `store` and `team` (default build), shared helpers under `tests/helpers` and test data under `tests/fixtures`. `app/tests/efficiency` holds Python measurement tools tested with `python3 -m unittest discover -s app/tests/efficiency -v`.

## Desktop runs without inference

`app/tests/ui/run.sh <new empty work dir>` runs the real desktop app (`wails dev -tags agentmock`) with scripted agents and drives it in headless Chrome. It needs `wails`, Node 22, Google Chrome, Git and Go, and `AE_KNOWLEDGE_ROOT` set to an engineering-knowledge checkout. It copies the app into the work directory with its own data directory and dev-server port (`AE_UI_PORT`, default 34120), writes screenshots and `*-results.json`, and stops only the processes it started. `AE_MOCK_STEPS` and `AE_MOCK_PACE_MS` change the length of each scripted turn.

For a manual run on a scratch data directory: `cd app && AE_DATA_DIR=/absolute/empty/dir wails dev -tags agentmock -ldflags "$(tools/ldflags.sh)"`.

## Native runs (paid; need the Owner's authorization)

Each scenario uses a disposable repository and needs its own new, absolute evidence directory. Without the live flag the tests skip.

```sh
cd app
export AE_M1_LIVE=1
export AE_M1_KNOWLEDGE=/absolute/path/to/engineering-knowledge
# optional: AE_M1_CLAUDE_MODEL, AE_M1_CODEX_MODEL
AE_M1_EVIDENCE=/absolute/new/dir-a go test -tags nativeacceptance -count=1 -v -run TestNativeM1ClaudeImplementationCodexReview ./tests/execution/
AE_M1_EVIDENCE=/absolute/new/dir-b go test -tags nativeacceptance -count=1 -v -run TestNativeM1CodexImplementationClaudeReview ./tests/execution/
```

A free setup check: set `AE_M1_CODEX_MODEL=ae-nonexistent-model`; both scenarios must fail in preflight with the list of available models and zero native turns. A pass reaches **In Review**; it does not accept the work.

`tests/native` is the harness for the PR #207 QA native lab (`TestSeed`, `TestTask`, `TestAccept`), configured through `AE_QA_*` variables and skipped unless `AE_QA_LIVE=1`; the lab itself lives outside the repository. Its last report is [native acceptance (PR #207 QA)](../history/pr207/qa/05-native-acceptance-report.md).

Before a native run, check that both CLIs are signed in (`claude auth status`, `codex login status`) and meet the minimum versions in [runtime](../architecture/runtime.md#6-director-chat). Keep raw logs and evidence outside Git and review them for private data before sharing.

## Known gaps

- `internal/service/execution/runtime` has no package-level tests and `execution/workflow` only `errors_test.go` and `guard_test.go`; both are exercised through `tests/execution`, `tests/core` and `tests/recovery` instead.
- The last QA pass (PR #207, 2026-12-14) did not run the scripted UI flows, native hard-budget or native delivery, and no production-size database upgrade ([release readiness](../history/pr207/qa/10-release-readiness.md)).
