# CI/CD

Status: **Current**, checked against `.github/workflows/` at `51554ae5` (2026-12-15). Four workflows; one shared composite action.

| Workflow | File | Triggers | Runners |
|---|---|---|---|
| CI | `ci.yml` | every pull request; manual | Linux; macOS for two jobs |
| DuckDB integration | `duckdb-integration.yml` | pull requests touching DuckDB, observability, execution, `app/db`, `go.mod`/`go.sum` or the workflow; pushes to `feat/v2-m1-runtime-hardening`; manual | Linux |
| macOS nightly race | `macos-nightly.yml` | daily at 19:00 UTC; manual | macOS |
| macOS alpha release | `release.yml` | pull requests touching `release.yml`, `app/wails.json` or `app/build/**`; tags `v*-alpha.*`; manual | macOS 15 (Apple Silicon); Linux for the release step |

**Nothing runs on a push to `master`.** CI runs on the pull request before merge, the nightly covers macOS daily, and a release runs on a tag.

`.github/actions/setup-go-app` sets up Go from `app/go.mod`, Node 22 with the npm cache, and builds the frontend assets (`npm ci && npm run build`), which the Go `frontend` package embeds. Go jobs set `GOTOOLCHAIN=local`.

## CI (`ci.yml`)

The `Changed areas` job lists the pull request's files. A change only to `docs/`, `engineering/`, `benchmarks/`, top-level `*.md` or `LICENSE` skips the Go and macOS jobs. A frontend-only change (`app/frontend/`) skips the Go test jobs but still builds the desktop app. Manual runs, very large pull requests (3000 files or more) and any listing mismatch run everything.

| Job (check name) | Runs when | What it does |
|---|---|---|
| `Changed areas` | always | Classifies the change (`code`, `go`) |
| `Go race shard N/6` | Go changed | `tools/shard-race.sh` with `-tags integration`, 45-minute timeout, over every package except `internal/external/agent`, `internal/external/acpclient` and `internal/store/sqlite`; `tests/execution` is split by test name across the shards |
| `SQLite store race` | Go changed | `go test -race -count=1 -timeout 25m ./internal/store/sqlite/...` |
| `Go lint, vet and build` | Go changed | golangci-lint v2.15.0; `go vet ./...`, `go vet -tags integration ./tests/collaboration`, `go vet -tags nativeacceptance ./tests/...`; `go build ./...` |
| `macOS tests` | Go changed | Process-table packages (`external/agent`, `external/acpclient`) under `-race`; AgentMock vet and tests (`tests/mockisolation`, `-run Mock ./cmd/`); DuckDB vet and tests with `-tags duckdbintegration` |
| `macOS vet, scan and desktop build` | any code changed | darwin `go vet` and `go build`; `govulncheck -tags desktop ./...` (v1.1.4); `wails build -skipbindings` (Wails v2.10.2) with the revision stamp |
| `Frontend and efficiency tools` | always | `npm ci`, `npm run typecheck`, `npm test`, `npm run build`; `python3 -m unittest discover -s app/tests/efficiency -v` |
| `Secret scan` | always | Gitleaks v8.30.1 over an archive of `app/` at `HEAD` |
| `Project checks` | always | Fails unless `Changed areas` succeeded and every other job succeeded or was skipped. Use this as the required check |

Concurrency: a new push to the same pull request cancels the previous run.

## DuckDB integration (`duckdb-integration.yml`)

Linux only: `go mod verify`, `gofmt` on the DuckDB and observability paths, build of both stores, vet and `-race` tests with `-tags duckdbintegration` on `internal/store/duckdb`, `tests/integration/duckdb` and the DuckDB cases of `tests/execution`. The push trigger on `feat/v2-m1-runtime-hardening` names a branch from an earlier milestone (see [notes](#notes)).

## macOS nightly race (`macos-nightly.yml`)

The full race suite with `-tags integration` on macOS in 4 shards, 60-minute timeout each, so that a macOS-only difference shows up within a day even though pull requests run the shards on Linux.

## Release (`release.yml`)

Packages `Antra.app` for Apple Silicon into a DMG and, on an alpha tag, creates a **draft prerelease**. Steps and the manual checklist: [release](release.md).

## Running CI's checks locally

See [testing](testing.md). The two macOS jobs need a Mac; everything else runs on Linux.

The two security scans, from `app/` (CI runs govulncheck on macOS, so darwin-only files are scanned only there):

```sh
go run golang.org/x/vuln/cmd/govulncheck@v1.1.4 -tags desktop ./...
go run github.com/zricethezav/gitleaks/v8@v8.30.1 dir --redact=100 --no-banner .
```

## Notes

- The `DuckDB integration` push trigger names `feat/v2-m1-runtime-hardening`, a branch of PR #82 (merged in early December). It is harmless but stale; removing it is a code change outside this documentation pass.
- `Project checks` only aggregates; when it fails, look at the job it depends on.
