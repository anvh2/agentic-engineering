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
| (new in V2) Delivery Management | `internal/models/delivery` for policies, the status transition table and plans; `internal/service/deliveries` for planning, the per-repository engine, gates and recovery; `internal/external/{remote,registry}` and `internal/external/workspace/publish.go` for the hosting provider, package checks and Git operations; `internal/store/sqlite/delivery.go` for persistence (migration 032). Dependencies point inward: the service depends on interfaces for Git, provider and registry, and `issues` reaches it through a small interface. See [the handoff](../docs/v2/delivery-management-handoff.md). |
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
| DB-14, DB-21 | Resolved by forward migration 025: five explicit coordination indexes follow `idx_`/`uq_` naming, and `participants.languages_json` and `assigned_json` lost the suffix. Upgrade test from schema 24 keeps the data and the single-flight constraints. Implicit SQLite indexes keep their engine names (DB-14 respects implicit indexes). |
| DB-12, DB-13, DB-16, DB-17, DB-18, DB-22, DB-23 | No finding from the 2026-12-02 pass: a scan of the migrated schema found no other `_json` column, unnamed explicit index or non-UPPER enum outside the coordination tables listed here. Not re-audited column by column. |
| DB-19 | **Open, needs an owner decision.** The coordination tables and the MCP tool contract call the identifier `handle` (the `to` argument of `send_message`, `participants.handle`). Renaming it to `username` changes a public agent-facing contract. Options: (a) keep `handle` in MCP and add a `username` alias field in both for one release, then remove `handle`; (b) rename at once and update every agent prompt; (c) record an exception. Recommendation: (a). Desktop tables already use `username`. |
| DB-20 | **Open, needs an owner decision.** `tasks.status`, `reviews.verdict`, `participants.duty` and `participants.agent` hold lowercase values that are part of the MCP contract and the UI run list; `objectives.status`, `sessions.state`, `turns.state` and `turns.trigger` are internal but reach the UI as labels. DB-20 asks for UPPER_SNAKE_CASE in the database, API and business logic, so converting only the database would leave the contract inconsistent. Options: (a) convert the internal four now and keep a translation layer at the MCP boundary; (b) convert everything with the DB-19 contract change; (c) record an exception. Recommendation: (b), in one release with DB-19. |
| DB-15 | **Open, needs an owner decision.** Coordination tables use opaque text primary keys that are also the public IDs agents see (for example turn IDs). DB-15 asks for integer keys and a separate `uid`. Converting rewrites every foreign key and the identifiers inside issued MCP tokens and evidence paths. Recommendation: record an exception for the five coordination tables and apply DB-15 to all new tables, which migrations 004 onward already do. |
| ARC-10 | **Open, needs an owner decision.** Legacy JSONL chat (`AE_CHAT_RUNTIME=legacy`, `internal/service/chat/stream.go`) and the collaboration adapters decode native events separately. The default chat runtime is ACP and does not use the legacy decoder. A shared decoder needs replay fixtures from real provider output for both contracts, which only an authenticated native run can record. Options: (a) keep until native fixtures exist (M1-22/23), then consolidate; (b) delete the legacy chat runtime, which removes the duplicate and a fallback the owner may still want. Recommendation: (a). |
| GO-15, SEC-09 | Resolved. Probe, Codex model catalog and workspace Git command deadlines are configuration (`AE_PROBE_TIMEOUT`, `AE_MODEL_CATALOG_TIMEOUT`, `AE_WORKSPACE_COMMAND_TIMEOUT`). Knowledge sync clones with `--filter=blob:limit=2m` and refuses a checkout above `AE_KNOWLEDGE_MAX_BYTES` (default 64 MiB); an oversize fetch leaves the previous revision in place. The partial clone filter depends on the server honouring it; the size check does not. |
| GO-11, GO-13, OBS-04 | Coordination and MCP apply the central error catalog. Issue worker and knowledge source diagnostics still include some dependency-specific errors. |
| OBS-05 | Mostly resolved. The runner redacts the turn token and recognizable credential formats from every native event, error and final text before evidence, storage or the UI, whichever adapter ran (fault-injection test scans SQLite, the write-ahead log and evidence). Secrets without a recognizable format, patch evidence and Wails framework diagnostics are not covered. |
| OBS-01, OBS-03, OBS-06 | Local logs, event order, usage, storage latency, persistence throughput under concurrent streams, UI timer drift and application CPU/memory under load have baselines (see the M1 checklist). End-to-end trace propagation across the MCP boundary and authenticated per-document read evidence remain unverified. |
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
