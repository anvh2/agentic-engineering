# V2 Go architecture

This refactor follows the approved Engineering Knowledge manifest at
`anvh2/engineering-knowledge/main@4a278a7f1ee2d0ec195b18419e8b12e7e23eda75`.
The task uses the Developer role for implementation and the Architect role for
boundary design. The Go service layout and its applicable chapters are used as
patterns for the V2 Wails, embedded MCP and SQLite architecture. The Team Go
service profile describes a separate stack.

## Package map

| Current location | Target layer |
| --- | --- |
| Root `main.go` and Wails binding files | `app/main.go` is the Wails entry point and calls `cmd.Run`. `cmd` registers the four public bridge objects in the `cmd` namespace. `frontend/assets.go` embeds the built web assets. |
| Root issue and collaboration runtime wiring, including the macOS linker flag | `cmd` composes configuration, desktop handlers, storage, issue services and the MCP endpoint. It owns startup and shutdown. |
| Root Wails handlers, lifecycle context, and event delivery | `internal/handler/desktop` adapts chat, knowledge, diagnostics and trusted issue operations to Wails. It owns coalesced issue notifications. |
| `harness_console.go`, `chat_stream.go` | `internal/service/chat` for session orchestration, knowledge traces and display events. |
| `acp_chat.go`, `acp_session_pool.go` | `internal/external/acpclient` for ACP protocol, process and pooled session lifecycle. |
| `internal/agent`, `internal/discovery`, `internal/workspace` | `internal/external/{agent,discovery,workspace}` for native harness and Git adapters. |
| `internal/knowledge` | `internal/service/knowledge` for import, applicability, selection and materialization, and `internal/external/github` for GitHub access. |
| `internal/core` | `internal/service/core` for collaboration rules, `internal/models/coordination` for shared records, and `internal/store/sqlite` for typed SQLite operations. |
| `internal/storage` | `internal/store/sqlite` for connection management, desktop records and transactions. `db` embeds the versioned SQL migrations from `db/migrations`. |
| `internal/collaboration`, `internal/issues`, `internal/team` | `internal/service/{collaboration,issues,team}` for native turn workflow, issue execution and configured agents. The desktop command composes storage, services and MCP at startup. |
| `internal/mcp` | `internal/handler/mcp` for the authenticated loopback transport. |
| `internal/core/coretest`, `spikes/acp` | Black-box tests live under `tests/<package>` with shared fixtures in `tests/helpers`, and the ACP handshake stays a separate module. `tests/collaboration` holds the tagged socket test that CI runs. |

The desktop command wires handlers and services. Handlers consume service
contracts. Services decide which operations share a transaction. The
`internal/store` contract gives the SQLite adapter control of transaction
execution without exposing SQL, connection types or dialect to services. Stores and adapters consume shared models
without reaching into services or handlers. `internal/pkg` holds utilities without
domain logic, including the public error catalog in `internal/pkg/erp`. Package
rules are checked by `tools/dependencies_test.go` in the normal race suite.

End-to-end tests drive issue execution with `tests/helpers/agentmock` in place of
the native CLIs. `tests/helpers/execfixture` assembles the real store, worktrees,
turn runner, issue service and, when asked, the MCP endpoint.

## State and compatibility

| State | Writer and invariant |
| --- | --- |
| Objectives, participants and initial tasks | Core validates assignments and inserts the objective, participants and tasks in one SQLite write transaction. |
| Messages and independent reviews | Core commits each message before notifying the runner. Message replay uses the unique objective, sender and key tuple. A new review uses its turn and content to derive its primary key. The review and its message commit together. The live turn is checked under the same lock. |
| Claims, submissions and Director verdicts | Core checks the task transition, actor and expected revision. SQLite applies a compare-and-swap update. Director acceptance requires the latest independent approval when the objective has a reviewer. |
| Native sessions, turns and usage | Core persists session and turn intent, the token digest and any wake reservation before launch. Finish commits the guarded terminal state, usage and revocation together. Startup interrupts abandoned running turns and revokes their credentials. |
| Issue execution view | The issue service owns phase transitions. SQLite commits checkpoints, attempts and the related Working issue status together. The process holds worker and lease handles. Only the desktop service exposes Director operations. |
| Team roles | Roles named by the manifest (`kind: roles`) are imported with the knowledge source in one transaction. An imported role keeps its manifest entry ID, pack, version, revision and checksum, is read-only, and updates in place so agents keep referencing it by name. Custom roles are never overwritten and a name clash is reported. A role the source drops is deleted unless an agent uses it, then it is kept and marked retired. The execution context takes role text from SQLite and omits the matching role document, so it is injected once. |
| Team and Working records | SQLite is authoritative for Team profiles, roles, global documents, the knowledge source, projects and their configuration, Working issues, comments, activity, desktop settings, harness executables, the selected project and chat history. The frontend writes no browser storage. |
| Chat history | The chat service stores the Director's message before a native run and the reply after it, including failures and stops. A prompt that cannot be stored is not sent. A new ACP adapter resumes the stored native session (`session/resume`) when the harness, directory, knowledge and role are unchanged. Otherwise the new session receives a bounded recap of the stored exchanges. |
| Run recovery | A running turn checkpoints every five seconds. A retry reuses worktrees and the native session; the model is chosen again per turn. A session that answers under another identity, or fails without confirming one, is retired. |
| Knowledge and ACP chat | Knowledge selection produces selected and available events. Chat emits injected events when starting a new prompt with bootstrap. Session reuse sends the new prompt and refreshed paths. Native read evidence requires separate observation. |

SQLite retains migrations 001–005 and appends forward migrations for Working and execution state.
The pool defaults to eight open connections and two idle connections to balance
concurrent reads with one WAL writer. Connection lifetime defaults to zero
because local SQLite connections have no upstream rotation requirement. The
lock wait defaults to ten seconds. WAL uses full synchronization so critical
acknowledgements follow durable commits. That choice adds a sync to write
transactions and needs a representative macOS performance baseline. Migrations
recheck their version under the write lock and preserve the pre-upgrade copy.

Delivery of an isolated change is checked with `git merge-tree` and `git status`,
which leave the Director's checkout unchanged. That check needs Git 2.38 or later;
older Git leaves the status unknown.

Wails commands run from `app`. Project resources and bundle output
stay under `app/build`, and generated bindings stay under `app/frontend/src/wailsjs`.
Existing MCP operation names, Wails bridge names, JSON fields and SQLite
tables are preserved. A binding test fixes the set of operations exposed under
`window.go.cmd`. Wails generates TypeScript model namespaces from their Go
packages. The Team sync DTO lives in `cmd` for its frontend caller.
The packaged macOS executable links UniformTypeIdentifiers explicitly for
Wails file dialogs. Migrations are forward-only and a build refuses a newer
schema, so a rollback restores the pre-migration backup. Each version retains the existing pre-migration backup
path for a failed upgrade.

## Open standards findings

| Rule | Evidence and reason |
| --- | --- |
| DB-12, DB-14, DB-15, DB-16, DB-19, DB-20, DB-21, DB-23 | Coordination migrations 001–003 already define text primary IDs, `handle`, lowercase status values, historical names such as `languages_json`, and incomplete schema comments. These identifiers are used in persisted data and MCP contracts. Converting them requires forward migrations and compatibility fixtures for deployed databases. Migration 004 documents the normalized desktop schema separately. |
| ARC-10 | Legacy JSONL chat and collaboration still use separate native event parsers in `internal/service/chat/stream.go` and `internal/external/agent`. Interactive partial responses and collaboration's persisted provider counters have different output contracts. Consolidating shared decoding needs provider replay fixtures that cover both contracts. |
| GO-15, SEC-09 | Native probes and workspace Git commands are time-bounded but still use package defaults. GitHub sync has configured timeouts and bounded subprocess output, while Git itself can download a checkout larger than the manifest and selected-document limits. Strict download quotas require an alternative fetch/materialization path or a repository-wide quota. |
| GO-11, GO-13, OBS-04, OBS-05 | Coordination and MCP apply the central error catalog. Issue worker and knowledge source diagnostics still include some dependency-specific errors. Native JSONL evidence retains provider and command output with restricted permissions. The turn token and recognizable credential formats are redacted from execution events; secrets without a recognizable format, patch evidence, chat replies and Wails framework diagnostics still need an evidence redaction policy. |
| OBS-01, OBS-03, OBS-06 | Local logs, event order and usage are available, and storage write latency has benchmarks. Resource and UI responsiveness baselines, end-to-end trace propagation, and authenticated per-document read evidence remain unverified. |
| SEC-03, TST-07, TST-11 | Mock and loopback tests cover scoped authorization, expiration, revocation, single flight and recovery. Authenticated Claude/Codex runs and a clean-user distribution exercise require authorized native sessions and an inference budget. |
| GO-10, DEL-06 | The module requires Go 1.26.11 and lints with golangci-lint v2.15.0, limited to the analyzers the earlier v1 configuration ran, plus gofmt. With `golang.org/x/net` v0.62.0, the default and macOS desktop-tagged `govulncheck` v1.1.4 scans find no called advisories. CI runs the desktop-tagged scan. |
| DEL-06 | Source-only Gitleaks v8.30.1 found zero matches. The full local directory scan reported 18 generic-key matches under the ignored vendor tree. The CI workflow and README use the `github.com/zricethezav/gitleaks/v8` module path accepted by the pinned release. |

The upgrade from `golang.org/x/net` v0.35.0 resolved desktop-tagged advisories
GO-2025-3595, GO-2026-4440, GO-2026-4441, GO-2026-5025, GO-2026-5027 through
GO-2026-5030, GO-2026-6860 and GO-2026-6866. These results refer to static
reachability. No vulnerability was reproduced.

## Executed verification

M1 audit on 2026-12-01, darwin/arm64, Go 1.26.11. CI results are on PR #82.

| Check | Result |
| --- | --- |
| Frontend typecheck and build | Passed. |
| gofmt, `go vet` (also with `nativeacceptance`), `go build`, golangci-lint v2.15.0 | Passed, 0 lint issues. |
| `go test -race ./...` and `-tags integration ./tests/...` | Passed. The execution, recovery, issue and native process packages also passed five repeated race runs. |
| `govulncheck -tags desktop` | No called advisories. |
| `wails build` in an isolated copy | Passed; generated bindings match the committed ones. |
| Desktop smoke with an empty data directory | Preflight rejected an unavailable Codex model with zero native turns; the result survived a restart; no browser storage was written. |
| Upgrade of a schema 18 database from the previous build | Upgraded to 21 with a backup; history intact; the pending result was accepted. |
| Desktop chat smoke with a script as the native CLI | `/help` and one prompt with its reply, and the selected project, survived a restart; no browser storage was written. |
| Follow-up on `f6dfae4`: every CI step and `wails build` on an exported copy | Passed; 0 lint issues, no vulnerabilities, no leaks, bindings match the committed ones. Execution, recovery, issue, native process and storage packages passed five repeated race runs before the rebase onto `a14cd38`. |
| Follow-up desktop smoke: `wails dev` with an empty data directory and failing stub CLIs, driven in headless Chrome | Fresh start (confirm, cancel, new cycle, zero native turns), budget round trip, global document edit and removal reflected in the context preview, no browser storage, no page errors. The budget warning needs a run with reported cost and was checked only as a function. |
| Native Claude or Codex turns | Not run. |

Earlier verification, before the M1 audit:

The Wails rows below were recorded while the entry point was `cmd/desktop`,
before it moved to `app/`.

| Check | Result |
| --- | --- |
| `npm run typecheck` and `npm run build` in `frontend/` | Passed after regenerating Wails models. Vite warned about dependency directives. |
| `gofmt -l`, `go vet ./...`, `go build ./...`, and `go test -race -count=1 ./...` in `app/` | Passed on darwin/arm64 using Go 1.25.5. The race suite includes the import-boundary test, fresh and upgrade SQLite tests, and synthetic agent tests. |
| `golangci-lint run --timeout=5m ./...` | Passed with the configured v1.64.8. |
| `go test -race -count=1 -tags integration ./internal/collaboration` | Passed with loopback enabled. The default sandbox denied the listener. The test used a temporary SQLite database and a synthetic agent. |
| `wails build -s -m -nosyncgomod` in `cmd/desktop` | Passed for darwin/arm64 in an isolated copy after the frontend build, using Go 1.26.11. Wails generated byte-identical checked-in models and emitted its `time.Time` binding discovery message. |
| macOS bundle startup and `wails dev -s -m -nosyncgomod` in `cmd/desktop` | Both initialized schema version 5 with zero native turns in separate temporary data directories. The development frontend returned HTTP 200 on an isolated loopback port. |
| ACP spike `go test -race ./...`, `go build ./...` and initialize-only probes | The module built and both installed adapters negotiated ACP protocol 1. The Codex probe needed host access for its app-server. The probes sent no prompts. |
| `govulncheck` and Gitleaks | Executed against local source and public advisory data. Results and remaining release gates appear above. No CI run was triggered. |

Inspection covered the working tree, the local Engineering Knowledge checkout,
V2 design and evidence records, package imports, installed tools and advisory
outputs. Implementation changes stayed in `app/`. The repository README and
M1 acceptance runbook use the new command path. Build, test and scan artifacts
went to temporary directories. The existing workflow and progress edits were
preserved.
