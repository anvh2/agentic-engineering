# Documentation map

Every page carries one of three labels in its first lines:

- **Current**: describes the code on `master`, and names the commit it was checked against. If the code disagrees, the code wins and the page is wrong.
- **Planned**: agreed or proposed work that is not implemented.
- **Historical**: a dated snapshot. True at its date; package names, tables and line numbers may since have changed. Kept as evidence, not as guidance.

## Start here

| If you are... | Read, in order |
|---|---|
| A new engineer | [Product overview](product/overview.md), [Architecture overview](architecture/overview.md), [Engineering conventions](engineering/conventions.md), [Testing](engineering/testing.md). Then the topic page for the area you change. |
| Reviewing a pull request | [Engineering conventions](engineering/conventions.md), [AGENTS.md](../AGENTS.md), the topic page for the touched area, [CI/CD](engineering/ci-cd.md). |
| Installing an alpha build | [Product overview: installing and first run](product/overview.md#installing-and-first-run-alpha), then [known limitations](product/overview.md#known-limitations-current). |
| Cutting a release | [Release](engineering/release.md), [CI/CD](engineering/ci-cd.md), [ACP adapter licences](engineering/acp-adapter-licenses.md). |
| Asking why something is the way it is | [Decisions (ADRs)](architecture/decisions.md), then [history](history/README.md). |

## Current

| Page | What it answers |
|---|---|
| [product/overview.md](product/overview.md) | What Antra is, who it is for, the issue workflow, known limitations, what has been measured, installing and first run, what is hidden or not built |
| [architecture/overview.md](architecture/overview.md) | Processes, code layout, interfaces (Wails, MCP, OTLP), configuration, data locations, enforced boundaries |
| [architecture/runtime.md](architecture/runtime.md) | How an issue is executed: phases, turns, review, recovery, delivery, budgets |
| [architecture/database.md](architecture/database.md) | SQLite schema, migrations, backups and upgrade; DuckDB telemetry; files on disk |
| [architecture/knowledge.md](architecture/knowledge.md) | How engineering knowledge is selected, limited and recorded per turn |
| [architecture/decisions.md](architecture/decisions.md) | The ADRs, with a status index against current code |
| [engineering/conventions.md](engineering/conventions.md) | Code, test, safety and documentation rules, and which a tool enforces |
| [engineering/testing.md](engineering/testing.md) | Evidence classes, everyday checks, build tags, native runs |
| [engineering/ci-cd.md](engineering/ci-cd.md) | The four GitHub workflows and how to run their checks locally |
| [engineering/release.md](engineering/release.md) | Packaging and publishing the macOS alpha |
| [engineering/acp-adapter-licenses.md](engineering/acp-adapter-licenses.md) | ACP adapter licensing; one open blocker |
| [operations/antra-cli.md](operations/antra-cli.md) | The `antra` command agents use: every command, flag and error |
| [operations/chat-conversations.md](operations/chat-conversations.md) | Direct chat conversations: lifecycle, scope and history |
| [operations/chat-permission-approval.md](operations/chat-permission-approval.md) | How a native agent's permission request reaches the Owner in Chat |
| [operations/chat-decision-card.md](operations/chat-decision-card.md) | How a native agent's question becomes a decision card in Chat |

Closer to the code: [app/README.md](../app/README.md) (commands), [frontend boundaries](../app/frontend/src/ARCHITECTURE.md), [DuckDB store](../app/internal/store/duckdb/README.md).

## Planned

| Page | Status |
|---|---|
| [planned/retention-policy.md](planned/retention-policy.md) | Design only (needs the Owner's approval to implement); no deletion code exists |
| [planned/benchmark-v1.1-plan.md](planned/benchmark-v1.1-plan.md) | Plan for the next benchmark; not started |

## Historical and research

| Location | What it holds |
|---|---|
| [history/README.md](history/README.md) | Index of dated snapshots: progress log, the 2026-12-13 system baseline, PR #207 baseline and QA, M1 runbooks, evidence reports |
| [benchmarks/native-vs-antra](../benchmarks/native-vs-antra/README.md) | Benchmark V1: native harness vs Antra, method, results and case study |
| `engineering/handbook/` | Static HTML handbook (2026-12-12): purpose, architecture history, native findings, learnings, benchmark, market. Open `engineering/handbook/index.html` in a browser. |
| `engineering/agents/`, `engineering/skills/` | Reference knowledge manifests; not loaded by the app ([NOTICE](../engineering/NOTICE)) |

V1 documentation was removed on 2026-12-12 and remains in git history, for example `git show fbdb641:docs/archive/v1/README.md`.

## Keeping this map true

Add a page here when you add one. When you change behaviour, update the Current page in the same pull request and its "checked against" line. Move a page to `history/` with `git mv` when it stops describing the code, and add a dated banner rather than editing its body.
