# Antra (Agentic Engineering)

A macOS desktop app in which AI coding agents, running in their own Claude Code and Codex harnesses, work on engineering issues under a human Director. It is one Go application built with Wails, SQLite, DuckDB (telemetry only) and an embedded MCP server.

- **Issue-driven work.** The Director writes an issue and assigns a Developer and a different Reviewer agent (on the same or another harness, for example Claude implements and Codex reviews). Antra prepares Git worktrees and runs one native CLI process per turn. The Developer's final response is the handoff; the Reviewer records a verdict; only the Director accepts. Delivery goes at most as far as a draft pull request.
- **Native harnesses.** Agents keep their own tools, sandbox, permissions and sessions. Antra adds four MCP tools (`send_message`, `read_messages`, `get_objective`, `submit_review`) and observes the native output stream.
- **Scoped knowledge.** Each agent starts with the engineering DNA, its role and the applicable standards from [engineering-knowledge](https://github.com/anvh2/engineering-knowledge), within a 24 KB budget; other documents are available on demand.
- **Evidence.** Turns, usage, cost, events and traces are recorded. Unknown usage stays unknown.

Status: pre-release. Alpha builds for Apple silicon are packaged as `Antra.app` by a draft-release workflow; they are not signed or notarized.

## Documentation

Start at the [documentation map](docs/README.md). The short path for a new engineer:

1. [Product overview](docs/product/overview.md): what Antra does and does not do.
2. [Architecture overview](docs/architecture/overview.md): processes, code layout, interfaces and data.
3. [Engineering conventions](docs/engineering/conventions.md) and [AGENTS.md](AGENTS.md): the rules for changing code.
4. [Testing](docs/engineering/testing.md), then [runtime](docs/architecture/runtime.md) or [database](docs/architecture/database.md) for the area you touch.

Pages are labelled **Current**, **Planned** or **Historical**. Decisions are in [ADRs](docs/architecture/decisions.md); dated evidence is in [history](docs/history/README.md).

## Quick start (development)

Requirements: Go 1.26.12 (from `app/go.mod`; `GOTOOLCHAIN=auto` downloads it), Node 22+, Wails CLI v2.10.2, and on macOS the Xcode command-line tools. Running agents also needs the `claude` and `codex` CLIs, signed in. Delivering a draft pull request also needs `git` and the `gh` CLI, signed in.

```sh
cd app/frontend && npm ci && npm run typecheck && npm run build && cd ..
gofmt -l . && go vet ./... && go test -race -timeout 45m ./...
wails dev -ldflags "$(tools/ldflags.sh)"
```

The Go tests use scripted agents and temporary repositories and start no paid inference. The full race suite takes about 35 to 40 minutes on a 4-CPU machine. On Linux, `internal/external/agent` and `internal/external/acpclient` fail because they read the macOS process table; exclude them there, as CI does. More commands, build tags and the CI equivalents: [app/README.md](app/README.md) and [testing](docs/engineering/testing.md).
