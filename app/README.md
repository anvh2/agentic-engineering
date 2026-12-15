# app: the Antra desktop application

Status: **Current**, checked against `51554ae5` (2026-12-15).

One Go module (`github.com/anvh2/agentic-engineering/app`) built with Wails v2. Go owns the SQLite store, the issue workflow, native Claude and Codex processes, the embedded MCP endpoint and knowledge selection; the React/TypeScript frontend in `frontend/` calls Go through Wails bindings and stores nothing itself. `main.go` is the entry point, `cmd/` wires startup and shutdown, and `internal/handler/desktop` holds the Wails bindings.

What lives where: [architecture overview](../docs/architecture/overview.md). Rules: [AGENTS.md](../AGENTS.md).

## Requirements

Go 1.26.12 (`go.mod`; with the default `GOTOOLCHAIN=auto` an older Go downloads it), Node 22+, Wails CLI v2.10.2, golangci-lint v2.15.0, and macOS build tools for the desktop build. DuckDB needs cgo.

## Everyday checks

Build the frontend first: the Go binary embeds `frontend/dist`.

```sh
cd frontend
npm ci
npm run typecheck
npm test
npm run build
cd ..
gofmt -l .
go vet ./...
go test -race -timeout 45m ./...
go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0 run --timeout=5m ./...
```

The default suite uses `agentmock`, temporary Git repositories and temporary SQLite files; it launches no native CLI. Under `-race` it takes about 35 to 40 minutes on a 4-CPU machine. On Linux, exclude `internal/external/agent` and `internal/external/acpclient` (they read the macOS process table), as CI does. Tagged suites (`integration`, `duckdbintegration`, `stress`, `nativeacceptance`), native runs and CI equivalents: [testing](../docs/engineering/testing.md) and [CI/CD](../docs/engineering/ci-cd.md).

## Running and building

Run Wails from `app/`, and pass the ldflags so the app logs the commit it was built from (Wails builds with `-buildvcs=false`):

```sh
wails dev -ldflags "$(tools/ldflags.sh)"
wails build -ldflags "$(tools/ldflags.sh)"   # bundle in build/bin
```

Packaging and releases: [release](../docs/engineering/release.md). `npm run dev` in `frontend/` gives a browser preview with empty views, because only the desktop process has the store.

## Configuration

`AE_DATA_DIR` sets an absolute data directory; by default data goes under `agentic-engineering/v2` in the user's configuration directory. All `AE_*` options, their defaults and the files in the data directory: [architecture overview, section 5](../docs/architecture/overview.md#5-configuration-and-data). Invalid values stop startup with an error.
