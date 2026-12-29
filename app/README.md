# Agentic Engineering desktop

The active V2 application is a Go/Wails desktop app. Go owns the SQLite-backed collaboration runtime, embedded authenticated MCP endpoint, native Claude and Codex processes, issue execution workflow, and engineering-knowledge selection. The frontend is built from `frontend/` and calls Go through Wails bindings. `main.go` is the entry point; startup and shutdown wiring live in `cmd`. Wails handlers live in `internal/handler/desktop`.

See [the system baseline](../docs/architecture/system-baseline.md) for the code layout, data ownership and runtime processes. V2 implementation and milestone evidence are tracked in [the V2 progress record](../docs/v2/PROGRESS.md). Its dated addenda describe current work; older sections are historical checkpoints. Unit/build evidence does not establish authenticated native Claude or Codex end-to-end behavior.

Requirements: Go 1.26.12 (see `go.mod`; with the default `GOTOOLCHAIN=auto`, an older Go downloads it), Node 22+, golangci-lint v2.15.0, macOS build tools for desktop packaging, Wails v2.10.2.

```sh
cd frontend
npm ci
npm run typecheck
npm run build
cd ..
# Format changed Go files with gofmt before running the checks below.
go vet ./...
go test -race -timeout 45m ./...
go build ./...
go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0 run --timeout=5m ./...
wails dev -ldflags "$(tools/ldflags.sh)"
```

The real-socket MCP integration tests run with `go test -race -timeout 60m -tags integration ./tests/...`; the execution suite alone needs more than Go's default 10 minutes. They require permission to bind a loopback port and use scripted agents. The default race suite drives the issue workflow, retry, restart and crash recovery with `agentmock`, temporary Git repositories and temporary SQLite files; it launches no native CLI. If a local `vendor/` directory is out of date, set `GOFLAGS=-mod=readonly`.

Paid native scenarios are opt-in; see [the M1 acceptance runbook](../docs/v2/m1-acceptance-runbook.md).

CI also runs `govulncheck ./...` and Gitleaks against the app source tree. To run them locally, install `golang.org/x/vuln/cmd/govulncheck@v1.1.4` and run `govulncheck ./...`; Gitleaks is pinned to v8.30.1 in CI and can be run with `go run github.com/zricethezav/gitleaks/v8@v8.30.1 dir --redact=100 --no-banner .`.

Run `wails build`, `wails dev`, and `wails generate module` from `app`. Wails always builds with `-buildvcs=false`, so pass `-ldflags "$(tools/ldflags.sh)"` to `wails dev` and `wails build`: the app then logs the exact `revision` it was built from instead of `unknown`. In browser mode, `wails dev` logs `Unknown message from front end: runtime:ready`; that is the Wails dev server not recognising its own runtime's start-up message and is harmless. The bundle still goes to `app/build/bin`, and Wails generates the frontend bindings in `app/frontend/src/wailsjs`. Use `wails build -s -m -nosyncgomod` in an isolated copy with already compiled frontend assets when verifying native packaging.

`AE_DATA_DIR` overrides the absolute data directory. By default, data is written beneath `agentic-engineering/v2` in the user's configuration directory. `AE_ACP_IDLE_TIMEOUT` defaults to 10 minutes and accepts durations from 1 second to 24 hours. `AE_CHAT_TIMEOUT` (default 12 hours, 1 minute to 24 hours) bounds one chat turn, and `AE_CHAT_SILENCE` (default 30 minutes, 1 minute to 4 hours) stops a turn whose agent sends nothing, not counting time spent waiting for your approval. Startup reports invalid values. Browser preview: `npm run dev` in `frontend/` shows empty views, because only the desktop has the SQLite store.
