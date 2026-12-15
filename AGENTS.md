# Antra (Agentic Engineering) — engineering rules

Binding rules for people and agents changing this repository. The reasons and the checks that enforce them are in [docs/engineering/conventions.md](docs/engineering/conventions.md).

## Before you change code

- The application lives in `app/`. Read [docs/README.md](docs/README.md), then [architecture/overview.md](docs/architecture/overview.md) and the Current page for the area you touch ([runtime](docs/architecture/runtime.md), [database](docs/architecture/database.md), [knowledge](docs/architecture/knowledge.md)). Read [decisions.md](docs/architecture/decisions.md) before changing a runtime contract.
- Open `docs/history/` only when a claim needs its source; it is dated and may be stale. V1 is in git history only; do not follow obsolete Mastra instructions.
- Preserve `engineering/` as reference knowledge; the app does not load it.

## Rules

- English for code, documentation, commits, reports and handoffs.
- Native harness first: preserve Claude Code and Codex native tools, skills, permissions, sandbox and context management. Roles are configurable and independent of harness identity.
- Keep one Go application with Wails, SQLite and embedded MCP. Do not introduce external brokers, a second application or a replacement harness without explicit approval.
- Preserve the human boundaries: the Director's acceptance and permanent knowledge approval. Never bypass native permissions or expose credentials. Do not start paid inference without authorization.
- Isolate new worktrees under the canonical checkout's `.worktrees/`. Do not modify another checkout, terminate another session, delete local runtime evidence, force-push or merge `master` without authorization.
- Repository evidence wins over reports. Distinguish mock, integration, build and authenticated native evidence. Never claim unrun tests passed.
- The repository is public: never commit the Owner's data, real paths or row counts.
- Treat all of `app/` as actively developed, not legacy. When you modify code that violates current standards, bring it into line; keep unrelated scope out of the change.
- Code layout and import direction follow [ADR-018](docs/architecture/decisions.md#adr-018--one-go-application-organised-by-owning-module); `app/tools/dependencies.go` enforces them.
- One test file per code file: `<file>_test.go` beside `<file>.go` (enforced by `app/tools/layout.go`). Tests that span files or need a build tag the code does not have go in `app/tests/`. When a test file grows too long, split the code, not the test.
- Verify the frontend with `npm run typecheck`, `npm test` and `npm run build` in `app/frontend`; then Go with `gofmt`, `go vet ./...` and `go test -race -timeout 45m ./...` in `app` (Go's default 10-minute timeout is too short: `tests/execution` alone takes about 30 to 35 minutes under `-race` on a 4-CPU machine; on Linux the two macOS process-table packages fail, see [testing](docs/engineering/testing.md)). Verify the Wails build and native behaviour on macOS separately.
- When behaviour changes, update the Current documentation page in the same change.

## Engineering knowledge

- Use [engineering-knowledge/main](https://github.com/anvh2/engineering-knowledge/tree/main) as the authoritative knowledge contract. Match `manifest.json` fields `load`, `roles`, `languages`, `status` and stable document IDs; never infer applicability from paths or hardcode provider identities as roles.
- Pack-level `approved` does not approve individual `draft` documents. Keep per-entry status visible; Markdown policy never permits bypassing the native harness, sandbox or human approval.
- Mandatory bootstrap is engineering DNA, the matching role and applicable standards within the 24 KB document-body budget. On-demand documents stay scoped by role, language and assignment; never inject every assigned document into each prompt.
- Report actual native usage separately from byte-based context estimates. Trace `selected`, `available`, `injected` and observed reads as distinct evidence; do not present an available document as read.
- Follow the Go, testing, delivery, security and autonomy standards: `gofmt`, grouped declarations, context and cancellation propagated, error paths verified, read-only inspection by default, executed checks reported.
