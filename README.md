# Agentic Engineering V2 (Antra)

A macOS desktop workspace where AI coding agents running in their native Claude Code and Codex harnesses work on engineering issues under human direction. It is one Go application built with Wails, SQLite, DuckDB (observability only) and an embedded MCP server.

Its purpose is to let one person delegate real engineering work to AI agents without giving up control: agents own the engineering judgment, the runtime owns orchestration, isolation and evidence, and the human Director alone accepts the result.

Core capabilities:

- **Issue-driven work.** The Director writes an issue and assigns a Developer and a Reviewer. The runtime prepares worktrees and runs native turns. The Developer's final response is the handoff; an independent Reviewer records a verdict. Only the Director accepts.
- **Native harnesses.** Agents keep their own tools, sandbox, permissions and sessions. The runtime adds four MCP tools and observes the native stream.
- **Scoped knowledge.** Each agent gets the applicable engineering DNA, role and standards from [engineering-knowledge](https://github.com/anvh2/engineering-knowledge), with further documents available on demand.
- **Evidence.** Turns, usage, events and traces are recorded so claims can be checked.

## Documentation

Read in this order. Stop as soon as you have what you need.

1. [AGENTS.md](AGENTS.md): engineering rules for anyone changing the code.
2. [System baseline](docs/architecture/system-baseline.md): the architecture as implemented: components, entities, storage, processes and measurements.
3. [Progress](docs/v2/PROGRESS.md): current state, open items and history. [Decisions](docs/v2/decisions.md): the ADRs.
4. Topic documents in [docs/v2](docs/v2): [SQLite architecture](docs/v2/sqlite-architecture.md), [Retention policy](docs/v2/retention-policy.md), [M1 extensibility hardening](docs/v2/m1-extensibility-hardening.md), [M1 acceptance runbook](docs/v2/m1-acceptance-runbook.md), [Benchmark V1.1 plan](docs/v2/benchmark-v1.1-plan.md), [ACP adapter licences](docs/v2/acp-adapter-licenses.md).
5. [Evidence](docs/v2/evidence/README.md): dated audits, acceptance reports and build records. They describe the state at their date.

V1 documentation was removed from the tree on 2026-12-12; it remains in git history (for example `git show fbdb641:docs/archive/v1/README.md`).

## Development

Go 1.26.12+, Node 22+, macOS build tools and Wails v2.10.2.

```sh
cd app/frontend && npm install && npm run typecheck && npm run build && cd ..
gofmt -l . && go vet ./... && go test -race ./...
wails dev
```

See [app/README.md](app/README.md) for data locations, build tags and the native test suites.
