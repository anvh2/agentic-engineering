# Antra M1 — independent acceptance test report

> **Historical** (dated 2026-12-06). Kept as evidence; may not match `master`. Current docs: [map](../../README.md).

Tester: Claude (independent QA, tester-only; no production code changed). Date: 2026-12-06.
Evidence root: `m1-acceptance-evidence/` (local, never committed) (scripts, logs, screenshots, Playwright traces). Raw per-scenario results are in `m1-acceptance-evidence/logs/*.results.json`.

Revision 2 (2026-12-06): owner decisions applied (see "Owner decisions" below). Follow-up work: [m1-acceptance-followup-checklist.md](m1-acceptance-followup-checklist.md) (remaining untested scenarios, remediation and retest).

## Owner decisions (recorded 2026-12-06)

1. **NO-GO accepted.** The tester stays independent and implements no production fixes.
2. **P0 release blockers:** D-01, D-02. **P1 release blockers:** D-03, D-04, D-05, D-06.
3. **New finding D-18** (native token usage) separates actual context, cache reads and cumulative accounting.
4. **Fresh installations must not contain demo issues or fabricated activity** (finding D-19).
5. **Delivery Management stays in the current release scope.** Its unverified core workflows are release-gating retests, not M2 items.
6. **Every untested scenario is tracked** in the follow-up checklist.
7. **Migration repair must preserve existing user data** (D-02 acceptance criterion).
8. Evidence stays local and uncommitted; it is scanned for sensitive data before any sharing (section 8). No videos were re-recorded and no further paid native runs were made.

## 1. Executive summary

**Recommendation: NO-GO for M1 packaging (owner-accepted).**

The product is broadly sound where it was exercised. Projects, Team, Knowledge, Settings, the AgentMock Developer→Reviewer loop (including a rework round), Stop/Retry, delivery with Local commits (verified in git), the dirty-checkout guard and restart recovery all passed. These problems block M1:

| # | Blocker | Priority |
| --- | --- | --- |
| D-01 | **Posting any Director comment on an issue that has an execution deadlocks the issues service** until the app is restarted. Reproduced three times (an `@dan` mention, a plain comment, and again after a restart). Collaboration is unusable. | **P0** |
| D-02 | **The owner's real database cannot run any execution at HEAD.** Migration 031 was edited in place after the owner's DB had applied the old version, and nothing detects the drift. The repair must keep the owner's data. | **P0** |
| D-03 | **Both authorized native executions failed.** The Claude harness sandbox denies the runtime-provided Go build cache, so Claude turns cannot run `go test`. | **P1** |
| D-04 | An execution whose criteria were all PASSED and whose review was APPROVED was marked FAILED. | **P1** |
| D-05 / D-06 | Project dependency cycles and unknown repositories are not rejected visibly (D-05); one agent can be assignee and reviewer of the same issue (D-06). | **P1** |
| D-18 | Native token usage is far higher than the task size suggests, and the app's Claude accounting double-counts a resumed session (about 66% overstated on Claude's side of exec 1). | High, priority for the owner to assign |
| D-19 | A fresh install ships a sample issue, default agents and a default project (fabricated activity). | Release requirement, proposed P1 |

Native E2E therefore did **not** demonstrate a green Claude+Codex path. AgentMock evidence is strong; authenticated native evidence is negative. Delivery Management is in release scope, and only Local commits and the no-remote PR blocker are verified (section 3).

## 2. Tested commit, environment, configuration, limitations

| Item | Value |
| --- | --- |
| Commit | `2cf87b3` on `feat/v2-runtime-efficiency-observability` (PR #83). Working tree clean at start and end except my untracked `docs/v2/m1-acceptance-evidence/` and this report. |
| Running app ↔ commit | `wails dev` launched from this checkout at that HEAD. The dev log reports `revision=unknown vcsStamped=false`, so the running app **cannot prove** its commit (D-17). Correspondence rests on the clean tree. |
| Host | macOS (Darwin 23.6.0, arm64), Go 1.26.11, Wails v2.10.2, **Node 25.2.1** (runbook specifies 22), Chrome driven by Playwright 1.64 (`channel: chrome`) |
| Native CLIs | Claude Code 2.1.329 (authenticated). Codex was 0.159.3 → **upgraded to 0.174.0** with your authorization (`brew upgrade --cask codex`); the adapter manifest requires ≥ 0.172.0 ([manifest.go:151](https://github.com/anvh2/agentic-engineering/blob/2cf87b3c45ba5ae3d3cc5fe9e8ba9b7429c00e5f/app/internal/external/acpadapter/manifest.go#L151)), so Codex showed "Incompatible" before. Adapters (real data dir): Claude 0.115.0, Codex 2.13.0. |
| Knowledge | `engineering-knowledge` `main` @ `4a278a7`, v1.0.0, 44 documents, exported with `git archive`. The local knowledge checkout is on `feat/enhancement` with uncommitted edits, so it was **not** used. |
| Surfaces | Wails dev server `:34115` (bridge-enabled). `:5173` is the bare Vite server and shows "Browser preview · no data" (no bridge); it was not running when I started. |

### Data-handling deviations (important)

- Product tests (Home, Projects, Team, Knowledge) ran against your **real database** as instructed, after a consistent SQLite snapshot (kept outside the repo, mode 0600).
- Because of D-02 the real database cannot execute, so **all execution, delivery, collaboration, Settings, Insights, Chat and native scenarios ran on a fresh isolated data directory** (`AE_DATA_DIR`), AgentMock for the mock scenarios and the native build for the two real runs.
- **Records I left in your real DB:** project `M1-QA Project`; agents `QA Developer` (`qa-dev`) and `QA Reviewer` (`qa-rev`); role `QA Tester`; issue `MQP-01` (failed by D-02). Existing projects, agents and issues were not edited. Roll back by restoring the pre-test snapshot or deleting these records.

### Limitations

- Playwright **videos were not produced** (my substitute ffmpeg build did not record). The record is Playwright traces (`traces/*.zip`, open with `npx playwright show-trace`), ~200 screenshots, logs and scripts.
- Not tested: real GitHub push/PR/merge (no remote; nothing was pushed), Chat with real agents (ACP adapters not installed in the isolated dir; paid), Global document create/edit/delete, GitHub knowledge sync (network), native OS dialogs ("Add folder").
- Counts come from the scenario logs; reruns exist, so I curate results below instead of totalling the JSON.

## 3. Feature coverage matrix

| Area | Status | Notes |
| --- | --- | --- |
| Home | PARTIAL | Overview, metrics, navigation PASS. Empty states NOT TESTED (a fresh install ships starter data, D-19). Raw ISO timestamps (D-10). |
| Projects | PARTIAL | Create, settings tabs, repo link, default delivery policy, persistence PASS. Cycle and unknown-repo dependency validation FAIL (D-05). "Add folder" native dialog NOT TESTED. |
| Team | PASS | Create (Claude/Codex), validation, model list, effort validation, profile edit, persistence, deactivate/reactivate, role create, harness rescan. Agent delete NOT TESTED. |
| Knowledge | PARTIAL | Overview, filters, search, view, sources, import errors PASS. Global-doc CRUD, assignment, GitHub sync NOT TESTED. Generic error text (D-11). |
| Working | PARTIAL | Create with all fields, empty-title rejection, board columns, lifecycle through Done PASS. Same agent as assignee and reviewer accepted (D-06). Edit, delete, Backlog, drag NOT TESTED. |
| Issue detail | PARTIAL | Properties/Execution/Evidence/Delivery content per lifecycle state PASS. Automatic tab routing not isolated. |
| Execution | PARTIAL | Start, Stop, Retry, review, rework round, Accept PASS (AgentMock). Start fresh NOT TESTED (two UI attempts failed on selectors; a later attempt hit D-01). **Native: FAIL** (D-03, D-04). |
| Workspace | PARTIAL | Isolated worktrees kept across Stop/Retry PASS; dirty current checkout refused PASS. Locks and cleanup NOT TESTED. |
| Chat | NOT TESTED | UI shell, agent list, issue-conversation list PASS. Direct messages, streaming, sessions, history NOT TESTED. |
| Collaboration | FAIL | Comments deadlock (D-01). Attempt history is exposed by the API. Archive/reopen NOT TESTED. |
| Native commands | PARTIAL | `/` autocomplete (`/help`, `/status`, `/usage`) PASS; unsupported command refused ("Command unavailable. Use /help.") PASS. Monitoring shows "Not initialized". |
| Delivery | PARTIAL (in release scope) | Local commits PASS (git-verified). Pull requests blocker with no remote PASS. Keep isolated, Export patches, dependency ordering, push/PR authorization, merge with the reviewed head, restart recovery without a second PR and retry/partial failure are NOT TESTED. They are release-gating and listed in the follow-up checklist, not deferred. |
| Observability | PARTIAL | Executions list, Usage & Cost, report (tokens, cost coverage) PASS. Tracer waterfall NOT verified (clicking a point did not select a trace). |
| Settings | PARTIAL | Budget persists PASS; negative budget not saved but field shows it (D-12). Other selectors NOT TESTED. |
| Persistence | PASS | After a forced SIGQUIT, all executions returned in their prior states and nothing auto-started. Project isolation PASS (saving one project left the other's repositories intact). |
| UI/UX | PARTIAL | No horizontal overflow at 1024, 800 and 600 px. Findings D-09, D-10, D-12, D-13. |

## 4. Scenarios, expected, actual, evidence

Screenshots are in `m1-acceptance-evidence/shots/`, logs in `.../logs/`. "AM" = AgentMock.

| ID | Scenario | Expected | Actual | Result |
| --- | --- | --- | --- | --- |
| HOME-02 | Home metrics vs `ListWorkingIssues` | Counts match | Match | PASS |
| HOME-03 | Recent activity timestamps | Localized | Raw `2026-12-06T10:07:52.285687Z` | FAIL |
| UX-01 | Escape closes New issue dialog | Closes | Stays open | FAIL |
| PROJ-02/03 | Empty name rejected; create project | Reject; create | Both as expected, opens settings | PASS |
| PROJ-06/07 | Link repos; save one project | Isolated | Other project unchanged | PASS |
| PROJ-09/10 | Delivery policy + dependency persist | Persist | `deliveryPolicy=LOCAL_COMMITS` persisted and shown again | PASS |
| PROJ-11 | Cyclic dependency | Rejected | **Saved**; both directions persisted | FAIL |
| PROJ-12 | Unknown repo in dependency | Rejected with message | Not persisted, **no visible error** within 1 s | FAIL |
| PROJ-13 | Profile tab delivery text | Current | Says "unavailable until backend integration" | FAIL |
| TEAM-02..15 | Agent create/validate/edit/effort/deactivate, roles, harnesses | As specified | All as expected; `banana` effort rejected with hint | PASS |
| KNOW-01..09 | Overview, filters (8 bootstrap + 36 on-demand = 44), search, view, sources | As specified | As expected | PASS |
| KNOW-10/11 | Invalid JSON / URL | Specific error | Generic "unable to complete the requested knowledge operation" (log has the exact reason) | PARTIAL |
| WORK-01..03 | Empty title rejected; create with all fields; key `MQP-01` | As specified | As expected | PASS |
| WORK-04 | Same agent as assignee and reviewer | Rejected | **Saved** | FAIL |
| EXEC-02 (AM) | Start → Developer → Reviewer | In Review | IMPLEMENTING→REVIEWING→IN_REVIEW in 11 s, 5/5 criteria PASSED, APPROVED | PASS |
| EXEC-03/04, WS-01 (AM) | Stop; Retry | STOPPED; same worktrees | As expected | PASS |
| EXEC-06 (AM) | `[defect]` rework | Reject, revise, approve | CHANGES_REQUESTED then APPROVED, 2/3 rounds | PASS |
| DLV-01..05 | Accept & Deliver dialog; PR with no remote; Local commits | Blocker; branches | PR blocked ("no Git remote is configured…"), Accept disabled; branches `delivery/qai-01-a1-qa-backend` and `…-frontend` committed, `main` untouched, no remote | PASS |
| WS-03 | Dirty current checkout | Refuse, 0 turns | "the current checkout has uncommitted changes…", 0 runs | PASS |
| COLLAB-01/02 | Comment (mention / plain) on an In Review issue | Stored, delivered | Stored; then every execution read hangs | FAIL (D-01) |
| CMD-01/02 | `/` menu; `/nosuchcommand` | Menu; refusal | As expected | PASS |
| SET-01/02 | Budget persists; negative | Persist; reject | Persisted; negative not saved but field keeps `-5` | PASS / PARTIAL |
| OBS-01/02 | Executions list; usage labelled simulated | As specified | As expected | PASS |
| NAT-1/NAT-2 | Real executions | In Review | **FAILED** both | FAIL |

## 5. Defect register

Priorities follow the owner decisions: **P0** = D-01, D-02; **P1** = D-03, D-04, D-05, D-06 (all release blockers). "Sev" is my original technical severity.

| ID | Sev | Defect | Reproduction | Affected | Suspected root cause |
| --- | --- | --- | --- | --- | --- |
| D-01 (**P0**) | **Critical** | Commenting on an issue with an execution deadlocks the issues service. `GetIssueExecution`, `ListIssueExecutions`, `IssueConversation` never return; the board list still works. Restart required. | Run an issue to In Review, post any comment (UI send button). Confirmed with `@dan` and with a plain comment; repeated after restart (48-deadlock-repro.mjs (`m1-acceptance-evidence/scripts/48-deadlock-repro.mjs`, local and never committed)). | Collaboration, Working, Chat issue list, Insights | `Service.comment` holds `s.mu` ([service.go:747](https://github.com/anvh2/agentic-engineering/blob/2cf87b3c45ba5ae3d3cc5fe9e8ba9b7429c00e5f/app/internal/service/issues/service.go#L747)), then `core.PostIssueMessage` (line 755) synchronously runs `notifyMessage → Runner.NotifyMessage → Service.ObjectiveChanged`, which locks the same non-reentrant `s.mu` ([service.go:1038](https://github.com/anvh2/agentic-engineering/blob/2cf87b3c45ba5ae3d3cc5fe9e8ba9b7429c00e5f/app/internal/service/issues/service.go#L1038)). Goroutine dump: hang-goroutine-dump.txt (`m1-acceptance-evidence/logs/hang-goroutine-dump.txt`, local and never committed). The message row is written (`seq 9`) but no `message_deliveries` row. Existing collaboration tests passed, so this path is untested. |
| D-02 (**P0**) | High | Real DB at "schema 33" lacks `messages.issue_id`; every execution fails with the vague "native turn failed; see application diagnostics". | Start `MQP-01` on the real DB. Dev log: `SQL logic error: table messages has no column named issue_id`. | All execution on pre-existing dev databases | Commit `bbefbed` (#119, 17:12 +0700) rewrote migration 031 after it had been applied (09:25Z). `schema_migrations` stores no checksum, so drift is silent. The live DB still has the old `issue_conversation_messages` table. A fresh DB is healthy (schema 33, `issue_id` present). **Owner requirement:** the repair must preserve all existing user data (projects, agents, issues, executions, messages, evidence). Retest on a copy of the pre-test snapshot with row counts compared before and after; never repair the live database without a verified backup. |
| D-03 (**P1**) | High | Claude harness sandbox denies the runtime-provided Go build cache, so Claude cannot run `go test`. | Native exec 1: assignee reported `operation not permitted` on `…/ae-native-cache/…`. Exec 2: Claude reviewer `AC-2 BLOCKED … failed to initialize build cache`. | Native E2E for Go projects with Claude | Runtime sets `GOCACHE` under a temp path outside what Claude's sandbox allows; overriding it requires approval, which unattended turns cannot get. |
| D-04 (**P1**) | High | Execution ends FAILED although all criteria are PASSED and the review is APPROVED. | Native exec 1: after a "complete verification" turn, AC-1/AC-2 PASSED, two APPROVED reviews, summary says "passed AC-1, AC-2; unresolved none", outcome "FAILED: the review did not establish every acceptance criterion". The report shows Independent review **APPROVED** next to Outcome **Failed**. | Execution outcome, trust in reports | Not determined. Evidence for AC-2 was "(cached)". Needs engineering analysis of the completion-turn settlement rule. |
| D-05 (**P1**) | Medium | Dependency validation: cycle accepted silently; unknown repository dropped without a visible error. | PROJ-11/12. | Delivery ordering | Save path does not validate the graph or surface errors. |
| D-06 (**P1**) | Medium | One agent can be assignee and reviewer of the same issue. | WORK-04. | Review independence | No issue-level validation; start-time enforcement not tested. |
| D-07 | Low | Stale Profile-tab text and a duplicate delivery-policy selector (also in General). | PROJ-13. | Projects | Copy not updated after delivery landed. |
| D-08 | Low | Home Recent activity lists turns as "Succeeded" for a failed attempt. | Seen on the real DB (AEP-02). | Home | Per-turn status shown without the attempt outcome. |
| D-09 | Low | Escape does not close the New issue dialog. | UX-01. | UX | Missing key handler. |
| D-10 | Low | Raw ISO timestamps on Home. | HOME-03. | UX | Formatter not applied. |
| D-11 | Low | Knowledge errors are generic. | KNOW-10/11. | UX | Typed reason is only logged. |
| D-12 | Low | Negative budget leaves `-5` in the field with no message. | SET-02. | UX | Silent reject. |
| D-13 | Low | After Stop, the member shows "Interrupted" while the execution shows "Stopped". | EXEC-03 screenshot. | UX | Two vocabularies. |
| D-14 | Low | `go test -race -tags integration ./tests/execution` exceeds the default 10 min. | Baseline run timed out; rerun with `-timeout 40m` passed 117 tests in 547 s. | CI | Default test timeout too tight. |
| D-15 | Info | Runbook is stale: Codex minimum is 0.172.0 (runbook cites 0.161.0), Claude 2.1.328+ (runbook cites 2.1.59). | [manifest.go](https://github.com/anvh2/agentic-engineering/blob/2cf87b3c45ba5ae3d3cc5fe9e8ba9b7429c00e5f/app/internal/external/acpadapter/manifest.go) | Docs | — |
| D-16 | Info | Dev server logs `Unknown message from front end: runtime:ready` for a browser client. | wails-dev logs. | Dev only | Browser-mode noise. |
| D-17 | Info | Dev build has no VCS stamp. | `revision=unknown`. | Traceability | `-buildvcs` not used in dev. |
| D-18 | High (owner to assign priority) | **Native token usage looks unexpectedly high, and the Claude figures are partly double-counted.** See the analysis below. | Raw turn streams `evidence/trn_*.jsonl` in the isolated data dir vs `usage_records` rows, both exec 1 and exec 2. | Observability, budget, cost trust | Not a single cause: (a) a fixed ~50k-token prefix on every Claude request, (b) every request re-sends the whole context, 90-93% of it from cache, (c) turn `trn_q4o7e2n5cjdw7p7p` was recorded from session-cumulative `modelUsage` instead of the turn's own `usage`. |
| D-19 | Release requirement (proposed P1) | **A fresh installation contains demo/fabricated records**: sample issue `AEP-01` "[Refactor] Restructure harness_console" (status Done), default agents `alex`, `andrew`, `emma`, `noah`, and a default project `Agentic Engineering` (`p1`) linked to the current repository. First-run empty states cannot be tested. | Start the app on an empty `AE_DATA_DIR`; Home, Team and Working already show records. Owner requirement: none may exist on a fresh install. | Home, Team, Working, first run | Source not yet proven. Evidence: `desktop_imports` rows `WORKING_TEAM`, `WORKING_PROJECTS`, `WORKING_ISSUES` were written at first start ([working.go:78](https://github.com/anvh2/agentic-engineering/blob/2cf87b3c45ba5ae3d3cc5fe9e8ba9b7429c00e5f/app/internal/store/sqlite/working.go#L78) `ImportWorkingIssues`, the one-time browser-to-SQLite import) and migration 005 imports legacy `desktop_*` tables; the filter that skips unedited samples ([legacy-state.ts](https://github.com/anvh2/agentic-engineering/blob/2cf87b3c45ba5ae3d3cc5fe9e8ba9b7429c00e5f/app/frontend/src/services/legacy-state.ts) `sampleProjects`) lists `p1` to `p3` but no issue or agent samples. No Go/TS/SQL file contains the title text, so the issue arrived as data from the front-end import path. Implementer to confirm on a clean browser profile. |

### D-18 analysis: actual context, cache reads, cumulative accounting

Source: assistant `usage` blocks (deduplicated by message id) and `result` events in the raw Claude streams, compared with the stored `usage_records`. Claude Haiku 5.5, 1M-token context window.

| Turn | Model requests | Context per request (input + cache read + cache write) | Sum over requests | Cache read share | Recorded by the app |
| --- | --- | --- | --- | --- | --- |
| `k23h…` exec 1 assignee | 9 | 50,403 to 56,090 | 484,714 | 90.4% | 484,714 (matches) |
| `q4o7…` exec 1 completion turn (same session, resumed) | 4 | 61,466 to 65,410 | **250,742** | 96.3% | **735,456 (cache read 679,759 vs true 241,414)** |
| `xzob…` exec 2 reviewer | 17 | 49,004 to 62,526 | 964,872 | 93.5% | 964,872 (matches) |

1. **Actual context consumption is small and flat.** No request exceeded 65,410 tokens (6.5% of the window). Each request starts near 50k because of a fixed prefix (system prompt, tools, MCP schemas, bootstrap) and grows only 1-2k tokens per tool call. A 1-file task should not need 50k tokens of fixed prefix; whose share is the harness and whose is the 24 KB bootstrap budget is not determined here.
2. **Cache reads dominate the headline.** 90-96% of "input tokens" are cache reads (billed at a fraction of normal input), so "1,321,509 in" for exec 1 mostly measures re-reading the same prefix on every model request. Uncached input was 18 to 34 tokens per turn. The headline sums three different things (uncached, cache read, cache write), so it should not be read as context size or as cost.
3. **Cumulative accounting error (confirmed for Claude).** The completion turn `q4o7` was stored from `result.modelUsage` (session-cumulative, 735,456) instead of `result.usage` (this turn only, 250,742). The 484,714 difference equals turn `k23h` exactly, so exec 1's Claude usage is counted twice: recorded 1,220,170 vs actual 735,456 (about 66% overstated). `modelUsage.costUSD` ($0.0211) also contains the earlier turn's cost ($0.0155). Codex rows looked correct: the stored per-turn values are deltas of the cumulative counters (for example 39,837 − 37,769 = 2,068 uncached), and the cumulative snapshot is kept in `usage_records.cumulative`.
4. **Not established:** whether Codex's own repeated processing (255k cache-read tokens for a one-file review) is expected, and whether the 50k prefix can be reduced. Codex cost is unreported (`UNKNOWN`).

Retest: a multi-turn resumed Claude session must store each turn's own usage (sum of turn rows equals the sum of per-request usage), the UI should show peak per-request context and cache-read share next to the totals, and the label "Reported input" must say what it includes.

Observations (not defects): **O-1** is now **D-19**. **O-2** Real data is readable from any local browser through the dev server's bridge (dev mode only).

## 6. UI/UX and product recommendations

- Close dialogs on Escape and on overlay click; show inline validation text for every rejected save (dependencies, budget, knowledge import).
- Replace "native turn failed; see application diagnostics" with the typed cause in the Execution panel (it is already in the log).
- Use one outcome vocabulary for Stopped/Interrupted and show the attempt outcome beside per-turn statuses on Home.
- First run: offer "Start empty" instead of seeding sample data.
- Show a delivery indicator (Queued/Delivered) for a comment sent to an idle issue, once D-01 is fixed.

## 7. Real executions (2 of 2 authorized, no retries)

| | Exec 1 (`NT1-01`) | Exec 2 (`NT2-01`) |
| --- | --- | --- |
| Task | Add `Sum` and a test on a 1-file Go repo | Same |
| Assignee | Claude Haiku 5.5, effort low (CLI 2.1.329) | Codex `gpt-6-luna`, effort low (CLI 0.174.0) |
| Reviewer | Codex `gpt-6-luna`, low | Claude Haiku 5.5, low |
| Duration, turns | 128 s, 3 (implement, review, complete verification) | 118 s, 3 |
| Tokens in / out | 1,321,509 / 8,410 (1,219,114 cache read) | 1,549,747 / 11,955 (1,413,272 cache read) |
| Known cost | $0.0248 (Claude only; Codex cost unreported) | $0.0366 (Claude only; Codex unreported) |
| Outcome | **FAILED** ("review did not establish every acceptance criterion") despite 2/2 PASSED | **FAILED** ("reviewer could not verify … because of its environment") |
| Cause | D-03 (assignee could not run tests), then D-04 | D-03 (reviewer `AC-2 BLOCKED`) |

Both harnesses launched, authenticated, implemented, reviewed and reported usage; model check was FAMILY_MATCH for Claude and UNAVAILABLE for Codex. Total known spend ≈ $0.061 plus unreported Codex usage.

## 8. Regression, persistence, security, recovery

- **Automated baseline (HEAD):** `npm run typecheck` 0, `npm run build` 0, `gofmt -l` clean, `go vet ./...` 0, `go test -race -count=1 ./...` 0 (43 packages ok). `go test -race -tags integration ./tests/...` failed only on the 10-minute default timeout in `tests/execution`; rerun with 40 min passed (117 tests, 547 s). Logs in `logs/baseline/`.
- **Persistence/recovery:** forced SIGQUIT mid-state, then restart: ACCEPTED, IN_REVIEW and STOPPED executions came back unchanged, none restarted.
- **Security:** no credentials were exposed or entered; nothing was pushed; the Pull-requests path refused without a remote; Claude's sandbox refused an out-of-policy command (positive); budget enforcement is warn-only by default.
- **Not verified:** merge/push authorization flows (now release-gating, see the follow-up checklist).
- **Evidence sensitivity scan (2026-12-06; scripts, logs and the 28 unzipped Playwright traces):** no API keys, bearer or OAuth tokens, private keys or credential environment variables found; no real email addresses (the only matches are Go toolchain paths and trace file names). **Findings that block sharing as is:** (1) absolute home paths `/Users/<owner>/...` in 9 logs, 2 scripts and most traces; (2) traces and logs from the real-database phase (`00-crawl` to `21-team-profile`, `40-working-crud`) embed the owner's real project, agent (`matthew`) and issue titles (for example "Review UI/Frontend codebase"); (3) `logs/hang-goroutine-dump.txt` contains local paths. The 199 screenshots were not OCR-scanned; the same real-database screens appear there. **Handling:** keep the evidence local, do not attach or upload it, and share only the report. If a subset must be shared, use the isolated-data-dir scenarios (30 and later) after replacing the home path, and exclude `00`-`21`, `40` and the hang dump. The pre-test snapshot `collaboration-before.sqlite` is private, lives outside the repo and must not be shared.

## 9. Prioritized recommendations

**P0 release blockers**
1. D-01: do not hold `s.mu` across `PostIssueMessage`, or make the `ObjectiveChanged` path not lock it; add a regression test that comments on an In Review issue through the real runner wiring.
2. D-02: detect migration drift (checksums) and provide a repair that **preserves existing user data**; make the failure message actionable.

**P1 release blockers**
3. D-03: give native turns a build-cache path the harness sandbox permits (or detect it in preflight) so Go verification works under Claude.
4. D-04: reconcile execution outcome with the final verification and review state; add a native-protocol test.
5. D-05: reject dependency cycles and unknown repositories with a visible message.
6. D-06: reject the same agent as assignee and reviewer, in the UI and at start time.
7. Re-run native E2E after fixes (one Claude-led, one Codex-led). This needs a new paid-run authorization.

**Release requirements (in scope for this release)**
8. D-19: a fresh install has no demo issues, default activity or fabricated records; verify on an empty data dir and a clean browser profile.
9. D-18: store per-turn usage for resumed Claude sessions, show peak per-request context and cache-read share, and label "Reported input" honestly.
10. Delivery Management: verify Keep isolated, Export patches, dependency ordering, push/PR authorization, merge with the exact reviewed head, restart recovery without a second PR, and retry/partial failure. These are **not deferred to M2**.
11. Every remaining untested scenario in the follow-up checklist is executed or explicitly accepted by the owner.

**Should improve before release**
D-07, D-11, D-12, D-14; set the integration timeout; stamp dev builds; refresh the runbook (D-15).

**Defer (low risk)**
D-08, D-09, D-10, D-13 (cosmetic or vocabulary issues).

## 10. Final recommendation

**NO-GO (owner-accepted).** P0: D-01, D-02. P1: D-03, D-04, D-05, D-06. Also open: D-18, D-19, the unverified Delivery Management workflows, and no passing native E2E. Everything else observed was either passing or minor. Nothing was fixed, merged, released or pushed, and every process I started is stopped. The tester is waiting for the implementation handoff; retest steps are in [m1-acceptance-followup-checklist.md](m1-acceptance-followup-checklist.md).
