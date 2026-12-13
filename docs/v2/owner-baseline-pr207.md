# PR #207 Owner baseline

Official Owner baseline for PR #207 (`refactor/service-modules`). It supersedes earlier proposals, audit findings and implementation decisions where they conflict. After any context compaction or session resume, re-read this file and the relevant engineering-knowledge before continuing, and continue from the actual branch state, not from a summary.

## Principles

Priority order: correctness and reliability, maintainability, simplicity, consistency, developer experience, performance and resource efficiency.

- Follow engineering-knowledge and the Owner's specific decisions.
- No over-engineering, premature abstraction or speculative design. Do not optimize line, package, struct or table counts mechanically; generated code is not handwritten complexity.
- Prefer reuse over new abstractions. Do not keep an implementation only because it exists. A refactor must solve a real problem, not rename or relocate files.

## Module architecture

Business-oriented modular monolith: Project, Team, Knowledge, Work, Collaboration, Execution, Delivery, Observability, Configuration. Each module owns its business logic and persisted models.

- No circular dependencies; no forwarding interfaces, wrappers or adapters without real value; no package that only holds one constant, helper or simple interface.
- Keep the shared database infrastructure and the transaction boundaries cross-module atomic operations need. A module does not get its own connection or transaction.

## Model and type conventions

- `<module>/model` holds only persisted models and persisted state types (including typed structs persisted as JSON), named by business entity (`model.Project`, `model.Agent`, `model.Conversation`, `model.Message`, `model.Execution`, `model.Usage`, `model.Setting`). No `Record`, `Entity`, `Row` or `PersistenceModel` suffix.
- Each persisted entity has one canonical model. go-queryset is generated directly from it. No equivalent struct for the ORM, the store, a service or mapping.
- `<module>/api` holds public or cross-module contracts: requests, responses, queries, inputs/outputs, and projections or aggregates that are really needed. API types may reuse persisted models. A separate projection exists only for a real difference in semantics, representation, security or aggregation.
- Internal types live in the package that uses them, unexported when possible; `types.go` may hold internal types shared inside a package. No generic `dto`, `entity`, `common`, `shared` or `types` packages, and no empty `api` or `model` packages for form. No Protobuf.
- Audit every struct. Merge and reuse the canonical model unless there is a clear technical reason. Mapping functions that only copy fields are removed.

## Persistence and go-queryset

- go-queryset and GORM stay. QuerySet is the default for ordinary CRUD, applied consistently in every module; raw SQL stays for complex joins, CTEs, aggregations, atomic updates, idempotent operations and anything QuerySet does not fit. JSON columns and polymorphic relationships are not by themselves a reason to avoid QuerySet.
- Generation is done with the official tool and is reproducible; generated code is never handwritten. SQL migrations are the schema source of truth; no AutoMigrate. Transaction boundaries, atomicity, constraints and idempotency are preserved.

## Database (approved, not changed by this refactor)

22 tables. Team: role skill preferences as typed JSON in `roles`. Knowledge: one `knowledge` table. Collaboration: one `conversations` and one `messages` table (reviews and message deliveries inside messages); `issue_comments` stays independent. Execution: keep attempts, participants, sessions, turns and recovery history. Delivery: `deliveries`, `delivery_repositories`, `delivery_events`; operations as typed JSON. Observability: one SQLite `usage` table; DuckDB for detailed telemetry. Configuration: one `settings` table of typed JSON.

## Product scope

Removed and not to be restored: package/version gates, package registry, delivery dependency orchestration, in-app PR merge and mark-ready, CI/approval/branch-protection polling. Kept: local commits, patch export, authorized push, draft PR creation, delivery status and history, retry without rerunning agents, idempotency and crash recovery. GitHub owns review, CI, approval and merge after the draft PR is created and verified.

## Go conventions

Follow engineering-knowledge Go standards: group related variables with `var ()`, `if` for error handling, define complex struct inputs as variables first (inline only for small structs of about 2–4 fields), prefer generated code where an official generator exists, no unnecessary wrappers, aliases or helpers, no logic duplicated between modules. New code and refactors follow the target architecture, not legacy conventions.

## Runtime and data integrity

Never lose or change the semantics of: one conversation per issue; Retry and Start Fresh; execution attempts and generation history; native session continuity; participant attribution; message ordering and delivery state; review evidence; stop reason and first failure cause; usage attribution, token accounting and cost (unknown cost is never zero); delivery authorization and idempotency; crash recovery and transactional consistency. No fake production data or success states. Never modify the Owner's database; migration verification runs only on synthetic fixtures or protected copies.

## Process and completion

Re-read this baseline and engineering-knowledge, audit the actual code, fix violations directly, generate with the official tools, run targeted tests per module, self-review against each rule, then run the full regression once on the final head and finish the stabilization checks. Escalate only for a material architectural trade-off, a business-behavior change or anything outside the approved scope. Do not merge the PR, start M2 or run paid native inference without Owner approval.

Complete only when the code follows these conventions, no unnecessary duplicate models or mapping layers remain, QuerySet is consistent for suitable CRUD, there is no schema or behavior regression, generated code is reproducible, and the final regression and CI are verified. The final report states the violations found and fixed, the exceptions kept with their technical reason, the models, mapping layers and abstractions removed, the QuerySet coverage gained, and the test results and remaining blockers.
