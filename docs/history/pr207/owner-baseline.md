# PR #207 Owner Decision Baseline

> **Historical decision record.** The Owner's baseline for PR #207 (2026-12-13). PR #207 is merged and the models it froze are implemented (migration 057); its "Status of the approved models" section describes the state before implementation. Its principles, model conventions and engineering standards remain in force and are summarized in [database conventions](../../architecture/database.md#persistence-conventions) and [engineering conventions](../../engineering/conventions.md).

Official Owner baseline for PR #207 (`refactor/service-modules`). It supersedes earlier proposals, audit findings, ADR text and implementation decisions where they conflict (the list is in [Superseded decisions](#superseded-decisions)). After any context compaction or session resume, re-read this file and the relevant engineering-knowledge before continuing, and continue from the actual branch state, not from a summary.

Last consolidated: 2026-12-13. State of that date: the SQLite models are **approved and frozen** and exist as Go code in `app/internal/models/`; nothing in the application uses them yet.

## Principles

Priority order: correctness and reliability, maintainability, simplicity, consistency, developer experience, performance and resource efficiency.

- Follow engineering-knowledge and the Owner's specific decisions.
- No over-engineering, premature abstraction or speculative design. Do not optimize line, package, struct or table counts mechanically; generated code is not handwritten complexity.
- Prefer reuse over new abstractions. Do not keep an implementation only because it exists. A refactor must solve a real problem, not rename or relocate files.
- Pre-release: the product has not shipped, so old data does not have to be carried over (see [Migration](#migration-requirements)). This never allows touching the Owner's real database.

## Package architecture

Business-oriented modular monolith: Project, Team, Knowledge, Work, Collaboration, Execution, Delivery, Observability, Configuration. Each module owns its business logic.

- **One central persisted-model package: `app/internal/models` (package `models`), one file per module** (`project.go`, `team.go`, `knowledge.go`, `settings.go`, `issue.go`, `execution.go`, `conversation.go`, `delivery.go`, `usage.go`) plus **`enums.go`** for the enums several modules share (`Harness`, `Actor`, `WorkspacePolicy`, `CommitPolicy`, `DeliveryPolicy`, `ReviewVerdict`, `MessageDeliveryStatus`). There is no `common.go`. This replaces the per-module `<module>/model` packages and their `record.go` files; those are removed when the services are moved onto `models`.
- `models` imports only `models` (`app/tools/dependencies.go` already classifies `internal/models` as the models layer). Where a persisted document needs a type from `api`, `external` or `workspace`, `models` declares a typed mirror (for example `ExecutionMetadata.Project` is a `*ProjectMetadata`).
- Each persisted entity has one canonical model, and its go-queryset is generated directly from it in the same package. No equivalent struct for the ORM, the store, a service or a mapping.
- `<module>/api` keeps public or cross-module contracts: requests, responses, queries, projections and aggregates that are really needed. API types may reuse `models`. A separate projection exists only for a real difference in semantics, representation, security or aggregation. The Go package name stays the module name because Wails derives the TypeScript namespace from it.
- Internal types live in the package that uses them, unexported when possible; `types.go` may hold internal types shared inside a package. No generic `dto`, `entity`, `common`, `shared` or `types` packages, no empty `api` package for form, no Protobuf.
- Keep the shared database infrastructure and the transaction boundaries cross-module atomic operations need. One SQLite store package; a module does not get its own connection or transaction (D6).
- DuckDB (`internal/store/duckdb`) is an analytical projection. It is not forced onto GORM or go-queryset and takes no part in budget enforcement.
- No circular dependencies; no forwarding interfaces, wrappers or adapters without real value; no package that only holds one constant, helper or simple interface.

## Model conventions (all of `app/internal/models`)

- **Keys.** Every table has `ID int64`, a single sequence. There is no public `uid`. Business keys use `Key` (`Issue.Key`, `Project.Key`) and idempotency keys use `Key *string`. Uniqueness is enforced by SQL migrations (unique and partial indexes), never by `uniqueIndex` in GORM tags.
- **Time.** `time.Time` / `*time.Time`. Columns are declared `DATETIME` (modernc cannot scan a `TEXT`-declared column into `time.Time`). `CreatedAt` on every table, `UpdatedAt` on every editable row. Immutable rows (`Usage`, `IssueComment`, `IssueActivity`, `ExecutionEvent`, `DeliveryEvent`, `ProjectRepository`) have no `UpdatedAt`. `Message` is mutable (delivery state) and has one. Terminal timestamps keep their business names: `ClosedAt`, `EndedAt`, `CompletedAt`, `AcceptedAt`.
- **Enums.** Every state, status, kind, type and policy is a typed string with UPPER_SNAKE_CASE values. Constants are named `<TypeName><Value>` (`DeliveryEventKindPROpened`, `MessageBlockStatusInProgress`). Frontend labels are derived at the UI edge.
- **Metadata.** One typed `Metadata` struct per table in a `serializer:json` column (snake_case tags), instead of raw JSON or several JSON columns. JSON tags carry `omitempty` only on optional fields.
- **Money.** Integer micro-USD (`CostMicroUSD`); an unknown cost is `NULL`/`UNKNOWN`, never zero.
- **Nullability.** Pointers mean "not reported/not set" and are never conflated with zero (`Usage` counters, `Usage.CostMicroUSD`). go-queryset cannot generate for a pointer to a named string type, so an optional enum is a non-pointer with an empty value and the migration enforces the exact set (`Message.Verdict` is `''` unless the message is a `REVIEW`).
- **Concurrency.** Optimistic-lock counters are named `Version` (`Issue`, `Execution`, `Delivery`, `DeliveryRepository`).
- **Attempts.** `AttemptID` stores a reference; `AttemptNumber` (also `FirstAttemptNumber`, `EscalatedAttemptNumbers`) stores the ordinal.
- **Usernames.** `AgentID` is the internal identity; `Username` is the routing protocol and historical attribution (`Message.Sender`, `Message.Recipient`, `ExecutionParticipant.Username`).
- Each file has `//go:generate go tool goqueryset -in X.go -out=autogenerated_X.go` and `// gen:qs` markers on persisted structs, and a `TableName()` method.

## Target SQLite models (22 tables)

The Go files in `app/internal/models/` are the source of truth for fields and tags; this section records what they decide and what the schema must enforce.

**Project** (`project.go`)
- `projects`: `Key` unique (was `IssuePrefix`); `DeliveryPolicy`; typed `Metadata` (profile, knowledge, sources, tools, environments). No default repository.
- `repositories`: `LocalPath` unique after path normalization; Git is the identity, so no `CanonicalID`.
- `project_repositories`: own `ID`; unique `(project_id, repository_id)`.

**Team** (`team.go`)
- `agents`: unique `Username`; `Status` `ACTIVE`/`INACTIVE`; `Harness`; `Model`; `Effort`; `Metadata{KnowledgeRoot, Languages, Assigned, AssignedGroups}`. The four metadata fields are kept: audited as functional (agent knowledge-root override, language and document selection in `knowledge/select.go`).
- `roles`: `Status` `ACTIVE`/`INACTIVE`; `Metadata{Import, SkillExclusions}`. An imported role is editable and a later sync overwrites it. No origin column.

**Knowledge and Configuration** (`knowledge.go`, `settings.go`)
- `knowledge`: one table, `Status` `DRAFT`/`PUBLISHED`; unique `(name, status)`.
- `settings`: singleton; `ProjectID` is the selected project; `Metadata{Desktop, HarnessPaths, KnowledgeSource}`. The knowledge source lives here, not in a table of its own.

**Work** (`issue.go`)
- `issues`: unique `Key`; `ProjectID` required; no repository column (an issue may span repositories); `Version`; `WorkspacePolicy`, `CommitPolicy`.
- `issue_comments`: `Key *string` for idempotency; stays independent of Collaboration.
- `issue_activities`: `Kind`, `Actor`, typed `Metadata`.

**Execution** (`execution.go`) — frozen, no further refactor round
- Issue to Execution is 1:N. Start Fresh creates a new Execution and, in the same transaction, moves the old non-terminal one to `CANCELLED` together with its attempts. Retry is a new Attempt in the same Execution. Resume continues. There is no generation: `ExecutionID` replaces it.
- `executions.Phase` has 10 values: `PREPARING`, `RUNNING`, `STOPPING`, `IN_REVIEW`, `ACCEPTING`, `ACCEPTED`, `STOPPED`, `INTERRUPTED`, `FAILED`, `CANCELLED`. Partial unique index `UNIQUE (issue_id) WHERE phase NOT IN ('ACCEPTED','CANCELLED')`.
- `Metadata` is the typed checkpoint (derived data removed). Per-attempt data stored at execution level is the current checkpoint; history lives in messages and deliveries.
- `execution_attempts`: `AttemptStatus` has 7 values including `CANCELLED`; `Key` for idempotency.
- `execution_participants`: frozen context (`ContextText`, document lists, byte sizes) is written at Prepare; `ReadMessageID` is the mailbox cursor; `Metadata.Model` is the requested model and stays (read on every turn and by checkpoint recovery).
- `execution_sessions` are created only at native launch. `execution_turns` carry `TurnLaunch` (resolved model, effort, groups). `execution_events` keep `Kind string` for the idempotency check and a typed observation payload.

**Collaboration** (`conversation.go`)
- `conversations`: `Type` `ISSUE`/`AGENT`/`HARNESS`; `RefID string`; `ProjectID *int64`; `Metadata{RepositoryDir, LatestSession{SessionID, Scope, ContextSize, ContextUsed}}`. No title and no status: the title is derived (issue key and title, agent name, harness name). One conversation per issue across all its executions. Unique `(type, ref_id, ifnull(project_id, 0))`; an `ISSUE` conversation has no project; `HARNESS` `ref_id` is `CLAUDE` or `CODEX`.
- `messages`: `Type` `TEXT`/`HANDOFF`/`REVIEW`; `SenderType` `HUMAN`/`AGENT`/`SYSTEM`; nullable `ExecutionID`, `AttemptID`, `TurnID`; `Key` and `Checksum` for idempotency; `Verdict` plus `Metadata{Review{Summary, Verification}, Deliveries, Blocks, Error}`; `Recipient` is the inbox routing key. Reviews and message deliveries have no tables of their own; `Content` of a review is the rendered notice that was delivered.
- Collaboration owns conversations, messages, mailbox and review only. It holds no usage accounting and no duplicate execution state.

**Delivery** (`delivery.go`)
- `deliveries`: one per accepted attempt; no issue column; `RemoteAuthorized bool`; `Version`; statuses `PLANNED`, `PENDING`, `RUNNING`, `PARTIAL_SUCCESS`, `BLOCKED`, `FAILED`, `COMPLETED`.
- `delivery_repositories`: statuses `PENDING`, `RUNNING`, `COMPLETED`, `BLOCKED`, `FAILED`; own `Version` replaces the recovery revision as the retry token; `Metadata{Recovery, Operations}` is the typed operation ledger. The engine derives "preparing/committing/pushing" from the ledger, not from status. The delivery snapshot is immutable and independent of the execution checkpoint, so retry does not rerun agents.
- `delivery_events`: own table, `Actor` is the shared enum.

**Observability (SQLite)** (`usage.go`)
- `usage`: one table; `TurnID` XOR `MessageID`; per Turn × Harness × Model, or one per chat reply. Unique `(turn_id, harness, model) WHERE turn_id IS NOT NULL` and `(message_id) WHERE message_id IS NOT NULL`. Counters nullable; `Reasoning` is analysis only and is never added to `Output`; `CostKind` `ESTIMATED`/`REPORTED`/`UNKNOWN`; `Coverage`; `NormalizationVersion`; `Metadata{Cumulative}` (micro-USD) keeps the Claude and Codex session baseline for deltas and recovery. No raw usage is stored anywhere. Rows are immutable.
- SQLite is the source of truth for usage and budget enforcement.

## Integrity rules SQLite cannot check alone

A `CHECK` cannot read another table. Use, in this order: a composite foreign key where the keys are columns; a trigger (the 054 triggers are the precedent); transactional validation in the service inside the same transaction.

- `messages.attempt_id` must belong to `messages.execution_id`: add `UNIQUE (id, execution_id)` to `execution_attempts` and `FOREIGN KEY (attempt_id, execution_id) REFERENCES execution_attempts (id, execution_id)` on `messages`. A composite FK is not enforced when one column is `NULL`, so add `CHECK (attempt_id IS NULL OR execution_id IS NOT NULL)`.
- `messages.turn_id` must belong to `messages.attempt_id`: `UNIQUE (id, attempt_id)` on `execution_turns` and a composite FK, plus `CHECK (turn_id IS NULL OR attempt_id IS NOT NULL)`.
- An issue message's conversation must be the conversation of that execution's issue (`ref_id` is text): trigger or transactional validation.
- A turn's attempt and its session's participant must share an execution; a delivery repository must be a repository of the issue's project: transactional validation.
- Enum and nullability checks that are single-row stay `CHECK`s: for example `(type = 'REVIEW') = (verdict <> '')` and verdict in `APPROVED`/`CHANGES_REQUESTED`; `usage` exactly one of `turn_id`, `message_id`; `remote_authorized IN (0, 1)`.

## DuckDB simplification (14 tables to 9, or 7)

SQLite owns business state; DuckDB keeps telemetry observations only.

| Table | Decision |
|---|---|
| `traces`, `spans`, `span_events`, `context_components`, `configuration_snapshots`, `budget_snapshots` | Keep |
| `usage_records` | Keep, rename `usage`; `provider` becomes `harness`; `cost_kind` becomes `ESTIMATED`/`REPORTED`/`UNKNOWN` (was `UNAVAILABLE`) |
| `trace_agents`, `agent_turns` | Merge into the `AGENT_TURN` span attributes (agent, role, harness, ordinal, phase) |
| `knowledge_accesses` | Merge into `context_components` (action `READ`, attached to the turn span) |
| `acceptance_evidence` | Remove: no code produces it |
| `delivery_artifacts` | Remove: SQLite owns delivery results (`DeliveryOperationState.Result`) |
| `span_outcomes`, `trace_outcomes` | Keep until a spike on a disposable DuckDB file shows they can be folded into `spans` and `traces`. Folding means `UPDATE` on rows other tables reference by foreign key, which DuckDB rejects; the likely fix is dropping foreign keys in this projection. Crash reconciliation (`INTERRUPTED`) must keep working. |

Cross-database references become integers: `project_id`, `issue_id`, and `attempt_id` (unique per trace, replacing `(execution_uid, attempt)`). DuckDB's own `uid` and `payload_sha256` stay as its idempotency key. The schema is rewritten as a fresh migration set, not patched in place. Remove the matching readers and the Wails tracer view fields (`agents`, `turns`, `knowledge`, `acceptance`, `delivery`).

## Product scope

Removed and not to be restored: package/version gates, package registry, delivery dependency orchestration, in-app PR merge and mark-ready, CI/approval/branch-protection polling. Kept: local commits, patch export, authorized push, draft PR creation, delivery status and history, retry without rerunning agents, idempotency and crash recovery. GitHub owns review, CI, approval and merge after the draft PR is created and verified. Native acceptance stays paused and no paid inference runs without Owner approval.

## Migration requirements

- Forward-only, checksummed, never edit 043 to 056; add new numbered migrations (057 onward). The upgrade keeps the existing safety sequence: integrity and foreign-key check, verified backup, one transaction.
- Because the product has not shipped, rebuild the tables to the target shape and discard old rows instead of translating them. Verify only on synthetic fixtures or protected copies; never run against the Owner's real database or a copy holding real repository paths.
- Drop every `uid` column; make `id` the only identity; rename `issue_prefix` to `key`, `issues.revision` to `version`; drop `projects.default_repository_id`, `repositories.canonical_id`, `issues.repository_id`, roles' origin, conversations' `state`/title/status columns, `executions.generation`, usage `raw`.
- Declare timestamps `DATETIME`. Store micro-USD integers for cost.
- Add the CHECKs, unique and partial indexes, and composite foreign keys listed above, including the 10 execution phases, 7 attempt statuses, 5 delivery repository statuses, `HUMAN`/`RUNTIME` actors, `HUMAN`/`AGENT`/`SYSTEM` senders, `ACTIVE`/`INACTIVE` agent and role statuses, and `UNIQUE (issue_id) WHERE phase NOT IN ('ACCEPTED','CANCELLED')`.
- Value rewrites if any old row is kept: `DIRECTOR` and `USER` to `HUMAN`, `RETIRED` to `INACTIVE`, `PROVIDER_API_EQUIVALENT_ESTIMATE` to `ESTIMATED`.
- A separate DuckDB migration set for the simplification above.

## Service requirements

- Move every service and store onto `models` and delete the `<module>/model` packages, `record.go` mirrors and the mappers that only copy fields.
- Start Fresh: one transaction that cancels the old execution and its attempts and creates the new execution. Retry creates an attempt; resume continues the session.
- Prepare writes the frozen context into the participant; sessions are created only at native launch.
- The delivery engine derives its steps from the operation ledger; retry uses `DeliveryRepository.Version`.
- Keep Issue, Execution and Attempt statuses separate, with the transition logic centralized in one place and every transition atomic.
- `Message.UpdatedAt` is maintained whenever delivery state changes. Conversations are looked up by `(type, ref_id, project_id)`.
- Usage: write `ESTIMATED`/`UNKNOWN`, integer micro-USD, no raw; the Claude and Codex delta logic reads `Cumulative`. The chat session report shrinks to `SessionID`, `Scope`, `ContextSize`, `ContextUsed`.
- Budget enforcement reads SQLite only. The tracing recorder projects usage to DuckDB after the turn.
- Service logging and error handling follow the Go conventions below.

## Frontend requirements

- Wails bindings and the frontend move from public `uid` strings to integer ids; regenerate the Wails models.
- Enum rendering: the 10 execution phases, uppercase block kind and status, `HUMAN` senders and actors, `INACTIVE`; labels derive at the UI edge. Phase labels derive from the turn purpose, since turns no longer carry a phase.
- Chat: `/usage` and `/status` read the `usage` table; slash-command suggestions use the built-in list until a session opens; the session monitor shows context size and used only, with no cost.
- Tracer: drop the agents, turns, knowledge, acceptance and delivery sections that came from the removed DuckDB tables, or derive them from spans and `context_components`.
- `npm run typecheck` and `npm run build` pass in `app/frontend`.

## Engineering standards

- English for code, documentation, commits, reports and handoffs. Native harness first. Preserve human acceptance and permanent knowledge approval boundaries; never expose credentials.
- Go: group related declarations with `var ()`; handle errors with plain `if`/`else`, never `switch` for log messages or levels; never nest `if` inside `if err != nil`; define `logger := log.WithTracingContextValues(...).WithName("Type.Method")` once at the top of a function; a service logs the errors it produces and its callers do not log them again; no error-handling helper that only wraps `logger.Error`; no function that only wraps one call; complex struct inputs are variables first (inline only for 2 to 4 fields); no explanatory comments in handwritten code; no unnecessary wrappers, aliases or helpers.
- Tests: one `<file>_test.go` per code file beside it; tests spanning files or needing a build tag go in `app/tests/`; when a test file grows, split the code. Never claim an unrun test passed; separate mock, build, integration and authenticated native evidence.
- Persistence: go-queryset and GORM stay. QuerySet is the default for ordinary CRUD in every module; raw SQL stays for joins, CTEs, aggregations, atomic updates and idempotent operations. Generated code is never edited by hand and must be reproducible (`go generate ./internal/models` from a clean state yields byte-identical files). SQL migrations are authoritative; no AutoMigrate.
- Verify: `gofmt`, `go vet ./...` and `go test -race ./...` in `app` after the frontend build; `npm run typecheck` and `npm run build` in `app/frontend`; the layering test in `app/tools`. Verify the Wails build and native behavior on macOS separately.
- Privacy: the repository is public. Never commit the Owner's database details, real paths or row counts; never import company code.

## Runtime and data integrity

Never lose or change the semantics of: one conversation per issue; Retry and Start Fresh; execution attempts and history; native session continuity; participant attribution; message ordering and delivery state; review evidence; stop reason and first failure cause; usage attribution, token accounting and cost (unknown cost is never zero); delivery authorization and idempotency; crash recovery and transactional consistency. No fake production data or success states.

## Process and completion

Re-read this baseline and engineering-knowledge, audit the actual code, fix violations directly, generate with the official tools, run targeted tests per module, self-review against each rule, then run the full regression once on the final head. Escalate only for a material architectural trade-off, a business-behavior change or anything outside the approved scope. Do not merge the PR, start M2 or run paid native inference without Owner approval.

Complete only when the code follows these conventions, no unnecessary duplicate models or mapping layers remain, QuerySet is consistent for suitable CRUD, there is no schema or behavior regression, generated code is reproducible, and the final regression and CI are verified. The final report states the violations found and fixed, the exceptions kept with their technical reason, the models, mapping layers and abstractions removed, the QuerySet coverage gained, and the test results and remaining blockers.

## Status of the approved models

- Done: the nine model files, `enums.go` and their generated query sets in `app/internal/models/`; `gofmt` and `go vet` pass; generation was checked as reproducible. Executed checks are limited to those; no regression, CI or native run was done for this checkpoint.
- Not done: migrations, store and service changes, Wails bindings, frontend changes, the DuckDB rewrite and the removal of the per-module `model` packages. The models package has no tests yet because it holds declarations and generated code only; add tests where behavior is introduced.

## Superseded decisions

| Earlier decision | Now |
|---|---|
| `<module>/model` packages with `record.go` (ADR-018, "Where a type lives", "Models") | One central `app/internal/models` package, a file per module and `enums.go` |
| Integer key plus public `uid` (DB-15), business text keys, text identifiers for runtime entities | Single `int64` sequence per table; `Key` for business and idempotency keys |
| D3 message types `MAIL`/`DIRECTOR`/`AGENT`/`SYSTEM`, `ref_source` and `state` JSON | `Type` `ISSUE`/`AGENT`/`HARNESS`, typed metadata; message `TEXT`/`HANDOFF`/`REVIEW` with `SenderType` `HUMAN`/`AGENT`/`SYSTEM` |
| D4 an objective is a generation of an execution (`executions.generation`) | Execution 1:N per issue; `ExecutionID` replaces generation |
| D7 DuckDB duplicates are unchanged | Simplified as above |
| Usage cost `REAL` USD with `PROVIDER_API_EQUIVALENT_ESTIMATE`/`HARNESS_REPORTED`, raw JSON stored | Micro-USD, `ESTIMATED`/`REPORTED`/`UNKNOWN`, no raw |
| Actor `DIRECTOR`, role `RETIRED`, enum constants without the type prefix | `HUMAN`, `INACTIVE`, `<TypeName><Value>` |
| "Database (approved, not changed by this refactor)" of the earlier baseline | Replaced by the target models above; the 22-table count is unchanged |
