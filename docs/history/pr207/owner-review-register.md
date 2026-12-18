# PR #207 Owner Review Register

> **Historical.** Implementation register of PR #207 (2026-12-13/14), merged as `61bf2188`. It records the autonomous decisions, deviations and behaviour changes of the final implementation and is the best source for why the current code looks as it does.

Autonomous implementation session started 2026-12-13. Baseline SHA `7712fab3da28f0cb293e5785a5f1e19c7063f17e`, branch `refactor/service-modules`, working tree clean at start. Nothing is committed or pushed; every change below is an uncommitted working-tree change.

Re-read this file and [owner-baseline-pr207.md](owner-baseline.md) after every context compaction or session resume.

## How to read this register

- **Owner-approved**: stated in the Owner Decision Baseline or the autonomous-implementation brief.
- **Autonomous**: chosen during implementation where the Owner had not decided.
- **Deviation**: differs from an approved decision; evidence and reason are recorded.
- **Unresolved**: open finding.
- Recommendation: KEEP, CORRECT or RECONSIDER.

## Acceptance gates

| Gate | Status | Evidence |
|---|---|---|
| Baseline Go build | see Baseline evidence | `go build ./...` at baseline |
| Baseline Go unit tests | see Baseline evidence | `go test ./...` at baseline |
| Fresh SQLite initialization on target schema | PASSED (migration 057, `app/tests/store`, run before the test suite was broken by the contract changes) | D-03 |
| Services and stores on `app/internal/models` | PASSED (`go vet` of every package under `internal/`, `cmd` and the root) | D-05 to D-12 |
| Contracts in `app/api` | PASSED (build) | D-01, D-13 |
| DuckDB rewrite (7 tables) | PASSED (build, package tests, live run); integration tests NOT CONVERTED | D-02, D-09 |
| Frontend typecheck, build and `npm test` (22 tests) on integer ids | PASSED | D-13 |
| Actual application run on a scratch database (AgentMock, no paid inference) | PASSED for the journeys listed in D-14 | D-14 |
| `go vet ./...` and `go test -race ./...` in `app` | FAILED: `app/tests/` is still written against removed packages | D-16 |
| Native acceptance | UNVERIFIED (no paid inference authorized) | |
| Remote CI of the final implementation | UNVERIFIED (nothing is pushed) | |

## Baseline evidence

- `go build ./...` at `7712fab3`: passed (about 11 s).
- `go test ./...` at `7712fab3`: the captured tail (last 60 lines) shows 31 `ok` packages and no `FAIL` line. The earlier part of the output was not captured, so this is **not** a complete baseline pass record; rerun before claiming one.
- Baseline schema at migration 056 was dumped through the real migration runner: 22 business tables plus `schema_migrations`, still on `uid`, text ids in the execution tables, `MAIL`/`DIRECTOR` message types, REAL USD cost and raw usage.

## Work order and resume point

The schema change is a big bang: the Owner allows discarding old rows, and every table is linked by foreign keys, so the modules cannot be rebuilt one at a time. The code is converted module by module in this order, each module's tests green before the next starts. Until the last module is done the tree is **intentionally red at runtime** for packages not yet converted (their tests run against the new schema). Do not commit this tree before every module is converted.

1. Schema: migration 057 and its tests. **DONE.**
2. Project, Team, Knowledge, Configuration, Work, Collaboration, Execution, Delivery: stores, services, handlers, `cmd` and contracts. **DONE** (build and vet).
3. Observability: SQLite `usage` and the DuckDB rewrite to 7 tables. **DONE**.
4. Wails bindings, frontend on integer ids, removal of the old `model` and `api` packages. **DONE**.
5. Real-application sweep with AgentMock. **DONE** (D-14, D-15).
6. Integration tests under `app/tests/`. **IN PROGRESS** (D-16).
7. Final validation and consolidated report. NOT STARTED.

## Decisions

### D-01 Contracts live in `app/api/<module>` (deviation from the baseline text)

- **Original Owner decision:** the baseline says `<module>/api` keeps public contracts. The autonomous brief of 2026-12-13 says all frontend-backend contracts live in `app/api`.
- **Implemented:** `app/api/<module>/` with the Go package name equal to the module name, because Wails derives the TypeScript namespace from the Go package name. The newer brief wins over the baseline text.
- **Alternatives:** keep `service/<module>/api`.
- **Status:** autonomous, deviation from baseline text, consistent with the brief.
- **Recommendation:** KEEP.

### D-02 DuckDB: `span_outcomes` and `trace_outcomes` can fold into `spans` and `traces` (7 tables)

- **Original Owner decision:** keep both outcome tables unless a spike on a disposable DuckDB file proves the fold; if it fails keep 9 tables.
- **Spike (DuckDB v0.20001.0 through `duckdb-go/v2`, temporary files only, throwaway test package removed afterwards):**
  - Schema variants: foreign keys kept, and foreign keys dropped.
  - Verified in both: insert a `RUNNING` trace; insert root and child spans, a span event and a usage row that reference them; update `status`, `ended_at`, `duration_ms` and `attributes` of a parent span and of the trace while children reference them; the same updates inside the transaction that inserted the children; a second child insert after the parent update; an idempotent replay of an outcome (`WHERE status = <same>`); crash reconciliation (`UPDATE ... SET status = 'UNAVAILABLE' / 'INTERRUPTED' WHERE status = 'RUNNING'`) over 20,000 referenced spans; an orphan query (`LEFT JOIN ... WHERE parent IS NULL`) returned 0 orphans and 0 open spans after reconciliation.
  - Boundary: an `UPDATE` of an indexed or unique column (`spans.started_at`, `traces.trace_id`) on a row that other rows reference fails with a foreign-key constraint error. Outcome updates only touch non-indexed columns, so the boundary does not matter, provided no index is ever added on `status`, `ended_at`, `duration_ms` or `attributes`.
- **Consequence:** foreign keys do not have to be dropped. Keep them; keep `PRIMARY KEY` and `UNIQUE`; document the rule "never index an outcome column" in the DuckDB schema notes and add a regression test when the schema is rewritten.
- **Status:** Owner-approved procedure, spike result PASSED; the DuckDB rewrite is still to be implemented.
- **Evidence:** spike source kept outside the repository (session scratchpad), results above come from `go test -v` output of that run.
- **Recommendation:** KEEP (go to 7 tables).

### D-03 One migration, 057, rebuilds all 22 business tables and discards their rows

- **Original Owner decision:** pre-release; rebuild to the target shape and discard old rows instead of translating them; never run against the Owner's real database or a copy holding real repository paths; keep the existing safety sequence (integrity and foreign-key check, verified backup, one transaction).
- **Implemented:** `app/db/migrations/057_target_models.sql` counts the rows of each old table into the upgrade report (`discarded_<table>`), drops the 22 tables children first, and creates the 22 target tables from the approved `app/internal/models` structs: one `INTEGER` id per table, no `uid`, `DATETIME` times, typed `metadata` documents with `json_valid` checks, `CHECK` constraints for every approved enum, the partial unique indexes of the baseline, composite foreign keys for `messages.attempt_id` and `messages.turn_id`, and triggers for the two rules that read another table (a message matches its conversation; a conversation's issue or agent exists and is kept).
- **Why one migration:** the rows are discarded anyway and every table is linked by foreign keys, so a per-module rebuild cannot keep any old child row valid.
- **Autonomous details inside it** (not stated by the Owner; each is the narrowest reading of the baseline):
  - `projects.key` and `repositories.local_path` are `NOT NULL` and non-empty (the baseline makes them the identities).
  - Message idempotency is unique per `(conversation_id, sender, key)`; the former scope was the generation and sender, and the generation no longer exists.
  - `HANDOFF` and `REVIEW` messages require a key and a checksum; a `HANDOFF` or `REVIEW` may only sit in an `ISSUE` conversation; a message with an `execution_id` belongs to the issue conversation of that execution's issue (trigger).
  - `usage` has `(cost_kind = 'UNKNOWN') = (cost_micro_usd IS NULL)`, so an unknown cost can never be stored as zero and an estimate can never be stored without a number.
  - `execution_participants` is unique per `(execution_id, username)` and per `(execution_id, duty)`.
  - `issue_comments` and `issue_activities` are ordered by `id`; the former per-issue `seq` columns are gone because the approved models have none.
- **Alternatives:** per-module migrations (rejected, see above); translating old rows (rejected by the baseline).
- **Validation evidence (executed):** `go test ./tests/store -run 'TargetSchema|RoundTrips|StartFresh'` passes. It opens a fresh database through the real runner, round-trips a populated row of every one of the 22 models through the generated go-queryset and compares the JSON of the original and the stored row (so typed JSON documents and `time.Time` with sub-second precision are covered), runs `foreign_key_check` and `integrity_check`, and checks 40 statements the schema must reject, each for the intended reason, plus the Start Fresh sequence (cancel the old execution, then the new one is accepted).
- **Not yet validated:** an upgrade of a database that holds rows at version 056 (the discard path and the upgrade report), interruption and restart during the upgrade, and every service on the new schema.
- **Risk:** an Owner database upgraded to 057 loses its business rows by design; the verified backup next to it is the only copy. The Owner must know this before running the application on a real database.
- **Recommendation:** KEEP, after the Owner confirms the discard.

### D-04 The generated `Update` and `Updater` cannot write `serializer:json` columns (finding)

- **Owner baseline:** use go-queryset for CRUD; "check driver compatibility, typed JSON serialization".
- **Finding (executed):** `models.Project.Update(db, fields...)` and the `...Updater` build a `map[string]interface{}` and call GORM `Updates(map)`. GORM does not run the JSON serializer for map values, so the driver receives the typed `ProjectMetadata` struct and fails with `unsupported type models.ProjectMetadata, a struct`. Reproduced by `TestProjectsShareRepositoriesAndKeepTheirTypedMetadata` before the fix.
- **Implemented:** `Create`, every filter, `One`, `All`, `Count` and `Delete` of the query sets are used as the baseline asks. A write that touches a typed JSON column uses GORM's struct form, `db.Model(&row).Select(columns).Updates(&row)`, which serializes through the model's `serializer:json` tag. The same applies to every `Metadata` column in the other modules. Updates of plain columns (`Status`, `Version`, timestamps) may still use the generated `Update` or `Updater`.
- **Alternatives:** add a `driver.Valuer` to every metadata type (rejected: 20 types, and it re-implements what the tag already does); raw SQL (rejected: loses the typed model).
- **Validation evidence:** `go test ./internal/store/sqlite -run 'TestProjects|TestProjectKey|TestRefusedProject'` passes: the metadata (profile, tools, sources, typed environments) survives create, update and re-read.
- **Recommendation:** KEEP. RECONSIDER the generator only if the Owner wants `Update` fixed upstream.

### D-05 Project service shape, default repository and logging

- **Owner baseline / brief:** no `DefaultRepositoryID`; each service has an interface, an unexported implementation and a constructor in `service.go`; a method that is one store call is not a service method (the handler calls the store); services log the errors they produce with `logger := ...WithName("Type.Method")`.
- **Implemented:** `project.Service` is an interface with `Save` only, because `Save` validates (name, key `^[A-Z][A-Z0-9]{0,7}$`, at most 16 checkouts, a new checkout must be a Git work tree, linked checkouts are not resolved again) and maps store errors to public codes. Listing and reading are single store calls (`Store.Projects`, `Store.Project`) and the handler reads them from the store directly. The contract is `app/api/project.Project`, which embeds the canonical `models.Project` and adds its `[]models.Repository`; there is no second project struct. Repositories are registered by normalized `LocalPath` and shared between projects.
- **Logging:** the repository has no `log.WithTracingContextValues`; it uses `logr`. The service defines `logger := s.log.WithName("Project.Save")` once at the top and calls `logger.Error(err, "Store.X")` at the call site. `store.TranslateAs` (a helper that logs and maps) is not used by the converted modules.
- **Consequence:** features that used the default repository (MCP discovery for the selected project) use the first linked repository (lowest link id) instead. To be applied when the handler is converted.
- **Validation evidence:** `go test ./internal/service/project` (real SQLite, real `git init` directories): create, update, de-duplicated paths, validation refusals, non-Git refusal, linked checkout kept after its directory disappears, missing and conflicting project.
- **Recommendation:** KEEP.

### D-06 Work, Team, Settings and Knowledge shapes (autonomous)

- **Work:** `Service` has `Save` (create when `ID == 0`, otherwise update behind `Executions.WhileEditable`) and `CompleteManually`; reads (`Issue`, `Issues`) are single store calls and go straight from the handler to the store. Issue keys are `<PROJECT KEY>-<n>` (was `%s%02d`), assigned inside the creating transaction. The status transition table, the Done to Todo guard and the version check stay in the store, as before. `COMPLETED_MANUALLY` and `STATUS_CHANGED` activities carry `Override` and `Reason` in typed metadata (the old `summary` text and `seq` column are gone). Comments replay by `(issue_id, key)`; a changed body is stale.
- **Team:** `Service` has `SaveAgent`, `SetAgentStatus`, `DeleteAgent`, `SaveRole`, `SaveRoleSkillExclusions`; `Agents`, `AgentActivity`, `Roles` are store reads. Imported roles are editable (the old read-only error is removed); a later sync overwrites them; a name that collides with a custom role is reported in `RoleSyncResult.Conflicts`; a definition that disappeared from the source deletes an unused role and deactivates a used one (`Deactivated`). Effort rules moved to `models` (`ValidateEffort`), so `external/agent` now depends on `models`.
- **Settings:** the singleton row is read and written through `UpdateSettings(change)` in one transaction; a missing row reads as the defaults (`models.DefaultDesktopSettings`); `currency` is forced to USD on read.
- **Knowledge:** `SaveKnowledge`/`DeleteKnowledge` by `(status, name)`; saving the knowledge source and syncing roles is one transaction.
- **Evidence (executed):** `go test ./internal/store/sqlite` for the converted modules and `go test ./internal/service/work` pass. The historical `upgradeFrom` tests are pinned to migration 56 (`lastLegacyVersion`), because 057 discards their rows; `TestUpgradeRemovesPreExecutionHistoryAndReportsIt` now also proves that the 057 discard is counted in the upgrade report (`discarded_*`) and that the verified backup is restorable, from a database seeded at version 43.
- **Recommendation:** KEEP.

### D-07 Execution, Collaboration, Usage and Delivery store shapes (autonomous)

- **Execution:** `StartExecution(execution, attempt, cancelActive)` is one transaction. An active execution (phase not ACCEPTED or CANCELLED) with `cancelActive=false` is `ErrStale`; with `true` it interrupts running turns, closes sessions, cancels attempts and sets the old execution CANCELLED (Start Fresh). `SaveExecution` is a version CAS that upserts the attempt by `(execution_id, number)`, derives the attempt and issue statuses (`settledStatuses`) and moves the issue lifecycle as the RUNTIME actor. Sessions are created only at native launch (`CreateSession`), `StartTurn` refuses a closed session, a terminal execution or an attempt that is not in progress.
- **Messages:** `SaveMessage` replays by `(conversation_id, sender, key)`; a different checksum is `ErrStale`. `SetMessageDeliveries` merges by recipient and bumps `Message.UpdatedAt`. Conversations are looked up by `(type, ref_id, project_id)`.
- **Usage:** `SaveUsage` keeps the first report of a turn and harness. Budget reads (`ExecutionSpend`, `SessionUsage`) use SQLite only.
- **Delivery:** the operation ledger lives in `DeliveryRepository.Metadata.Operations` (`StartOperation` keeps the first intent, `FinishOperation` is idempotent); `DeliveryRepository.Version` is the retry token. The delivery status is derived from its repositories (`deriveDelivery`); a COMPLETED delivery moves an InReview issue to Done in the same transaction. `SaveExecution` to ACCEPTED activates the delivery: KEEP_ISOLATED, or no repositories, completes at acceptance, otherwise it becomes PENDING and the issue stays InReview. The five repository statuses replace the old preparing/committing/pushing states; the step is read from the ledger.
- **Evidence (executed):** `go test -count=1 ./internal/store/sqlite` passes with all store files compiled (no `pr207_pending` file is left in `app`). Per the Owner's instruction, new work now favours production code and integration tests over unit tests.
- **Recommendation:** KEEP.

### D-08 Runtime (turn lifecycle) and shared store package (autonomous)

- **Module contracts:** `app/internal/service/execution/models` holds the inter-service contracts of the Execution module (`TurnRequest`, `BeginTurnInput`, `TurnLease`, `TurnReport`, `TurnOutcome`, `SessionLaunch`, `ContextSource`, `ContextPreview`, `Knowledge`, `PreflightError`, `LaunchPreview`). `app/api/execution` keeps only what crosses the handler boundary (`Principal`, `Turn`).
- **Runtime service:** `Service` has `BeginTurn`, `FinishTurn`, `RecordNativeSession`, `ResumesSession`, `RecordLostTurnUsage`, `RecoverInterrupted`, `Authenticate`. The old objective API (`CreateObjective`, `GetObjective`, settle and accept) is gone: an objective is the Execution itself, participants are written by Prepare (`SaveParticipants`), settlement is a phase transition (`SaveExecution`). Frozen instructions are read from `ExecutionParticipant.Metadata.ContextText`; a session is stale when its binary, workdir, native id or the latest turn's launch profile changed.
- **Turn finish:** `Store.FinishTurn` merges the outcome into the turn metadata with `json_patch`, so the launch recorded at `StartTurn` is kept. `FinishTurn` no longer writes usage in the same transaction as the turn: usage is recorded after the turn through the injected `Usage` dependency, and `SaveUsage` is idempotent (a retry after a crash fills the gap; a missing report is counted as `TurnsWithoutUsage`).
- **Shared store package:** `internal/store` now holds only the sentinel errors (`errors.go`) and the `EventWriter` (typed to `models.ExecutionEvent`). The old `Tx`, `TxStore`, `Executions`, `Deliveries`, `Messages`, `Turns` interfaces and `Translate` were removed; each service declares the `Store` interface it needs.
- **Known gaps:** `runner_test.go` and `context_builder_test.go` of the runtime were removed with the old types and still have to be rewritten against the new contracts (integration coverage is planned first, as the Owner asked). `KnowledgeContextRequest.AgentID` is still a string (the integer id is formatted at the edge).
- **Evidence (executed):** `go build` and `go vet ./internal/service/execution/runtime`, `go test ./internal/service/execution/runtime/environment`, `go test ./internal/store`.
- **Recommendation:** KEEP.

### D-09 Observability on the 7-table DuckDB projection (autonomous)

- **Implemented:** `db/migrations/duckdb/001_telemetry.sql` replaces the six earlier DuckDB migrations; `span_outcomes` and `trace_outcomes` are folded into `spans` and `traces` (D-02). Tracing is driven by `Attempt` over `models` identifiers; `trace.Turn`, `Agent`, `KnowledgeAccess` and `Delivery` are removed, and agent, role, harness, ordinal and turn key are AGENT span attributes.
- **Behaviour change:** turn ordinals are numbered per trace. A DuckDB file written by an earlier build does not match the new migration set; `duckdb.OpenMigrated` renames it aside and never deletes it. The tracer UI derives agents and turns from the AGENT spans (D-14).
- **Evidence (executed):** targeted `go test` of the observability, tracing, tracer and DuckDB store packages passed when they were converted. Rerun as part of the final validation.
- **Recommendation:** KEEP.

### D-10 Workflow on canonical models (autonomous)

- **Shape:** `workflow.Service` is an interface; an issue has many executions (Start Fresh cancels the old one), and an execution has attempts. `SaveExecution` (version CAS) is the only checkpoint; the checkpoint document, quarantine of unreadable checkpoints, the heartbeat and the objective API are removed.
- **Derived, not stored:** runs come from turns, commands from execution events (the test flag is computed on read), delivery assessment is computed when the execution is read, pending Director comments are human messages with an undelivered delivery, and the turn purpose is derived from trigger and duty.
- **Removed activity log:** entries the Director needs (execution summary, escalation, model or effort mismatch, partial command telemetry, withdrawn review, discarded verdict) are SYSTEM messages to `human` through `Collaboration.PostNotice`, idempotent by key. A preflight or model-rejection report is kept in `Metadata.Detail`. Lifecycle entries are dropped.
- **Recovery:** on start, non-accepted executions with interrupted turns recover lost usage (Claude transcript, Codex rollout) and missing Codex commands (event kind `command.recovered`). PREPARING, RUNNING and STOPPING become INTERRUPTED and lose their approval; ACCEPTING returns to IN_REVIEW, because ACCEPTED is committed atomically.
- **Behaviour changes to check:** effective model, effort and command-telemetry fields are no longer on a run (trace events keep them); a replayed comment reports the disposition stored in its receipt; a retry no longer compares agent languages, assigned documents or knowledge root, which participant rows do not hold.
- **Gaps:** the soft budget-limit warning is recorded as a trace event only, not yet as a notice. The old workflow unit tests other than `errors_test.go` and `guard_test.go` were removed with the old types; integration coverage is still to be written.
- **Evidence (executed):** `go build`, `go vet` and `go test -count=1` of `internal/service/execution/workflow`; `go test -count=1 ./internal/store/sqlite`. The workflow package has not been exercised end to end.
- **Recommendation:** KEEP the shape; RECONSIDER the retry comparison.

### D-11 Delivery engine on canonical models (autonomous)

- **Shape:** `delivery.Service` is an interface; the workflow hands it `execution/models.DeliveryHandoff` (the hand-off type moved there so that delivery does not import the workflow package). Repository statuses are the five stored ones; the step inside RUNNING is read from the operation ledger. The retry token is `DeliveryRepository.Version` (the separate recovery revision is gone). `Hold` (for quarantined records) is removed with quarantine. `Store.AttemptDelivery` is added for `Resume`.
- **Contracts:** `api/delivery.View` and `RepositoryState` compute commit, patch path, pull request and retry permission from the ledger. `accepted_at` is no longer a field; it is the ACCEPTED event.
- **Coverage gap:** the old `actions_test.go`, `engine_test.go` and `service_test.go` were written against the removed types and were deleted; no delivery test exists on the new code. Integration coverage for the engine (export, local commit, push and draft PR with a fake provider, retry, crash between operations) is **required** before this can be called verified.
- **Evidence (executed):** `go build` and `go vet` of `internal/service/delivery`. The engine has not been exercised.
- **Recommendation:** KEEP the shape; CORRECT the coverage.

### D-12 Chat on conversations, messages and usage (autonomous)

- **Shape:** `chat.Service` is an interface; chat messages are `models.Message` in AGENT or HARNESS conversations, and the chat-only role and block types and the `chat/api` and `chat/model` packages are removed. Contracts are `api/collaboration.Chat*`. The session cost of a reused session is the difference from the previous cumulative cost in `usage.metadata` (`Store.LastSessionCost`), in micro-USD.
- **Behaviour changes to check:** `LatestSession` (approved model) keeps only session id, scope and context size and use, so the slash-command list and the last ACP usage of a session are no longer restored after a restart; they arrive again with the next reply. The recap reads full stored messages (up to 500) instead of truncated bodies. A message time is `created_at`.
- **Frontend impact (NOT YET DONE):** integer ids, snake_case result fields, `sender_type`/`content`/`metadata.blocks` in place of `role`/`body`/`blocks`, upper-case block kind and status.
- **Evidence (executed):** `go test -count=1 ./internal/service/collaboration/chat ./internal/store/sqlite` (existing tests adapted to the new types, no new tests).
- **Recommendation:** KEEP; RECONSIDER whether the command list should be persisted.

### D-13 Boundary changes: handlers, `cmd`, MCP, bindings and frontend (autonomous)

- **MCP:** `get_objective` is served by the runtime (`Objective`). Message and review receipts identify a message by integer `id` (no `seq`); `read_messages.after` is a message id.
- **UI changes a user can see:** the default-repository selector is removed (the baseline has no default repository); project keys are generated unique in the UI; knowledge sync and team save are per record; the Working view no longer shows transport, command telemetry, effective model or request counts (the Tracer keeps request and model events); the session row of `/context` is derived from the turns.
- **Frontend strategy:** new snake_case, integer-id contracts are converted to the existing view shapes in `frontend/src/services/views.ts`; bindings were regenerated with `wails generate module`.
- **Settings:** `SelectProject(0)` clears the selected project.
- **Layering:** `tools/dependencies.go` has a `contracts` layer (`service/<module>/models`) and treats `app/api/` as local.
- **Wails generator limit:** a type reachable only through an embedded struct gets no TypeScript class, so `project.Project.createFrom` threw at save; the frontend sends a plain object.
- **Recommendation:** KEEP; RECONSIDER whether the removed Working-view rows are wanted back (they need persisted turn fields the approved models do not have).

### D-14 Real-application run and the defects it found (all fixed)

- **Method:** `wails dev -tags agentmock` on a scratch `AE_DATA_DIR` and a throwaway Git repository; no paid inference, no owner data.
- **Journeys that passed:** roles and agents (create, edit, deactivate, activate, delete, refused delete); project create, repository link and every settings tab; knowledge import, draft save, global document edit and delete; issue create; execution start, handoff, review, stop, retry, start fresh, startup recovery, change request, hard-budget refusal; accept with local commits and accept manually; manual completion and reopen; Director comment; agent chat with history; harness path save and clear; budget save; "All projects"; Tracer and its tabs.
- **Defects fixed:**
  1. An issue execution could not find its conversation (`ISSUE` conversations have no project).
  2. Self-deadlock: `ExecutionChanged` locked the workflow mutex while a caller held it; publication is asynchronous again.
  3. The Tracer page crashed because agents and turns are no longer attempt fields.
  4. GORM automatic timestamps were written in local time while explicit writes were UTC; text comparison of the two misorders rows.
  5. A retry in the same process wrote into the previous attempt's trace.
  6. The refactor had dropped the configuration snapshot, the budget-policy event and the per-agent context spans.
- **Regression tests for these six:** not written yet (D-16).
- **Recommendation:** KEEP.

### D-15 Observed, not changed (unresolved)

- A manually completed issue whose execution is still in review cannot be reopened until the execution is accepted or stopped, yet "Reopen issue" is shown. The baseline has the same rule. Changing it changes business behaviour: Owner decision needed.
- Delivery event times are shown as raw ISO strings (frontend code unchanged by this work).
- "Paste JSON" knowledge import writes into the user cache directory, not under `AE_DATA_DIR` (unchanged behaviour).
- Global documents can be edited and deleted in the UI but there is no control to create one.
- Skill discovery reported none during the mock run; not investigated.
- **Recommendation:** RECONSIDER the first item; the rest are candidates for a later change.

### D-16 Integration tests (ported; verified)

- **Conversion:** `app/tests/helpers/{coretest,turntest,uimock,execfixture,scenario}` and the packages under `app/tests/` now use the canonical models, int64 ids, micro-USD and `Version`. Codex ported the team, store, observability, chat, acceptance and knowledge packages at the Owner's request; I ported `core`, `execution` and `recovery` and the fixture.
- **Restored behaviour found by the ports** (the refactor had dropped it; fixed in production code, not in the tests):
  1. Owner-visible notes: budget decision, tool preflight and checkout warnings, kept worktrees, and the preflight failure report (also for an unavailable model).
  2. Startup settlement recovery for `ACCEPTED` executions (`reconcileSettlement`) and the rule that a reopened fresh start requires `!SettlementPending`.
  3. A retry now applies a changed model to a prepared execution and rejects a changed username, role, knowledge root, languages or assigned groups; a fresh start carries the escalated attempt numbers.
  4. A repeated start with the same key replays the attempt, and conflicts when the key belongs to another issue or another intent (`Store.AttemptByKey`).
  5. Only active agents can be assigned to a start.
  6. The execution summary counts earlier attempts across the issue, and Director messages not yet delivered in an earlier execution are carried into a fresh start (with the "Carried over" note in the prompt) instead of being posted again.
  7. Not-found and unauthenticated collaboration error codes.
- **Removed with their concepts (no test rewritten):** heartbeat progress, execution quarantine (checkpoint documents no longer exist, execution state is typed columns), non-atomic settlement, per-turn context metrics and knowledge-read counts (now DuckDB trace attributes), the "Recovered interrupted execution" activity line.
- **Changed expectations:** a replayed comment reports its delivery state (`queued`), not the original disposition; activity entries are system messages in the issue conversation, so conversation counts include summaries; `pkg/harness.ValidateEffort` is generic over the harness string so `pkg` does not import `models` (layering rule); the effort file itself is the Owner's.
- **Not yet covered:** startup failures of the old checkpoint queries (the queries no longer exist); regression tests dedicated to the six D-14 defects beyond what the execution tests already exercise.
- **Fixed after the first push:** a data race between `snapshot` (reads the members) and the worker (`preflightMember`/`prepare` writes `searchPath`, `model`): `agentRef` now takes a pointer and reads only the fields it reports. Also: delivery state on the accepted view, project-first delivery lookup (unknown project is not found), the `mockisolation` chat port, the recovery crash threshold, and removal of dead store helpers.
- **Executed (this checkout, uncommitted fixes included):** `gofmt` and `go vet` (default, `agentmock`, `nativeacceptance`) clean; `go test -race -count=1 ./...` passes for every package; the three that exceeded the default 10 min timeout under parallel load (`internal/store/sqlite`, `tests/execution`) were re-run with `-timeout 30m` and pass, `tests/acceptance` passes after the race fix; frontend `typecheck`, `build`, 22 tests pass.
- **Native, authenticated, light (2 rounds, one tiny shell fixture, `AE_M1_LIVE=1`, authorized by the Owner for this session):** Claude implements and Codex reviews (88 s), Codex implements and Claude reviews (47 s). Both reached `IN_REVIEW` with two `SUCCEEDED` turns, one usage row each, the fixture changed as asked with `HEAD` unchanged, no leftover native processes. The stale `nativeacceptance` test was ported to the current models (database file `collaboration.sqlite`). This does not cover Benchmark V1.1, resume across restart, or review rejection with real agents: UNVERIFIED.
- **Recommendation:** CORRECT.

## QA and release qualification

An independent QA pass over the committed revision `035bff08199a` is in [qa-pr207/](qa/README.md): test strategy, inventory, traceability, stress report, native acceptance, defect register (three races and one provider-limit defect fixed), value assessment, database assessment, packaging and the release verdicts.
