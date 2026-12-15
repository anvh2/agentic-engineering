# Agentic Engineering V2 (Antra)

**Claude writes, Codex checks, you decide.** Antra is a Mac app that gives every coding task a Developer agent and an independent Reviewer agent, each running in your own Claude Code or Codex CLI, and waits for your acceptance before anything lands.

<!-- TODO(owner): add a 30 to 60 second GIF of a real run: an issue goes in, Claude implements, Codex requests a change, Claude fixes it, the Director accepts. -->

## Why a second reviewer

In the [project's benchmark](benchmarks/native-vs-antra/report.md), Claude implemented a small health-check feature. The task said a degraded answer that names no failing dependency must say `Unknown`; Claude's code showed `Degraded: ` with a blank name.

- When Claude reviewed Claude, the mistake stayed, with Antra and without it.
- When Codex reviewed Claude, it was found and fixed in the first review round, both times.

That is one run per setup, so it is an example, not a statistic. The report gives the method and every number, including what went wrong.

You can do this by hand: open a second session, paste the diff, paste the findings back, repeat. Antra does the relay. You act three times per task (start it, read the review, accept), however many rounds the agents need, and each change keeps its record: turns, tokens, the review and the reviewed snapshot.

## What it is and isn't

- **Your harnesses, unchanged.** Agents run in your installed Claude Code and Codex CLI with their own sign-in, tools, sandbox and permissions. Antra adds four collaboration tools and observes the stream.
- **Isolated by default.** Each task runs in its own git worktree. Nothing reaches your branch or GitHub until you accept and choose a delivery: keep isolated, export a patch, commit locally or open a draft pull request.
- **Not faster for one-line edits.** Every task gets a review, so small changes cost more tokens and time than the CLI alone. In the benchmark, Claude developer turns used 1.1 to 2.9 times the tokens of native Claude Code.
- **macOS only.** Codex reports no cost, so spend shown for Codex turns is incomplete.

## Quick start

You need a Mac with git and [Claude Code](https://code.claude.com/docs/en/quickstart) installed and signed in. Codex CLI is optional.

There is no prebuilt download yet, so build the app once (Go 1.26.12+, Node 22+, Xcode Command Line Tools):

```sh
git clone https://github.com/anvh2/agentic-engineering.git && cd agentic-engineering/app
go install github.com/wailsapp/wails/v2/cmd/wails@v2.10.2
(cd frontend && npm ci && npm run build)
"$(go env GOPATH)/bin/wails" build -ldflags "$(tools/ldflags.sh)"
open build/bin/AgenticEngineering.app
```

<!-- TODO(owner): replace the build block with a Releases download once a release job exists. -->

Then follow **Get started** on the Overview: create a project, link a git repository, connect engineering knowledge (it imports the Developer and Reviewer roles), and add a Developer and a Reviewer. Create an issue, move it to In Progress, and accept when the review passes. Step by step: [docs/QUICKSTART.md](docs/QUICKSTART.md).

## For contributors

A macOS desktop workspace where AI coding agents running in their native Claude Code and Codex harnesses work on engineering issues under human direction. It is one Go application built with Wails, SQLite, DuckDB (observability only) and an embedded MCP server.

- **Issue-driven work.** The Director writes an issue and assigns a Developer and a Reviewer. The runtime prepares worktrees and runs native turns. The Developer's final response is the handoff; an independent Reviewer records a verdict. Only the Director accepts.
- **Native harnesses.** Agents keep their own tools, sandbox, permissions and sessions. The runtime adds four MCP tools and observes the native stream.
- **Scoped knowledge.** Each agent gets the applicable engineering DNA, role and standards from [engineering-knowledge](https://github.com/anvh2/engineering-knowledge), with further documents available on demand.
- **Evidence.** Turns, usage, events and traces are recorded so claims can be checked.

### Documentation

Read in this order. Stop as soon as you have what you need.

1. [AGENTS.md](AGENTS.md): engineering rules for anyone changing the code.
2. [System baseline](docs/architecture/system-baseline.md): the architecture as implemented: components, entities, storage, processes and measurements.
3. [Progress](docs/v2/PROGRESS.md): current state, open items and history. [Decisions](docs/v2/decisions.md): the ADRs.
4. Topic documents in [docs/v2](docs/v2): [SQLite architecture](docs/v2/sqlite-architecture.md), [Retention policy](docs/v2/retention-policy.md), [M1 extensibility hardening](docs/v2/m1-extensibility-hardening.md), [M1 acceptance runbook](docs/v2/m1-acceptance-runbook.md), [Benchmark V1.1 plan](docs/v2/benchmark-v1.1-plan.md), [ACP adapter licences](docs/v2/acp-adapter-licenses.md).
5. [Evidence](docs/v2/evidence/README.md): dated audits, acceptance reports and build records. They describe the state at their date.

V1 documentation was removed from the tree on 2026-12-12; it remains in git history (for example `git show fbdb641:docs/archive/v1/README.md`).

### Development

Go 1.26.12+, Node 22+, macOS build tools and Wails v2.10.2.

```sh
cd app/frontend && npm install && npm run typecheck && npm run build && cd ..
gofmt -l . && go vet ./... && go test -race ./...
wails dev
```

See [app/README.md](app/README.md) for data locations, build tags and the native test suites.
