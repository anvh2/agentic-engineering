# Agentic Engineering desktop

The active V2 application is a Go/Wails desktop app. Go owns the SQLite-backed collaboration runtime, embedded authenticated MCP endpoint, native Claude and Codex processes, issue execution workflow, and engineering-knowledge selection. The frontend is built from `frontend/` and calls Go through Wails bindings. The executable and its startup and shutdown wiring live in `cmd/desktop`. Wails handlers live in `internal/handler/desktop`.

See [the Go architecture and package map](ARCHITECTURE.md) for the current code layout, data ownership and refactor findings. V2 implementation and milestone evidence are tracked in [the V2 progress record](../docs/v2/PROGRESS.md). Its dated addenda describe current work; older sections are historical checkpoints. Unit/build evidence does not establish authenticated native Claude or Codex end-to-end behavior.

Requirements: Go 1.26.11 (see `go.mod`), Node 22+, golangci-lint v2.15.0, macOS build tools for desktop packaging, Wails v2.10.2.

```sh
cd frontend
npm ci
npm run typecheck
npm run build
cd ..
# Format changed Go files with gofmt before running the checks below.
GOTOOLCHAIN=local go vet ./...
GOTOOLCHAIN=local go test -race ./...
GOTOOLCHAIN=local go build ./...
GOTOOLCHAIN=local golangci-lint run --timeout=5m ./...
cd cmd/desktop
wails dev
```

The real-socket MCP integration test runs with `GOTOOLCHAIN=local go test -race -tags integration ./internal/collaboration`. It requires permission to bind a loopback port and uses a synthetic agent. The default race suite covers runner durability and cancellation with synthetic adapters and temporary SQLite files.

CI also runs `govulncheck -tags desktop ./...` and Gitleaks against the app source tree. To run them locally, install `golang.org/x/vuln/cmd/govulncheck@v1.10.0` and run `govulncheck -tags desktop ./...`; Gitleaks is pinned to v8.30.1 in CI and can be run with `go run github.com/zricethezav/gitleaks/v8@v8.30.1 dir --redact=100 --no-banner .`.

Run `wails build`, `wails dev`, and `wails generate module` from `cmd/desktop`. The bundle still goes to `app/build/bin`, and Wails generates the frontend bindings in `app/frontend/src/wailsjs`. Use `wails build -s -m -nosyncgomod` in an isolated copy with already compiled frontend assets when verifying native packaging.

`AE_DATA_DIR` overrides the absolute data directory. By default, data is written beneath `agentic-engineering/v2` in the user's configuration directory. `AE_ACP_IDLE_TIMEOUT` defaults to 10 minutes and accepts durations from 1 second to 24 hours. Startup reports invalid values. `AE_CHAT_RUNTIME=legacy` selects the native JSONL chat path. The ACP spike in `spikes/acp` is a separate Go module. Its default commands only negotiate the protocol and leave session creation to explicit prompt mode. Browser preview: `npm run dev` in `frontend/`. Demo data is not execution evidence.
