# Handoff: finish M1 and native product acceptance (for Codex / ChatGPT)

- **Written by:** Claude Code (Sonnet 5.5), 2026-12-02, for an engineer or agent continuing the work.
- **Branch / PR:** `feat/v2-m1-runtime-hardening`, PR #82 (draft), tracking issue #78. **Do not merge. Do not close #78.**
- **Head at handoff:** `08a273e` (pushed). CI on this exact SHA was **not checked**; check it first.
- **Language:** code, comments, tests and repository docs in English; reports to the owner in Vietnamese.
- **Read first:** `AGENTS.md`, `docs/v2/PROGRESS.md`, `docs/v2/m1-runtime-hardening.md`, `docs/v2/m1-acceptance-runbook.md`, `app/ARCHITECTURE.md`. Standards: `anvh2/engineering-knowledge` `main` (4a278a7 or later; the owner's local checkout of it is stale, clone `main` into a scratch directory instead).

## 1. What the owner asked for, in one paragraph

Prove that Agentic Engineering runs a real engineering team: the Director (you, through the UI) assigns an issue, and native Claude Code and Codex agents implement, test, review, revise and hand over code on their own, across two repositories, with every step visible in the app. The proof must live **in the owner's running application and database**, not in a scratch copy: after you finish, the owner opens their app and sees the acceptance project, issues, collaboration, evidence, usage and repositories. Paid native inference is **authorized**; use reasonable-cost models, never loop, fix application defects first and verify with agentmock before retrying native. Do not claim `OWNER_ACCEPTED`; do not redesign the UI; do not start M2.

## 2. Safety rules that were given and must keep holding

1. Only stop or kill processes **you started** (verify by start time and command; an earlier mistake killed the owner's `wails dev`).
2. The owner's app is `wails dev` run **from the canonical checkout** (`app/`). It watches `cmd`, `config`, `db`, `internal` and rebuilds and **restarts on every edit there**. Develop in a git worktree under `.worktrees/` (see section 9) and land changes only with the owner's confirmation. The last merge was explicitly requested by the owner.
3. Never delete shared caches, user data or dev artifacts. Check disk before building (`df -h /System/Volumes/Data`); it was at 99% earlier.
4. Do not reset or hand-edit the owner's SQLite. Do not insert acceptance results into it. Operate through the UI or the existing Wails bindings and say which steps were not UI-verified.
5. Destructive reliability tests (SIGKILL, fault injection) run in an **isolated app instance you start** (`app/tests/ui/run.sh` style), never on the owner's app or database.
6. Do not change sandbox permissions or global environment (D1 stays as is). Installing the ACP adapters globally needs the owner's separate confirmation (section 7, N08).
7. Native acceptance data must not be cleaned up afterwards: keep failed executions, worktrees, repositories, evidence.

## 3. The owner's live application (facts, verified 2026-12-02)

| Item | Value |
| --- | --- |
| Process | `wails dev` (parent) + `build/bin/Agentic Engineering.app/.../AgenticEngineering`, started from the canonical checkout; dev server `http://localhost:34115` (Wails browser bridge to the **same** backend) |
| Data directory | `~/Library/Application Support/agentic-engineering/v2` (SQLite `collaboration.sqlite`, `evidence/`, `runtime.lock`) |
| Schema | **26** after the last merge. Every migration made an automatic backup `collaboration.sqlite.v<N>-<random>.bak` (v21, v23, v24, v25 exist) |
| My backups (outside Git, mode 0600) | `~/.ae-acceptance/2026-12-02/db-backups/before-native-acceptance.sqlite` (schema 25, before any inference) and `after-n01-before-merge.sqlite` (schema 25, with N01 rows) |
| Knowledge source | GitHub clone of `anvh2/engineering-knowledge` `main`, cache `~/Library/Caches/agentic-engineering/knowledge/<hash>`, revision 4a278a7, 44 entries |
| Harnesses | Claude Code 2.1.59, Codex 0.161.0, both signed in, both "Connected" in the UI. Codex catalog: `gpt-5.6-luna/-sol/-terra`, `gpt-6-astra/-luna/-sol`, `gpt-6.1-sol/-terra`. Codex config default is `gpt-6-astra` (expensive; do not use "Default" for Codex agents) |
| ACP adapters | **Not installed** (`claude-agent-acp`, `codex-acp`); needed only for N08 chat |
| Existing owner data (do not touch) | agents `alex` (Lead), `andrew` (Developer), `matthew` (Reviewer); project `p1` "Agentic Engineering"; issues AEP-01..AEP-04; 4 imported roles |
| **Selected project preference** | The owner's original value was `p1`. It is currently the M1 acceptance project. **Restore it to `p1` through the UI at the very end** and tell the owner |

## 4. What exists in the owner's app now (created through the UI)

- Project **"Agentic Engineering — M1 Acceptance"** (id `ba47a1a3-c271-480e-9ecc-61b28c2497e9`), profile filled (languages go, typescript), default repository backend.
- Repositories linked through *Project settings > Repositories > Add folder* (the macOS folder picker cannot be driven, so `HarnessConsole.BrowseRepository` was overridden in the page to return the path; every other step of the UI handler ran). Paths: `/Users/anvh/ae-m1-acceptance/m1-acceptance-backend` (Go module `example.com/m1-acceptance-backend`, `go test ./...`) and `/Users/anvh/ae-m1-acceptance/m1-acceptance-frontend` (TypeScript, `npm test` = `node --experimental-strip-types --test src/*.test.ts`, `npm run build` = `tsc --noEmit`, `node_modules` installed). Baselines are committed (`1ba9c86`, `3f6ccb3`); each has an `AGENTS.md`.
- Four agents, created through *Team > Agents > + New agent* (forms), then configured through the Properties panel checkboxes (languages go + typescript; knowledge groups `quality` and `architecture` for Developers, `quality` for Reviewers):

| Username | Role | Harness | Model |
| --- | --- | --- | --- |
| `m1-claude-dev` | Developer | Claude | `sonnet` |
| `m1-claude-rev` | Reviewer | Claude | `sonnet` |
| `m1-codex-dev` | Developer | Codex | `gpt-6.1-sol` |
| `m1-codex-rev` | Reviewer | Codex | `gpt-6-sol` |

- Issue **AEP-05 "M1-AT-01 — Implement end-to-end service health monitoring"** (issue id `a89d92c2-5070-473c-b4c8-798f94bbc684`, execution uid `1ac07138-7ea6-47ad-80d5-6b4ccad7b8bc`), Developer `m1-claude-dev`, Reviewer `m1-codex-rev`, isolated worktrees, seven criteria AC-01..AC-07. Its execution is **FAILED** (see section 5). Its worktrees are under each repository's `.worktrees/ae-aep-05-*`.

## 5. Native result so far: N01 (first real run) and the defect it exposed

Timeline (UTC, from the UI run log, evidence in `~/.ae-acceptance/2026-12-02/n01-failed-run/`):

1. 13:49:44 Director dragged the card to In Progress (UI).
2. 13:49:47 to 13:52:00 Claude Developer implemented both repositories (run 1, session resumable).
3. 13:52:02 to 13:54:14 Codex Reviewer reviewed independently, ran tests, read `knowledge/standards/code-review` and `testing` files, and sent **CHANGES_REQUESTED**: the frontend `health.ts` was never wired into `app.ts` (AC-02/03 unmet) and any 2xx response was treated as healthy. This is a genuine autonomous review finding on real code.
4. 13:54:16 to 13:56:05 Developer **resumed the same session**, read the findings over MCP and revised.
5. 13:56:07 to 13:57:31 Reviewer re-reviewed the new snapshot and sent **APPROVED**.
6. 13:57:32 the runtime marked the execution **FAILED: "the review did not establish every acceptance criterion"**.

Cause (confirmed from the persisted verification JSON): the approving review set AC-04 and AC-05 to `UNVERIFIED`. The Reviewer put several commands separated by `;` into one `command` field, and `verifyCriteria` (`app/internal/service/issues/verification.go`) accepts only **one** command per criterion that was observed to succeed **in the same turn**. The runtime gate was right to refuse, but failing the issue at once gave the Reviewer no chance to fix its own record. Two environment frictions also showed: Codex's sandbox denied the default Go cache (both agents set a `GOCACHE`), and `node` was not on Codex's login-shell `PATH` (`npm test` failed until `PATH=/opt/homebrew/bin:$PATH`).

Fix (merged in `08a273e`, running in the owner's app now): an approval that leaves criteria unestablished is sent back **once** to the same reviewer session with a prompt naming each unestablished criterion and why (`purposeVerify` = "complete verification", `verificationFollowUpPrompt` in `workflow.go`); a second incomplete approval still fails. Tests: `TestApprovalWithUnestablishedCriteriaIsSentBackOnce` and an updated `TestIncompleteHandoffAndReviewGates` in `app/tests/execution/lifecycle_test.go`. **Not yet verified natively**: retry N01 from the UI (Retry) or create a fresh issue; the failed execution must stay as evidence either way.

Usage of the N01 run (provider-reported, from `usage_records`): run 1 Claude sonnet-4-6 cache read 900,786, output 9,065, estimate $0.9465 (plus haiku $0.0034); Codex review input 32,338 (+674,304 cached), output 2,892, no cost reported; run 3 (revise) Claude cache read 692,750, output 7,029, $0.8466; Codex re-review input 10,623 (+668,672 cached), output 2,209. Total estimate $1.80 for four turns. **M1-19 observation:** a Claude resume re-reads about 0.7 to 0.9 M cache tokens, so resume is not cheap; measure it deliberately in N06.

## 6. Code state and what remains

### Done on the branch (all with tests; full `go test -race ./...`, `-tags integration`, vet with four tags, frontend typecheck and build passed on `08a273e`)

- A01 roles from the manifest into SQLite; DB-05, DB-14, DB-21; GO-15 and SEC-09; runner-level redaction; bootstrap budget deferral (earlier commits).
- **DB-19 and DB-20** (migration `026_enum_and_username_conventions.sql`): enums UPPER_SNAKE_CASE in the database, API and logic; `handle` becomes `username` (`participants.username`, `tasks.owner_username`, `messages.from_username/to_username`); `agent.Kind` is now `CLAUDE`/`CODEX`; migrator directive `-- migrate: foreign-keys-off` runs a table rebuild on one pinned connection with `PRAGMA foreign_key_check` before commit (`applyWithForeignKeysOff` in `internal/store/sqlite/storage.go`). Compatibility: core and MCP accept lower case input (`UPPER` normalization in `core/tasks.go`, `reviews.go`, `objectives.go`); `Participant` keeps a deprecated `handle` JSON alias next to `username`; agent prompts use the UPPER values. Validated on a copy of the owner's real database (4 turns, 2 reviews) and by `TestUpgradeFromVersion025...`; the live database upgraded itself to 26 with integrity and foreign key checks clean. `agents.harness` (`Claude`/`Codex` labels in the desktop tables) was **not** converted; list it as a residual deviation.
- **A03** Collaboration shows review evidence as a criteria table (`app/frontend/src/work/reviewMessage.ts`, `execution.tsx`); UI check added to `tests/ui/ui-e2e.mjs` (re-run it, it has not been run since the change).

### Not done (do these, in this order)

1. **Verify CI on `08a273e`** (`gh run list --branch feat/v2-m1-runtime-hardening`). Re-run `app/tests/ui/run.sh` (agentmock desktop UI, 46+ checks) because DB-19/20 and the UI labels changed; fix what breaks.
2. **Native scenarios on the owner's app** (section 7). This is the main deliverable.
3. **OBS-01 trace propagation.** Design that needs no schema change: `trace_id` = the execution UID without dashes (32 hex), `span_id` = a 16-hex hash of the turn ID. Put `TraceID`/`SpanID` on `agent.TurnSpec` and pass `AE_TRACE_ID` and `TRACEPARENT` to the native process (`claude.go:131` and `codex_run.go:25` build the env with `CleanEnv(map...)`); add the execution UID to `coordination.Principal` (extend the `FindTurnToken` query in `store/sqlite/coord_turns.go` with a join `execution_runs -> execution_attempts -> executions` and mirror it in `store/memory/turns.go`); log one structured line per MCP tool call in `handler/mcp/server.go` `tool()` with `trace_id`, `span_id`, `username`, `tool`, `ok`; add `trace_id`/`span_id`/`turn_id` values to the runner and issue-service loggers (six `WithValues("issue_id", ...)` sites in `service/issues`); expose `traceId` on the Execution view and show it in the Execution log. Test: an MCP-enabled `execfixture` run with a log sink asserting the same `trace_id` in the runner line, the MCP line and the stored run, and `spec.TraceID` equal to the DB-derived value.
4. **DB-15** (integer primary keys plus `uid`) for the coordination tables. Genuine architectural conflict: the text IDs (`trn_...`, `obj_...`) are public IDs embedded in tokens, evidence paths, run snapshots and the UI. Options: (a) rebuild all coordination tables with `id INTEGER PRIMARY KEY` and the old text as `uid`, rewriting every foreign key and the stores (large, risky, same FK-off mechanism as 026); (b) record an exception for the five coordination tables and keep DB-15 for all new tables (migrations 004 onward already follow it). Recommendation: (b) unless the owner insists; present both and continue other work. The owner said the conventions are approved; ask once, in the report, not mid-run.
5. **ARC-10** (two native event decoders: `internal/service/chat/stream.go` for legacy chat, and `internal/external/agent` for collaboration). Collect sanitized replay fixtures from real native evidence (`<data dir>/evidence/*.jsonl`, already redacted by the runner; re-check for secrets before committing) during N01 to N08, then consolidate only if both contracts are covered. If not enough evidence, say so.
6. **Automated E2E gaps (A02 of the assignment):** E2E-01 packaged app driven (not only started); E2E-02 knowledge download failure through the integration flow; E2E-03 agents created through UI forms in the isolated run (done natively against the owner's app, add to `tests/ui`); E2E-04 repository scope enforcement (an agent must not reach a repository outside the project); E2E-10 abrupt termination and recovery with an app instance you start (SIGKILL the app process you own, restart, assert Interrupted and no duplicate launch); E2E-14 remaining security and fault coverage.
7. **Final verification pass on the exact final HEAD** (list in section 8) and the final report.

## 7. Native scenarios still to run on the owner's app (N01 to N08)

Drive the UI with the scripts in `app/tests/ui/native/` (section 9). You are the Director only: never run `claude`/`codex` yourself to implement or review, never prompt agents step by step. If the workflow does not run itself, that is a product finding: record it, fix the runtime in a worktree, verify with agentmock, land with the owner's confirmation, retry natively, and keep the earlier failure evidence.

| ID | Issue (create through the New issue form) | Developer / Reviewer | Keep as |
| --- | --- | --- | --- |
| N01 | AEP-05 exists; **Retry it from the UI** to exercise the new follow-up, or create `M1-AT-01b` if Retry cannot resume. Expect IN_REVIEW | Claude Dev / Codex Reviewer | IN_REVIEW (owner accepts) |
| N02 | `M1-AT-02 — Implement service readiness monitoring` (same shape, different feature) | Codex Dev (`m1-codex-dev`) / Claude Reviewer (`m1-claude-rev`) | IN_REVIEW |
| N03 | `M1-AT-03 — Improve service reliability and error handling`. Prepare a **controlled defect or incomplete behavior in the repositories' baseline** (commit it as a new baseline on a branch the app uses, for example a half-implemented retry or a handler that ignores errors), so the Reviewer finds it from code and tests. Do not tell the Reviewer, do not hardcode a verdict, do not reject a correct change. N01 already showed a natural CHANGES_REQUESTED, which counts as evidence for autonomous revision but N03 must be deliberate. If no revision is observed, report PARTIAL | either | IN_REVIEW with the revision history |
| N04 | `M1-AT-04 — Native collaboration verification`, or fold into another issue. While it runs: watch Activity and Collaboration live (poll, do not wait for the end); post a Director comment with a mention (`@m1-claude-dev ...`) through the issue composer and confirm delivery and reply; confirm authenticated MCP calls and message persistence; **actual document reads** come from native tool events (for Codex the reviewer already ran `cat knowledge/standards/...`), not from the simulated Knowledge Graph | any | IN_REVIEW |
| N05 | `M1-AT-05 — Multi-repository code delivery`. You may Accept this one: check criteria, snapshot not stale, Accept (UI), issue DONE, delivery status per repository, apply the shown patch or cherry-pick to the checkouts, **re-run `go test ./...` and `npm test && npm run build` on the delivered code**, click Accept a second time (must be a no-op), restart check only after the owner confirms | any | **DONE** |
| N06 | `M1-AT-06 — Interrupted execution recovery`. Start the Developer, press **Stop** once partial edits exist, verify the process is gone and partial work and evidence remain, press **Retry**, verify same worktree, same native session when compatible (or the bounded checkpoint fallback), attempt history, measure the retry prompt size and the provider-reported tokens of the resume, then let it finish and review | any | IN_REVIEW with attempt history |
| N07 | `M1-AT-07 — Fresh execution and durable recovery`. Use **Start fresh** (confirm), verify a new worktree and session, old attempts, evidence and usage kept, no duplicate execution, no two writers on one workspace. Native **crash** recovery must use an isolated app instance, not the owner's | any | Whatever the real state is |
| N08 | Native chat for both providers: several messages in one conversation, history after restart, session resume or bounded recap, invalidation when role/repository/knowledge changes, role instructions injected once, actual on-demand document reads, usage persisted. **Needs the ACP adapters:** `npm install -g @agentclientprotocol/claude-agent-acp @agentclientprotocol/codex-acp` modifies the global environment, so **ask the owner first** (one question). Restarting the owner's app needs confirmation too | Claude, Codex | Chat history |

Minimum end state the owner asked for: one Claude-to-Codex issue IN_REVIEW, one Codex-to-Claude issue IN_REVIEW, one issue with real autonomous revision history, one issue DONE with delivered code, one execution with Stop and Retry history, chat history for both providers, plus Insights, usage and cost visible. Never write `OWNER_ACCEPTED`.

## 8. Final verification pass (run on the exact final HEAD; do not reuse old results)

`gofmt -l`, `go vet ./...` (also `-tags nativeacceptance`, `-tags integration ./tests/...`, `-tags agentmock . ./cmd/`), `go build ./...`, `golangci-lint v2.15.0` built with Go 1.26.11 (`GOTOOLCHAIN=go1.26.11 go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0`), `go test -race -count=1 ./...`, `go test -race -count=1 -tags integration ./tests/... ./internal/handler/... ./internal/service/collaboration/...`, frontend `npm run typecheck && npm run build`, `wails generate module` (bindings identical to committed), `wails build` **in an isolated copy** (never in `app/build`, the owner's app runs from there), `govulncheck -tags desktop ./...` (v1.1.4), `gitleaks dir` on an export of tracked files (v8.30.1, `go install github.com/zricethezav/gitleaks/v8@v8.30.1`), `app/tests/ui/run.sh <empty dir>` with `AE_KNOWLEDGE_ROOT` set to a `main` clone, benchmarks (`TestStreamingLoadKeepsEveryEventInOrder`, `BenchmarkCriticalWriteUnderStreaming`), then CI on the pushed SHA.

Final report (Vietnamese) must contain, with PASS/PARTIAL/FAIL/BLOCKED/NOT_RUN and evidence for each row: executive summary; findings table (finding, fix, evidence, commit, status); G01..G10; E2E-01..E2E-15; N01..N08 (developer, reviewer, result, evidence); actual issues in the app (issue, execution id, developer, reviewer, review rounds, status, tests, tokens, cost); M1-01..M1-23 listed separately with IMPLEMENTED / AUTOMATED_VERIFIED / NATIVE_VERIFIED / OWNER_ACCEPTED kept apart; performance and efficiency (including native token and resume overhead, bootstrap size 8,141 B on `main`); build and CI with the exact SHA; remaining risks and decisions; and a step-by-step guide for the owner to inspect everything in their own app (which project, which issue is autonomous, which has revision, where MCP collaboration shows, where usage and cost show, which is DONE, which are IN_REVIEW, repository paths, which execution has retry). The owner does not want to run import scripts.

## 9. How to work (commands and pitfalls)

- **Worktree:** `git worktree add .worktrees/<name> -b <branch> HEAD` from the canonical checkout; `ln -s <canonical>/app/frontend/node_modules <worktree>/app/frontend/node_modules`. The worktree `.worktrees/m1-final` (branch `m1-final-work`) already exists and equals the branch head. Land by `git merge --ff-only` into `feat/v2-m1-runtime-hardening` from the canonical checkout, which restarts the owner's dev app and migrates its database (take a `VACUUM INTO` backup first, and run `AE_MIGRATE_COPY=<backup> go test -run MigrateACopy ./internal/store/sqlite/` on it).
- **Driving the owner's UI:** `app/tests/ui/cdp.mjs <url> <script.mjs>` launches headless Chrome, runs the script with `evaluate, screenshot, sleep, errors, click, text, waitFor`, and reports console errors. Against the owner's app use `http://localhost:34115`. Helpers: `natlib.mjs` (`setValue`, `bridge`), `lib.mjs` (`drag` Todo to In Progress with synthetic drag events, `probe`/`perf`), and `app/tests/ui/native/` (`natissue.mjs` creates an issue through the form, `natrun.mjs` starts it and logs every phase change with screenshots, `nat-dump.mjs` prints verification, reviews, commands, repositories and usage, plus the setup scripts used in section 4 and `nat-n01-*.mjs`). Hardcoded ids in those scripts are from this machine; read them as examples. `click("text*")` matches by prefix. Assignee and reviewer pickers are custom dropdowns (`.wk-option`).
- **Observing a run:** poll `window.go.cmd.IssueRuntime.GetIssueExecution(id)` (phase, runs, reviews, messages, commands, repositories, usage) and use a `Monitor`/log file; a Claude turn took about 2 minutes, a Codex review about 1.5 to 2.5 minutes in N01.
- **Isolated instance for destructive tests:** `AE_KNOWLEDGE_ROOT=<main clone> app/tests/ui/run.sh <new empty dir>` copies the app, builds it with `-tags agentmock` (scripted agents, `app/tests/helpers/uimock`), uses its own data directory and port (`AE_UI_PORT`, default 34120) and stops only what it started. For native crash tests build without the tag in a copy and give it its own `AE_DATA_DIR` and `AE_UI_PORT`.
- **Shell pitfalls seen:** zsh does not word-split unquoted variables (use `xargs`); BSD `sed` has no `\b` (use `perl -pi -e`); a stray `cat > file` with no stdin hangs the tool; `sleep` loops are blocked, use `Monitor` with an `until` loop; `pkill -f` patterns are too broad, use explicit PIDs.
- **Go specifics:** the module requires Go 1.26.11; the MCP SDK validates tool output against the struct schema, so a new JSON field must exist on the struct (a `MarshalJSON` alias failed for this reason); sqlite test seeds that insert into coordination tables must use the new column names and UPPER values.
- **Evidence handling:** raw logs, screenshots and backups live outside Git under `~/.ae-acceptance/2026-12-02/`, mode 0600; review for private data before sharing; never commit provider logs unchecked.

## 10. Decisions taken without the owner (list them in the report)

- Developer models `sonnet` and `gpt-6.1-sol`, Reviewer models `sonnet` and `gpt-6-sol`, chosen as reasonable cost and capability; the owner can change them in Team.
- The follow-up-once rule for incomplete approvals (section 5) is a runtime behavior change, bounded to one extra reviewer turn.
- The `handle` alias on `Participant` is kept for compatibility and is meant to be removed in a later release.
- DB-15 is not implemented (section 6, item 4); `agents.harness` still holds title-case labels.
