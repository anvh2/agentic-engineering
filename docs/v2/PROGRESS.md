# Progress

Current architecture: [system baseline](../architecture/system-baseline.md). Decisions: [decisions.md](decisions.md). Dated entries follow, newest first; each describes the state at its date. The 2026-11-26 consolidation checkpoint is in [evidence](evidence/progress-checkpoint-2026-11-26.md).

> **Engineering takeover — 2026-12-27 (PR #220, ADR-027 and ADR-028, pending Owner acceptance).** Report: [objective-takeover-report](evidence/objective-takeover-report.md). Antra works as Project -> Objective -> Issue with two Owner decisions, approve and accept. Project Memory is searched by section with approved text first, agents find context through two read-only tools or the CLI, and Antra verifies integration itself. Hermetic tests and CI only: no independent review of these changes, no real agent run and no walk through the Wails window. One benchmark target is missed.
>
---

> **Lead orchestration — 2026-12-26 (AEP-PLAN-2, ADR-023 to ADR-025, pending Owner approval).** Evidence: [lead-orchestration-2026-12-26](evidence/lead-orchestration-2026-12-26.md). A real Lead (Claude) took a three-issue feature from the Owner's request to integrated, reviewed code in an isolated instance with real Claude and Codex members; after approval the only Owner input was one Decision card (caused by Antra's kickoff text, now fixed). Built: orchestration card and Session Monitor plan section, `antra documents status`, `issue start --after-review`, plan-event notes and Owner-enabled follow-up turns, `antra issue message` (AEP-39), `antra guide`. Fixed from overnight evidence: Claude's "hit your 5-hour limit" was not a provider limit (attempts were used), a failed follow-up swallowed its notes, a Stop could race a dispatch, reviewed issues read as running. Not done: per-conversation chat concurrency, Owner acceptance of the lab issues, a light theme.
>
---

> **Overnight native validation — 2026-12-24 (after PRs #240 and #241, target `hardening/m1-alpha3`).** Evidence: [m1-overnight-validation](evidence/m1-overnight-validation.md). Real Claude Code and Codex agents in an isolated Antra instance and lab repository: Direct Chat, an issue with three independent review rounds, Stop then Continue (ADR-019), an application restart mid-work and acceptance all passed; hidden tests passed and the lab's canonical checkout stayed clean. Verdict CONDITIONAL GO: the macOS Wails app was not driven with real agents and no real-provider fault was injected. `TestStopContinue` is new; its corrected assertion was checked against the recorded run, not re-run live.
>
> **CI fix: DuckDB telemetry — 2026-12-22 (PR #220).** Evidence: [m1-duckdb-telemetry-ci-2026-12-22](evidence/m1-duckdb-telemetry-ci-2026-12-22.md). The `launch.effective` span event added by #236 used attribute keys the DuckDB store does not allow and a `+` fingerprint outside its identifier alphabet, so eight DuckDB-backed execution tests reported `telemetry persistence incomplete`. The event now carries allowlisted keys and a comma-joined `launch_fingerprint`; the store's validation and `LaunchConfig.Fingerprint()` are unchanged. No native inference was run.
>
---

> **Native harness settings and acceptance — 2026-12-19 (PR #220 staging, ADR-008 amendment, pending Owner acceptance).** Evidence: [m1-final-hardening-2026-12-19](evidence/m1-final-hardening-2026-12-19.md). Built in an isolated worktree; nothing is committed or applied to the Owner's checkout.
>
> - **Owner control:** Claude's `STRICT/1` is now the *Optimized* mode of three (*Native defaults*, *Optimized*, *Custom* with five levers). Default and fingerprint are unchanged, so an upgrade changes nothing and live sessions keep their set. The Settings page lists every lever's reason, impact, limit and "new session" timing, the fixed changes Antra makes, and the effective launch. Permissions, sandbox, sign-in and approvals are not options.
> - **Policy change:** an optional skill exclusion Codex cannot enforce is reported as not applied; it no longer refuses the role's Codex turns.
> - **Fixes:** a shared native MCP listing is no longer cancelled for everyone when one caller leaves (and a data race behind it); `go.work` names resolved paths (closes the macOS `TestGoWorkBuildsOneWorktreeAgainstAnother` failure).
> - **Verified, not re-implemented:** repository unlink guard (P-05), folder discovery, worktree retire/preserve, usage nullability. Jira/GitHub issue sync is not in M1 and stays backlog.
> - **Not done:** no native inference or authenticated E2E; per-role MCP/plugin exclusion is deferred (Codex mechanism verified by probe); Optimized quality is still unverified by an independent graded run.
>
---

> **Native context isolation — 2026-12-18 (PR #220, ADR-008 amendment).** Real API usage on the Owner's Mac, Claude Opus, this repository. Every Claude session Antra starts gets the strict isolation set `STRICT/1`: auto-memory off, claude.ai connectors off, short skill listing, `Agent`/`ScheduleWakeup`/`ListAgents`/`ReportFindings` denied. Permissions, sandbox, setting sources, project instructions and project MCP servers are unchanged. Direct Chat "Hi" went from 26,000 to 11,458 input tokens, the follow-up turn from about 61k to 11.7k, and execution's `claude -p` from 24,195 to 9,653. Direct Chat misses the 10,000-token target because `AskUserQuestion` (Decision cards) is kept. See [the evidence](evidence/native-context-isolation-2026-12-18.md).

> **Target persisted models — 2026-12-13 (PR #207 checkpoint).** The Owner approved and froze the SQLite models, recorded in the [Owner Decision Baseline](owner-baseline-pr207.md). They exist as Go code with generated query sets in `app/internal/models/`; migrations, services, frontend and the DuckDB simplification are not implemented, and nothing uses the package yet. Executed checks: `gofmt`, `go vet` and the layering test in `app/tools`, and a clean-state regeneration of the query sets that gave identical files. No full regression, CI run or native run was done for this checkpoint.

> **Architecture consolidation — 2026-12-13 (PR #207, ADR-018).** Hermetic tests only; no native inference was run. No feature was added.
>
> - **Modules:** services and models moved into `project`, `team`, `knowledge`, `work`, `collaboration`, `execution`, `delivery`, `observability` and `configuration`. The `issues`, `core`, `working` and `coordination` packages are gone. `app/tools/dependencies.go` enforces the direction of imports.
> - **Types:** `<module>/model` holds the persisted tables and persisted state types, named by entity with no suffix; `<module>/api` holds projections, requests and responses; parameter objects shared only by a service and its store sit beside the store interface. Mirror structs and their mappers were removed (ADR-018, [Owner baseline](owner-baseline-pr207.md)).
> - **Persistence:** table rows are structs with generated query sets (`valencesec/go-queryset` on GORM, over the same `modernc` connection). Queries that are not simple reads or writes stay SQL (ADR-018).
> - **Code rules:** one `{file}_test.go` per code file with wider tests under `app/tests`, checked by `app/tools`; struct literals follow one field per line (GO-19).
> - **Schema:** migrations 043 to 050 take 37 business tables to 22. An objective is now a generation of an execution; reviews, handoffs and chat are kinds of message; turn credentials are held in memory ([SQLite architecture](sqlite-architecture.md)).
> - **Removed:** the legacy chat runtime and ACP spike, the one-time browser import, `turn_tokens`, an OpenTelemetry SDK provider that recorded nothing, and code without a production caller.
> - **Delivery (Owner decision, migration 056):** delivery ends at the draft pull request. Package and version gates, the registry check, dependency ordering, merge from the application and polling of CI and approvals are removed; GitHub owns review, checks and merge. Local commits, authorized push, the draft pull request, status, history, retry without rerunning agents, idempotency and crash recovery stay. The Owner also kept go-queryset and GORM and kept `issue_comments` independent. M1 architecture and feature scope are frozen after this PR ([audit](evidence/simplification-audit.md)).
> - **Behaviour changes:** the history of a quarantined execution can now be read. A fresh start of a reopened accepted issue no longer fails when its settled generation cannot be settled again; it used to leave the application and the database holding different executions.
> - **Cost:** packages went from 34 to 55, hand-written production Go lines grew by about 5.5% and the query sets add 26,000 generated lines ([measurements](../architecture/system-baseline.md)).
> - **Needs the owner:** approval of decisions D1 to D7 as implemented, a trial upgrade on a copy of an existing database, and native acceptance of one-process-per-turn resume and on-demand knowledge in ACP chat ([#198](https://github.com/anvh2/agentic-engineering/issues/198)).
>
---

> **Current review contract — issue #188 (owner scope change 2026-12-11).** Acceptance Criteria is removed as a separate field and runtime feature. The issue description carries all requirements. The independent reviewer chooses its checks and records APPROVED or CHANGES_REQUESTED with free-text verification; the runtime does not parse or match that text. Snapshot identity, stale worktree detection, authorization, attempt isolation, review/turn limits, budgets, delivery checks and Director acceptance remain enforced. A second rejection of unchanged content escalates to the Director. Migration 038 preserves old criteria verbatim in descriptions, including frozen requests and objectives of resumable executions; review records and historical evidence remain unchanged. See [the removal contract](evidence/acceptance-criteria-removal.md). Older entries below describe their dated implementation state.

> **Delivery snapshot check — 2026-12-12 (PR #168).** Hermetic tests only. A reviewed patch's digest covered Git's default blob abbreviation, which grows with the repository's object count, so AEP-29's unchanged change was refused as "the reviewed snapshot changed". New snapshots record full blob IDs (`--full-index`). A patch captured earlier is verified in each abbreviation it may have had (7 to 12); base and snapshot are still full commit IDs. AEP-29's recorded snapshot verifies against the checkout.

> **Issue status decoupled from execution and delivery — 2026-12-12 (PR #168).** Hermetic tests only; no native inference was run. The Director moves an issue to Done from any status by override. A running execution is stopped first. Unfinished review or delivery is a warning, not a refusal. Execution, review and delivery results stay as recorded. Status history records the actor, the time and any override reason ([ADR-017](decisions.md)).

> **Native usage accounting — 2026-12-12 (PR #168).** No native inference was run. The fixes were validated by replaying the recorded AEP-28 files.
>
> - **Totals:** AEP-28's 603,459 tokens equal the native reports (Claude 101,811, Codex 501,648); nothing was counted twice or lost. The total is cumulative over 19 model requests; the largest single request carried 37,213 tokens.
> - **Fixed:** Claude per-request output now comes from the session transcript (the stream carries partial counts); Codex per-request usage and peak context now come from the rollout's `token_usage_record` (lost with ADR-015). Usage summaries lead with non-cache-read tokens, peak request context, cache hit rate and estimated cost; cumulative processed tokens are in the detailed usage. See [the reconciliation](evidence/aep-28-usage-accounting-2026-12-12.md).
>
---

> **SQLite and documentation — 2026-12-12 (PR #168).** Hermetic tests only; no native inference was run.
>
> - **SQLite:** migration 041 moves the context snapshots out of the execution checkpoint into their own column, written only when they change, and drops the write-only `issue_conversation_objectives`. The heartbeat checkpoints every 30 s instead of 5 s, and the WAL is truncated to 4 MiB after a checkpoint. Inventory of all tables and measurements: [SQLite architecture](sqlite-architecture.md).
> - **Removed:** the Codex telemetry profile path, never enabled in production, and with it the orphaned profile directories a failed cleanup could leave. Idle timers of the event writer, the tracing recorder and knowledge playback now stop when there is nothing to do.
> - **Documentation:** V1 documents, superseded analyses and handoffs were removed (git history keeps them); dated reports moved to [evidence](evidence/README.md). The architecture as implemented is in [the system baseline](../architecture/system-baseline.md).
> - **Later the same day:** migration 042 drops `agent_run_snapshots` after a field-level check against the owner database copy (owner-approved); runs are attributed through their participant. A [retention policy](retention-policy.md) is designed; nothing was deleted. The legacy chat runtime stays: the ACP chat does not yet give Claude the per-prompt knowledge directory that the legacy path passes with `--add-dir`.
> - **M2 readiness:** [audit](evidence/m2-readiness-audit-2026-12-12.md) of #192 to #197. A Lead and delegation can sit above `issues.Service` without changing the execution; selective review, new verdicts and escalation without failure need bounded changes inside it. M1 is **not** complete: native acceptance of the simplified runtime and Benchmark V1.1 have not run.
> - **Review of 042 and extensibility:** a participant must now name an existing Team agent (store-level, race-tested); run history survives agent edits and reassignment (new tests). The [M1 extensibility hardening proposal](m1-extensibility-hardening.md) classifies the review findings and the eight runtime constraints, with measurements: `Service.mu` causes 3.9% of lock waiting (the deliberate `worktreeMu` 96%), and the change callback is an idempotent hint over versioned state. It proposes one M1 change (escalation without using up an attempt), awaiting approval.
> - **Director decisions:** H1 approved with conditions and implemented: an escalation (a `BLOCKED:` handoff or a disputed finding) no longer uses up an attempt, it resumes only with the Director's comment, and it keeps its sessions, rounds and spend ([ADR-016](decisions.md)). H2 accepted temporarily: chat usage is tracked in [#199](https://github.com/anvh2/agentic-engineering/issues/199). Retention is approved in principle; nothing is pruned on PR #168. Selective review waits for M2 #195.
> - **Needs the owner:** the retention dry run before any pruning; the ACP chat knowledge gap ([#198](https://github.com/anvh2/agentic-engineering/issues/198)) stays open; the legacy chat runtime that covered it is removed (2026-12-12).
>
---

> **Runtime simplification — 2026-12-12 (PR #168, ADR-015).** Hermetic tests only; no native inference was run.
>
> - **Removed:** persistent native processes (session pool, process credential, retained leases, the `persistentSessions` setting), automatic agent wakes and wake budgets, the reviewer verdict reminder turn, the offline verification executor, and code with no production caller (`internal/store/memory`, `sqlite.DesktopStore`, unused Codex profile recovery).
> - **Kept, with tests:** native session resume (one process per turn, resumed by session ID), worktree leases per run with refusal of a surviving holder, review rounds and findings across Director continuations (#129, #130), budget accounting of session-cumulative Claude reports, history display of earlier `PERSISTENT` and `FALLBACK` runs.
>
---

> **Task entity removed — 2026-12-12 (PR #168, ADR-014).** Hermetic tests only; no native inference was run.
>
> - **Removed:** the one task per objective, with its owner, status, revision and summary, the `update_task` tool, `AssignTask`, `SetTaskVerdict` and the `tasks` table. The issue holds requirements and assignment; the execution and its attempts hold lifecycle.
> - **Kept, with tests:** blocker reporting (a final response starting `BLOCKED:`), the automatic handoff (once per turn, reserved `handoff-` key), the independent review gate, snapshot integrity (approved review ID and unchanged trees), authorization and Director acceptance (`AcceptObjective`, one transaction with settlement).
> - **Kept on purpose:** the objective, which scopes collaboration and authorization.
> - **Migration 040** keeps execution history: the task summary becomes the execution's `submission`; an objective whose task was accepted is settled. It was checked on a copy of the owner database: 56 executions, 219 messages and 95 reviews unchanged, integrity and foreign-key checks clean.
>
---

> **M1 benchmark-driven hardening — 2026-12-12 (PR #168, issues #185 to #191).** Hermetic tests only; no native inference was run for these changes.
>
> - **Simplified (owner decisions):** one worktree per issue and repository, shared by Developer and Reviewer (ADR-012); the Developer's final response is the handoff, without `claim_task` or a handoff turn (ADR-013); the Execution Report page is merged into the Execution tab; Acceptance Criteria is removed (#188).
> - **Fixed:** install advice only when it is needed and can work (#187); a budget stop inside a turn is reported as the budget (#190); the tokens of a Claude turn lost in a crash are recovered as a lower bound (#189, ADR-009).
> - **No change needed:** #191. The two lists that used a criterion ID as row key were removed with #188. Thirteen real executions were opened in a development build without a React key warning.
> - **Approved and implemented:** a watcher process ends the native processes of a crashed application without a restart ([option B](evidence/proposals/crash-process-containment.md), #189).
> - **Held for a separate PR:** Go 1.26.12, which fixes the five standard library findings of the vulnerability scan.
>
---

> **Native M1 acceptance exercises (delegated Lead) — 2026-12-10.** Evidence: [m1-native-acceptance-2026-12-10.md](evidence/m1-native-acceptance-2026-12-10.md).
>
> - **Native PASS (delegated Lead, not the owner's acceptance):** P2 Codex Developer to Claude Reviewer, P3 Direct Chat with both harnesses (Codex cost reported unavailable, not zero), P4 Stop, Retry (same session), Start fresh (new objective, session and worktree) and Request changes to re-review, P5 HARD budget (Claude stops after one request; Codex refused before its first turn).
> - **Fixed, each with a regression test:** an issue with no assignee and no reviewer was refused as one agent in both roles; a stopped Codex turn lost its refused `git add` / `git commit`; Start fresh turned a stale change request into the new Developer's whole task; a change request after handoff cost an extra reminder turn (3 turns to 2, $0.179 to $0.141 in one sample).
> - **P6:** local-commit delivery native PASS in a throwaway repository (the runtime committed the Codex Developer's snapshot on a delivery branch; nothing pushed). Not exercised: push and draft pull request on GitHub. Owner-only items are unchanged: own acceptance, independent code review, `wails build`, #149, the M2 decision.
>
---

> **Runtime optimization (AEP-12 follow-up) — 2026-12-09.** Plan, measurements and verdicts: [runtime-optimization-plan.md](evidence/runtime-optimization-plan.md). Decisions: ADR-009 to ADR-011 in [decisions.md](decisions.md).
>
> - **Fixed (hermetic tests, mutation-checked):** Codex code-mode commands the native stream omits (AEP-12's `git add` / `git commit` exit 128) are recovered from Codex's own session record with source and batch position, and an unreadable record is UNAVAILABLE, never complete; the reviewer gate no longer matches keywords and uses explicit criterion kinds (automated, evidence, manual, conditional); instruction authority is explicit and a task or Director may request a refused Git attempt as a probe; the Codex model and effort are observed from the record; Start fresh is visible beside Retry and review has an explicit Request changes.
> - **Native evidence (two runs through the owner app, same workload):** 2 turns, 1 attempt, 2 sessions and no false gate in both, against 10 turns, 2 attempts and 4 sessions in AEP-12. Processed input fell from 1.82M to 579k (persistent OFF) and 470k (ON), so the **400k target is missed**; the bottleneck is the native harness's own context re-read on every model request (the Codex Developer turn is 354k to 419k of the total), not Agentic Engineering's 2.3k-token bootstrap.
> - **Persistent sessions:** default stays OFF; no attributable benefit was measured.
> - **Not claimed:** full M1 acceptance (P1 to P7 remain the owner's), M2 implementation readiness, local-commit or pull-request delivery in these runs, and any effect of the criterion kinds on untagged criteria beyond the cases tested.
>
---

> **M1 final acceptance — 2026-12-09.** Report: [m1-final-acceptance-2026-12-09.md](evidence/m1-final-acceptance-2026-12-09.md) (PR #154).
>
> - **Verdict:** M1 implementation complete with no FAIL; **M1 is not declared DONE**. Seven owner-run items (P1–P7) remain, because no real native execution of this code exists yet: Codex Developer → Claude Reviewer, Direct Chat, Stop/Retry/Start fresh, budget, delivery and human acceptance.
> - **Fixed (regression tests):** Start fresh no longer leaves the stopped execution on a cancelled objective when the replacement cannot be persisted; a completed persistent Codex turn is no longer reported lost (#148; race not reproduced); a Codex Developer is told its sandbox cannot stage or commit.
> - **Codex sandbox probe (`codex sandbox -P :workspace`, no inference):** the worktree is writable, `git add`/`git commit` are denied at `.git/worktrees/<name>/index.lock`, writes to the canonical checkout, the reviewer worktree and the main `.git` are denied. The sandbox was not widened.
> - **M2:** GO for design and audit; NO-GO for implementation until the owner's Codex Developer and Stop/Retry/Start fresh checks pass.
>
---

> **Native-first milestone audit and stabilization — 2026-12-09.** Report: [native-milestone-audit-2026-12-09.md](evidence/native-milestone-audit-2026-12-09.md).
>
> - **Scope:** NATIVE only; LEAN untouched. No native inference was run. The owner's databases were read only.
> - **Fixed (regression tests failed before the fix):**
>   - Saved Codex skill exclusions can now be listed, removed one by one or cleared in Team, even when skill discovery fails. A Codex save can no longer add an exclusion. Preflight and Chat refusals are unchanged.
>   - A turn whose cumulative usage cannot be derived (a Codex total that went down) is stored `PARTIAL`, not `COMPLETE`.
> - **Verified against stored data:** AEP-11 attempt 2 reconciles: 359,496 tokens and 11 observed requests. It is one observed pair of runs, not a generalized saving.
> - **Gaps that remain:** Codex as Developer has **no native turn** in the owner's store; M2 has no structured developer verification record for the reviewer (owner decision); live Direct Chat, `wails build` on this head, CI and human acceptance are pending. Recommendation: see the report.
>
---

> **Integration acceptance on PR #147 — 2026-12-09.** Evidence: [integration-acceptance-pr147.md](evidence/integration-acceptance-pr147.md).
>
> - **What is combined:** M0.1, M1 (#153) and the Environment Doctor (#152). One launch resolver now serves Working, the configuration preview and direct Chat.
> - **Chat:** it applies a role's Claude skill exclusions through ACP `_meta.claudeCode.options.settings` and refuses Codex exclusions. Verified offline through `claude-agent-acp` 0.115.0.
> - **Fixed defects:**
>   - Chat parity;
>   - the duplicate preview resolver;
>   - padded or long roles failing Working turns;
>   - the stale Wails binding allowlist;
>   - misleading UI text, and Codex exclusions offered in the UI;
>   - criteria cut mid-line;
>   - no Codex MCP discovery (now names only);
>   - gofmt.
> - **Not done:** native acceptance (owner authorization). Plugin management stays deferred.
>
---

> **M1 runtime efficiency — 2026-12-09 (revised after review).** Report: [m1-runtime-efficiency.md](evidence/m1-runtime-efficiency.md); decision: ADR-008; PR #153.
>
> - **Native first.** NATIVE and LEAN both keep every native capability. LEAN/2 only loads the collaboration tools up front on Claude and adds scoped reading guidance. The LEAN/1 automatic disabling of memory, connectors, skills, apps and plugins is removed.
> - **One effective launch configuration.** `agent.ResolveLaunch` combines native defaults, explicit role preferences and the profile, for both preview and execution. Explicit exclusions are enforced on Claude and refused on Codex. Sessions resume only under the same launch fingerprint. PR #152 plugs in through `issues.Config.RolePreferences`.
> - **Orchestration.** The runtime assigns the task and injects the objective (new sessions only) and unread messages, both bounded. Completion takes one step. MCP mutation tools return receipts. Issue constraints take precedence over generic check steps.
> - **Evidence.** Offline payloads were re-measured: LEAN/2's first request is +0.7% for Claude and identical for Codex. The first revision's −20%/−17% came from capability removal and is withdrawn. Composed prompts grow about 3.3 KB per four-turn round. Total processed tokens are an estimated 20–35% lower, an **estimate**. No native inference was run.
>
---

> **Delivery Management and Human–Agent Collaboration handoff — 2026-12-06.** Reports: [delivery-management-handoff.md](evidence/delivery-management-handoff.md) and [human-agent-collaboration-handoff.md](evidence/human-agent-collaboration-handoff.md).
>
> - Delivery Management (issues #102–#105) is implemented end to end: migration 032, four policies, deterministic patch, local commit, push and draft PR, a merge that needs a separate authorization naming the exact reviewed head, separate dependency gates, repository-scoped retry that never starts an agent, restart reconciliation, and the Working UI wired to real data.
> - An issue becomes Done only when its delivery group satisfies the chosen policy. Acceptance without a delivery plan behaves as before.
> - **Evidence:** deterministic Git fixtures with bare remotes, a mocked provider and registry, AgentMock execution tests, lint, typecheck and build. **Not run:** a real GitHub repository, the desktop window, `wails build` and CI on the final head. No native inference was run.
> - Owner acceptance steps are in section 8 of each handoff. M1 is **not** accepted.
>
---

> **Developer–Reviewer loop termination — 2026-12-05.** The owner approved M1–M3 from the termination audit.
>
> - **M1 (disagreement):** the revise prompt lets the assignee dispute a finding with a `DISPUTE:` line in the handoff, giving reasoning and evidence. The review prompts tell the reviewer to withdraw a disputed finding or keep it with evidence, and to block only on defects against the criteria or the applicable standards.
> - **M2 (termination):** a review that rejects the same content (the same Git tree) again ends in `IssueReviewUnresolved`, with no further round, unless the structured verification moved:
>   - a new unresolved criterion means a new finding, so the loop continues;
>   - fewer unresolved criteria means progress, so the loop continues.
>
>   The summary calls the escalation DISPUTED only when the assignee wrote a dispute. Otherwise it is STALLED, reported with any test evidence the assignee added. A retry starts without the earlier rejection.
> - **M3 (summary):** each outcome (IN_REVIEW, FAILED, STOPPED) records one deterministic `summary` Activity entry, keyed and persisted so that neither a retry nor a recovery repeats it. The entry gives the outcome and reason, the rounds, the completed work, passed and unresolved criteria, the findings, both positions, blockers, the Director's next action, and usage with its coverage. No model writes it.
> - **Follow-up:** the runtime read reviews from its in-memory view, which never holds them. As a result, the revise prompt and a new-session re-review never carried the latest findings. They are now read from the stored reviews, and so is the summary; no review or message text is copied into the checkpoint.
> - Both agents are now asked to check the criteria, the applicable on-demand knowledge, the implementation and the evidence before keeping a disputed position. The reviewer gets this rule only when the handoff disputes a finding.
> - The Attempt 3 checklist gains O11: the Activity summary must match the execution.
> - **Evidence:** AgentMock and unit tests only. No native inference was run.
>
---

> **AEP-08 Attempt 2 audit and remediation — 2026-12-05.** Report (Vietnamese): [aep-08-attempt-2-remediation.md](evidence/aep-08-attempt-2-remediation.md); the owner's run report: [AEP-08-attempt-2-report.md](evidence/AEP-08-attempt-2-report.md).
>
> - All 15 findings were independently verified against raw turn logs, the Claude transcript and read-only SQLite/DuckDB.
> - The 7-turn loop came from two sources:
>   - No blocker class existed for evidence only the Director can reach. A Director note was parsed as criterion AC-11, and the follow-up turn asked the reviewer to rerun what it could not reach.
>   - The benchmark mixed runtime criteria with artifact criteria and included a self-referential "verdict is APPROVED" criterion.
> - Fixed in `18b202d`. `OWNER_VERIFICATION` is never established and never actionable. In a criteria list, only list items count.
> - Claude Code 2.1.59 keeps `--append-system-prompt` only for the life of its process. After the 5-minute idle eviction, a resumed turn lost the bootstrap, and its cache missed entirely. Persistent Claude usage was dropped as unverified even though the raw streams prove it is turn-scoped. The real execution total is about 9.52M tokens, not 8.15M.
>   - Fixed in `622ff67`: the stored bootstrap is re-applied on resume, turn-scoped usage is recorded after an exact per-request check, the process route (REUSED or STARTED) is recorded, the Codex usage model is recorded, and token coverage is shown.
> - The `~/AGENTS.md` warning was a false positive. Neither harness loads that file. Discovery now follows each harness's loading rules (`4dd3169`).
> - **Evidence:** AgentMock, unit and protocol-fixture tests only. No native inference was run.
> - **Next:** AEP-08 Attempt 3, under the revised protocol in that report, needs green CI on the exact HEAD, an owner restart of the app (found stopped during this session) and owner authorization. AEP-07 Experiment 2 stays blocked until Attempt 3 passes. M1 is **not** accepted.
>
---

> **M1 engineering and acceptance — 2026-12-05.** Authoritative current report: [pr83-final-audit.md](evidence/pr83-final-audit.md), including the independent review findings F1–F5 (a pre-harness failure keeps a resumable session; eviction concurrency; delta-only re-review for a continued reviewer; provider telemetry redelivered after a restart stored once; Settings copy). Reasoning effort is configured, validated, sent to the harness and recorded as configured/requested/effective; request and tool dedup is exact per turn and bounded (no 512-ID window); native events are decoded once; persistent sessions share one race-tested lifecycle and a declined opt-in is recorded; DuckDB no longer drops request/tool/summary telemetry; native compaction is observed; the AgentMock build compiles again. Experiment 2 instrumentation and a Codex resource-limit policy are prepared in [experiment-2-readiness.md](evidence/experiment-2-readiness.md). No native inference or Experiment 2 was run; persistent modes stay default OFF; production verification stays disconnected. M1 is **not** accepted.

> **PR83 continuation checkpoint — 2026-12-05.** The current code through `2f5ed9b` adds opt-in Codex app-server sessions, precise context states (DuckDB migration 006), and bounded provider UID memory with durable replay dedup. [pr83-final-audit.md](evidence/pr83-final-audit.md) records deterministic evidence and remaining implementation gaps. Persistent modes stay default OFF; production verification stays disconnected. No native inference or Experiment 2 was run. M1 is not accepted.

> **PR83 implementation checkpoint — 2026-12-04.** Acceptance evidence and open boundaries are in [pr83-acceptance.md](evidence/pr83-acceptance.md). The four local Claude commits through `1de64e2` were pushed. An offline verification executor prototype lives in `app/internal/verification`: exact argv approval, pinned worktree HEAD checks, bounded output with SHA-256, toolchain binary digest, timeout/process-group cleanup and durable JSON evidence. It remains disconnected from production pending an owner-approved isolation backend; AgentMock scenarios do not exercise that disconnected executor. The Tracer has a request/tool/cache view with cache efficiency, replay and live refresh for open attempts; missing evidence is UNAVAILABLE. LEAN preserves native skills and configured MCP servers, uses scoped reading guidance, and `read_messages` pages are bounded without dropping evidence. Native behavior and Experiment 2 remain unverified. No native inference was run.
>
> **Current addendum — 2026-12-04, execution efficiency, reliability and observability.** Decisions, status per workstream, capability matrix and what is not done: [efficiency-reliability-observability.md](evidence/efficiency-reliability-observability.md). Experiment 2 is prepared in [experiment-2-readiness.md](evidence/experiment-2-readiness.md) and was **not run**.
>
> - Fixed from the AEP-07 audit: review rounds restart per attempt, the reviewer's own PATH is verified before dispatch, build identity and configured and effective models are recorded.
> - New and opt-in: hard budget enforcement (migration 027) and a lean native profile (migration 028). Both default to the previous behavior.
> - The trace now records each native model request and tool call with derived cache state, and correlates provider telemetry by native session. Whether Claude Code exports `session.id` is unverified.
> - **No native inference was run.** Persistent sessions and a runtime verification engine are designed, not built. Native behavior of everything above stays unverified, and M1 is **not** accepted.
>
---

> **Current addendum — 2026-12-04, project switching and execution preflight (PR #82).**
>
> - AEP-07 failed at `environment.preflight` (34 ms, zero agent turns) in all eight attempts. The persisted evidence kept only the generic catalog message and the span code `FAILED`, so the cause was reproduced against the AEP-07 worktree: the check required `node_modules` inside a fresh worktree, which never has one (the install lives in the source checkout). The earlier `GOTOOLCHAIN=local` probe was a second, independent defect that fails a module needing a newer, already cached toolchain.
> - Preflight now follows the repository: manifests are discovered (depth 3, nested modules and monorepos), Go is resolved the way the agent resolves it (cached toolchain accepted, `GOPROXY=off`, never downloads), a missing install is a warning with a remedy, only manifest-implied tools and `git` are required, other enabled project tools are advisory.
> - A failed preflight is a typed `PreflightError`: the Execution Log records phase, code, requirement, repository, cause and remedy (sanitized), the trace span carries `error_code`, `failed_phase`, `requirement`, `repository` plus failure/remedy events, failed spans are red, and worktrees created by that attempt are removed unless git reports changes.
> - Project scope is taken from the issue's own project on every start and frozen in the execution request; AgentMock tests cover A → B → A, a switch during a running execution, retry after a failed preflight, and zero native inference on failure.
> - **Not done:** the owner application was not restarted, so acceptance results are not on the owner's UI yet. No native inference was run. M1 is **not** fully accepted.
>
---

> **Current addendum — 2026-12-03, M1 final hardening (PR #82).** Evidence index: `docs/v2/m1-final-hardening-evidence.md`.
>
> - Native telemetry ingestion is wired for Claude (authenticated loopback OTLP receiver, normalization, correlation, dedup, bounded async recorder). Codex is deliberately not offered a target. Observability failure degrades, never fails an execution, and the Tracer shows `completeness` and pipeline state.
> - Scenario-driven AgentMock rounds 1 to 9 plus negative controls and a real-DuckDB context-evidence test pass. Context overhead is measured per prompt as metadata only. Counterfactual byte figures are a model, not a saving claim.
> - The DuckDB workflow's `macos-14` job never obtained a runner; it now uses `macos-latest`, pending confirmation by CI. Production `wails build` passed locally and was not launched.
> - **No native inference was run.** N01 to N08 and B01 to B05 native stay unverified; DB-15 and ARC-10 stay open; owner-app acceptance data was not created because it needs the owner to authorize a restart. M1 is **not** fully accepted.
>
---

> **Current addendum — 2026-12-03, Execution Tracer and context efficiency (PR #82).** Details: `docs/v2/m1-context-efficiency-and-tracer.md`.
>
> - The Execution Tracer records through a bounded async recorder, finalizes traces through append-only outcomes (DuckDB migration 005), reconciles unfinalized traces from SQLite at startup and serves them to the Tracer screen through `ExecutionTracer.GetExecutionTrace`. The screen reads persisted data only; unknown usage is null, mock usage is flagged simulated, and the budget is an advisory snapshot.
> - Evidence is **mock, unit and integration**. No native Claude or Codex inference was run, so there is no native token, cost or savings claim, and N01 to N08 plus the native benchmarks are still unverified. M1 is **not** fully accepted.
> - Owner-app AgentMock acceptance is blocked: the owner's `wails dev` binary has no mock harness. The same scenarios ran in an isolated instance (own data dir and port).
> - Codex profile orphan removal exists but is intentionally not wired to startup until native child liveness can be established.
>
---

> **Current addendum — 2026-12-02, native acceptance started and handed off.** First native run (N01, Claude Developer → Codex Reviewer, in the owner's own app) produced a real autonomous review and revision, and exposed a runtime defect (an approval leaving criteria unestablished failed the issue at once); fixed in `08a273e`. DB-19 and DB-20 are implemented (migration 026). Remaining work, the state of the owner's app and the exact next steps were in a handoff that was removed with the 2026-12-12 documentation cleanup (git history keeps it). M1 is **not** accepted.
>
---

> **Current addendum — 2026-12-02, M1 acceptance pass (PR #82).** Knowledge roles now import from the manifest into SQLite (migration 024) and the execution context injects role text once; Accept is idempotent (DB-05); new end-to-end scenarios cover a clean install, concurrent executions and persistence under concurrent streams. Static gates pass: golangci-lint v2.15.0, `govulncheck -tags desktop`, Gitleaks v8.30.1, `go vet` with the `integration` and `nativeacceptance` tags. Authenticated native runs (M1-20 to M1-23) are **not** run and M1 is **not** accepted. A second pass added a scripted-agent run of the real desktop app (`app/tests/ui`, 46 checks), configurable deadlines and download quota, runner-level redaction and migration 025. See [the checklist](evidence/m1-runtime-hardening.md#2026-12-02-acceptance-pass-agentmock-no-native-inference).
>
---

> **Current addendum — 2026-12-01, M1 audit and hardening (PR #82).** All M1 items were re-audited against source and tests. M1-01 to M1-18 are implemented with automated evidence; M1-19 and M1-22/23 are partial, and M1-20/21 are unverified. **M1 is not accepted:** authenticated native end-to-end runs and Director acceptance are still required. See [the checklist](evidence/m1-runtime-hardening.md) for evidence and fixed findings and [the runbook](m1-acceptance-runbook.md) for the acceptance scenario. No native inference was run in this pass.
>
---

> **Current addendum — 2026-11-29, standards refactor.** The V2 application remains actively developed, not legacy.
>
> - Extracted knowledge manifest loading, applicability, selection, materialization and bounded Git access into `app/internal/knowledge`; Wails bindings remain DTO façades.
> - Propagated random-ID and stored-timestamp failures, checked SQL row closure, batched usage reads instead of issuing one query per turn, and made SQLite pool/lock-wait bounds configurable.
> - Joined native process cancellation watchers and the embedded MCP serving goroutine. Issue shutdown now tracks workers without starting an unowned waiter. ACP adapter shutdown reports cleanup errors.
> - Default tests are hermetic. Tests that bind the loopback MCP endpoint use the `integration` build tag and run separately in CI.
> - Added a pinned golangci-lint configuration plus CI vulnerability and secret scans. Local evidence from this change: `go test ./...`, `go test -race ./...`, `go vet ./...`, `go build ./...` and `golangci-lint run --timeout=5m ./...` pass. Frontend typecheck/build pass.
> - Integration tests compile with their tag, but the sandbox blocks loopback listener creation. The desktop-tag Go build reaches the linker and fails on `_OBJC_CLASS_$_UTType`; native packaging and authenticated E2E remain unverified.
> - The configured `govulncheck` and Gitleaks scans were not run locally: this sandbox cannot resolve `proxy.golang.org` to download their pinned tools. CI has not yet run on this change, so its scan results are pending.
>
---

> **Current addendum — 2026-11-28, Agentic Engineering v2 Knowledge Runtime (draft PR #77).** The [November 26 report](evidence/progress-checkpoint-2026-11-26.md) is a historical checkpoint, not the current stop-work directive. Engineering Director has authorized continuation on Knowledge Runtime.
>
> - Source of truth: `anvh2/engineering-knowledge/main` v1.0.0, including document-level `status`, `roles`, `languages`, and `load` applicability. The pack being approved does not approve its draft entries.
> - Implemented in `app/`: Go selector + 24 KB bootstrap body cap; agent role/language and direct on-demand assignments; run-scoped local knowledge materialization; native CLI execution events; provider-reported usage parsing; Team Graph/Timeline/Context from actual emitted events rather than a timer.
> - Standards baseline: V2 app code is **actively maintained, not legacy**. Existing code touched by this work is refactored to meet engineering-knowledge standards; no GEN-06 legacy exemption.
> - Usage: Claude `result.modelUsage` invocation totals are preferred over partial `result.usage`. Codex `turn.completed.usage` is reported separately, with cached input included in input. Byte-based context estimates are explicitly not provider usage.
> - **Still not verified:** actual native Claude/Codex document reads on an authenticated macOS desktop, app-level E2E, per-document read telemetry, trace persistence, and session resume. A knowledge file marked available must not be marked read without native evidence.
> - Verification: GitHub Actions on PR #77 exercise frontend typecheck/build, Go vet, race tests and build. Consult the latest run before claiming current-head success. No merge into master has been performed.
>
---
