# V2 Go architecture

This refactor follows the approved Engineering Knowledge manifest at
`anvh2/engineering-knowledge/main@1c9d388fd8eba483b6060a5193ebd69c3ce2898a`.
The task uses the Developer role for implementation and the Architect role for
boundary design. The Go service layout and its applicable chapters are used as
patterns for the V2 Wails, embedded MCP and SQLite architecture. The Team Go
service profile describes a separate stack.

## Package map

| Current location | Target layer |
| --- | --- |
| `app/main.go` and Wails binding files | `cmd/desktop` is the Wails entry point. It registers the four public bridge objects in the `main` namespace. `frontend/assets.go` embeds the built web assets. |
| Root issue and collaboration runtime wiring, including the macOS linker flag | `cmd/desktop` composes configuration, desktop handlers, storage, issue services and the MCP endpoint. It owns startup and shutdown. |
| Root Wails handlers, lifecycle context, and event delivery | `internal/handler/desktop` adapts chat, knowledge, diagnostics and trusted issue operations to Wails. It owns coalesced issue notifications. |
| `harness_console.go`, `chat_stream.go` | `internal/service/chat` for session orchestration, knowledge traces and display events. |
| `acp_chat.go`, `acp_session_pool.go` | `internal/external/acpclient` for ACP protocol, process and pooled session lifecycle. |
| `internal/agent`, `internal/discovery`, `internal/workspace` | `internal/external/{agent,discovery,workspace}` for native harness and Git adapters. |
| `internal/knowledge` | `internal/service/knowledge` for import, applicability, selection and materialization, and `internal/external/github` for GitHub access. |
| `internal/core` | `internal/service/core` for collaboration rules, `internal/models/coordination` for shared records, and `internal/store/sqlite` for typed SQLite operations. |
| `internal/storage` | `internal/store/sqlite` for connection management, desktop records, transactions and unchanged versioned migrations. |
| `internal/collaboration`, `internal/issues`, `internal/team` | `internal/service/{collaboration,issues,team}` for native turn workflow, issue execution and configured agents. The desktop command composes storage, services and MCP at startup. |
| `internal/mcp` | `internal/handler/mcp` for the authenticated loopback transport. |
| `internal/core/coretest`, `spikes/acp` | Shared test fixtures under `internal/testsupport` and a separate ACP handshake module. `internal/collaboration` contains the CI target for the tagged socket test. |

The desktop command wires handlers and services. Handlers consume service
contracts. Services decide which operations share a transaction. The
`internal/store` contract gives the SQLite adapter control of transaction
execution without exposing SQL, connection types or dialect to services. Stores and adapters consume shared models
without reaching into services or handlers. Package rules are checked by a Go
test alongside the normal race suite.

## State and compatibility

| State | Writer and invariant |
| --- | --- |
| Objectives, participants and initial tasks | Core validates assignments and inserts the objective, participants and tasks in one SQLite write transaction. |
| Messages and independent reviews | Core commits each message before notifying the runner. Message replay uses the unique objective, sender and key tuple. A new review uses its turn and content to derive its primary key. The review and its message commit together. The live turn is checked under the same lock. |
| Claims, submissions and Director verdicts | Core checks the task transition, actor and expected revision. SQLite applies a compare-and-swap update. Director acceptance requires the latest independent approval when the objective has a reviewer. |
| Native sessions, turns and usage | Core persists session and turn intent, the token digest and any wake reservation before launch. Finish commits the guarded terminal state, usage and revocation together. Startup interrupts abandoned running turns and revokes their credentials. |
| Issue execution view | The issue service owns phase transitions. SQLite commits checkpoints, attempts and the related Working issue status together. The process holds worker and lease handles. Only the desktop service exposes Director operations. |
| Team and Working records | SQLite is authoritative for configured Team profiles, Working issues and comments. The project catalog still carries browser-owned metadata. |
| Knowledge and ACP chat | Knowledge selection produces selected and available events. Chat emits injected events when starting a new prompt with bootstrap. Session reuse sends the new prompt and refreshed paths. Native read evidence requires separate observation. |

SQLite retains migrations 001–005 and appends forward migrations for Working and execution state.
The pool defaults to eight open connections and two idle connections to balance
concurrent reads with one WAL writer. Connection lifetime defaults to zero
because local SQLite connections have no upstream rotation requirement. The
lock wait defaults to ten seconds. WAL uses full synchronization so critical
acknowledgements follow durable commits. That choice adds a sync to write
transactions and needs a representative macOS performance baseline. Migrations
recheck their version under the write lock and preserve the pre-upgrade copy.

Wails commands run from `app/cmd/desktop`. Project resources and bundle output
stay under `app/build`, and generated bindings stay under `app/frontend/src/wailsjs`.
Existing MCP operation names, Wails bridge names, JSON fields and SQLite
tables are preserved. A binding test fixes the set of operations exposed under
`window.go.main`. Wails generates TypeScript model namespaces from their Go
packages. The Team sync DTO stays in `main` for its existing frontend caller.
The packaged macOS executable links UniformTypeIdentifiers explicitly for
Wails file dialogs. Rollback to the previous application build can use the
same migrated database. Each version retains the existing pre-migration backup
path for a failed upgrade.

## Open standards findings

| Rule | Evidence and reason |
| --- | --- |
| ARC-07, DB-02, DB-05, DB-09, DB-10, MSG-02, MSG-06 | Issue attempts, pending comments and the issue restart map still live in `internal/service/issues/service.go`. The durable turn and message records survive restart, but there is no authoritative issue-to-objective recovery record, stable idempotency key for start/comment retries, or durable workflow checkpoint binding every worktree and attempt. Completing this requires the storage and frontend cutover already specified in the V2 M1 runtime hardening design. |
| DB-12, DB-14, DB-15, DB-16, DB-19, DB-20, DB-21, DB-23 | Coordination migrations 001–003 already define text primary IDs, `handle`, lowercase status values, historical names such as `languages_json`, and incomplete schema comments. These identifiers are used in persisted data and MCP contracts. Converting them requires forward migrations and compatibility fixtures for deployed databases. Migration 004 documents the normalized desktop schema separately. |
| ARC-10 | Legacy JSONL chat and collaboration still use separate native event parsers in `internal/service/chat/stream.go` and `internal/external/agent`. Interactive partial responses and collaboration's persisted provider counters have different output contracts. Consolidating shared decoding needs provider replay fixtures that cover both contracts. |
| GO-15, SEC-09 | Native probes and workspace Git commands are time-bounded but still use package defaults. GitHub sync has configured timeouts and bounded subprocess output, while Git itself can download a checkout larger than the manifest and selected-document limits. Strict download quotas require an alternative fetch/materialization path or a repository-wide quota. |
| GO-11, GO-13, OBS-04, OBS-05 | Coordination and MCP apply the central error catalog. Issue worker and knowledge source diagnostics still include some dependency-specific errors. Native JSONL evidence retains provider and command output with restricted permissions and known-token redaction. Arbitrary secrets embedded in native output and sensitive Wails framework diagnostics need a broader evidence redaction policy. |
| OBS-01, OBS-03, OBS-06 | Local logs, event order and usage are available. Runtime latency/resource baselines, end-to-end trace propagation, and authenticated per-document read evidence remain unverified. |
| SEC-03, TST-07, TST-11 | Unit and loopback tests cover scoped authorization, expiration, single flight and revocation. Authenticated Claude/Codex desktop runs, app restart acceptance and a clean-user distribution exercise require authorized native test sessions and an inference budget. |
| GO-10, DEL-06 | The configured lint passed with local Go 1.25.5. On that compiler, the default vulnerability scan found 30 called standard-library advisories. Go 1.26.11 cleared those called findings in the default build, but the pinned golangci-lint v1.64.8 could not type-check the newer standard library. The macOS desktop-tagged scan using Go 1.26.11 still found ten called `golang.org/x/net/html` advisories. A coordinated toolchain, dependency and CI update remains a release gate. |
| DEL-06 | Source-only Gitleaks v8.30.1 found zero matches. The full local directory scan reported 18 generic-key matches under the ignored vendor tree. The existing CI workflow invokes a module path rejected by the pinned Gitleaks release. The README records the working path. The workflow is outside the requested `app/` change. |

The desktop-tagged Go 1.26.11 scan identified called advisories GO-2025-3595,
GO-2026-4440, GO-2026-4441, GO-2026-5025, GO-2026-5027 through GO-2026-5030,
GO-2026-6860 and GO-2026-6866. The default build reported dependency-only
GO-2026-5024 and GO-2026-6862 on that toolchain. These results refer to
static reachability. No vulnerability was reproduced.

## Executed verification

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
