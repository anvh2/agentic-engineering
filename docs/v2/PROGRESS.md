> **Current review contract — issue #188 (owner scope change 2026-12-11).** Acceptance Criteria is removed as a separate field and runtime feature. The issue description carries all requirements. The independent reviewer chooses its checks and records APPROVED or CHANGES_REQUESTED with free-text verification; the runtime does not parse or match that text. Snapshot identity, stale worktree detection, authorization, attempt isolation, review/turn limits, budgets, delivery checks and Director acceptance remain enforced. A second rejection of unchanged content escalates to the Director. Migration 038 preserves old criteria verbatim in descriptions, including frozen requests and objectives of resumable executions; review records and historical evidence remain unchanged. See [the removal contract](acceptance-criteria-removal.md). Older entries below describe their dated implementation state.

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
> - **Approved and implemented:** a watcher process ends the native processes of a crashed application without a restart ([option B](proposals/crash-process-containment.md), #189).
> - **Held for a separate PR:** Go 1.26.12, which fixes the five standard library findings of the vulnerability scan.
>
---

> **Native M1 acceptance exercises (delegated Lead) — 2026-12-10.** Evidence: [m1-native-acceptance-2026-12-10.md](m1-native-acceptance-2026-12-10.md).
>
> - **Native PASS (delegated Lead, not the owner's acceptance):** P2 Codex Developer to Claude Reviewer, P3 Direct Chat with both harnesses (Codex cost reported unavailable, not zero), P4 Stop, Retry (same session), Start fresh (new objective, session and worktree) and Request changes to re-review, P5 HARD budget (Claude stops after one request; Codex refused before its first turn).
> - **Fixed, each with a regression test:** an issue with no assignee and no reviewer was refused as one agent in both roles; a stopped Codex turn lost its refused `git add` / `git commit`; Start fresh turned a stale change request into the new Developer's whole task; a change request after handoff cost an extra reminder turn (3 turns to 2, $0.179 to $0.141 in one sample).
> - **P6:** local-commit delivery native PASS in a throwaway repository (the runtime committed the Codex Developer's snapshot on a delivery branch; nothing pushed). Not exercised: push and draft pull request on GitHub. Owner-only items are unchanged: own acceptance, independent code review, `wails build`, #149, the M2 decision.
>
---

> **Runtime optimization (AEP-12 follow-up) — 2026-12-09.** Plan, measurements and verdicts: [runtime-optimization-plan.md](runtime-optimization-plan.md). Decisions: ADR-009 to ADR-011 in [decisions.md](decisions.md).
>
> - **Fixed (hermetic tests, mutation-checked):** Codex code-mode commands the native stream omits (AEP-12's `git add` / `git commit` exit 128) are recovered from Codex's own session record with source and batch position, and an unreadable record is UNAVAILABLE, never complete; the reviewer gate no longer matches keywords and uses explicit criterion kinds (automated, evidence, manual, conditional); instruction authority is explicit and a task or Director may request a refused Git attempt as a probe; the Codex model and effort are observed from the record; Start fresh is visible beside Retry and review has an explicit Request changes.
> - **Native evidence (two runs through the owner app, same workload):** 2 turns, 1 attempt, 2 sessions and no false gate in both, against 10 turns, 2 attempts and 4 sessions in AEP-12. Processed input fell from 1.82M to 579k (persistent OFF) and 470k (ON), so the **400k target is missed**; the bottleneck is the native harness's own context re-read on every model request (the Codex Developer turn is 354k to 419k of the total), not Agentic Engineering's 2.3k-token bootstrap.
> - **Persistent sessions:** default stays OFF; no attributable benefit was measured.
> - **Not claimed:** full M1 acceptance (P1 to P7 remain the owner's), M2 implementation readiness, local-commit or pull-request delivery in these runs, and any effect of the criterion kinds on untagged criteria beyond the cases tested.
>
---

> **M1 final acceptance — 2026-12-09.** Report: [m1-final-acceptance-2026-12-09.md](m1-final-acceptance-2026-12-09.md) (PR #154).
>
> - **Verdict:** M1 implementation complete with no FAIL; **M1 is not declared DONE**. Seven owner-run items (P1–P7) remain, because no real native execution of this code exists yet: Codex Developer → Claude Reviewer, Direct Chat, Stop/Retry/Start fresh, budget, delivery and human acceptance.
> - **Fixed (regression tests):** Start fresh no longer leaves the stopped execution on a cancelled objective when the replacement cannot be persisted; a completed persistent Codex turn is no longer reported lost (#148; race not reproduced); a Codex Developer is told its sandbox cannot stage or commit.
> - **Codex sandbox probe (`codex sandbox -P :workspace`, no inference):** the worktree is writable, `git add`/`git commit` are denied at `.git/worktrees/<name>/index.lock`, writes to the canonical checkout, the reviewer worktree and the main `.git` are denied. The sandbox was not widened.
> - **M2:** GO for design and audit; NO-GO for implementation until the owner's Codex Developer and Stop/Retry/Start fresh checks pass.
>
---

> **Native-first milestone audit and stabilization — 2026-12-09.** Report: [native-milestone-audit-2026-12-09.md](native-milestone-audit-2026-12-09.md).
>
> - **Scope:** NATIVE only; LEAN untouched. No native inference was run. The owner's databases were read only.
> - **Fixed (regression tests failed before the fix):**
>   - Saved Codex skill exclusions can now be listed, removed one by one or cleared in Team, even when skill discovery fails. A Codex save can no longer add an exclusion. Preflight and Chat refusals are unchanged.
>   - A turn whose cumulative usage cannot be derived (a Codex total that went down) is stored `PARTIAL`, not `COMPLETE`.
> - **Verified against stored data:** AEP-11 attempt 2 reconciles: 359,496 tokens and 11 observed requests. It is one observed pair of runs, not a generalized saving.
> - **Gaps that remain:** Codex as Developer has **no native turn** in the owner's store; M2 has no structured developer verification record for the reviewer (owner decision); live Direct Chat, `wails build` on this head, CI and human acceptance are pending. Recommendation: see the report.
>
---

> **Integration acceptance on PR #147 — 2026-12-09.** Evidence: [integration-acceptance-pr147.md](integration-acceptance-pr147.md).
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

> **M1 runtime efficiency — 2026-12-09 (revised after review).** Report: [m1-runtime-efficiency.md](m1-runtime-efficiency.md); decision: ADR-008; PR #153.
>
> - **Native first.** NATIVE and LEAN both keep every native capability. LEAN/2 only loads the collaboration tools up front on Claude and adds scoped reading guidance. The LEAN/1 automatic disabling of memory, connectors, skills, apps and plugins is removed.
> - **One effective launch configuration.** `agent.ResolveLaunch` combines native defaults, explicit role preferences and the profile, for both preview and execution. Explicit exclusions are enforced on Claude and refused on Codex. Sessions resume only under the same launch fingerprint. PR #152 plugs in through `issues.Config.RolePreferences`.
> - **Orchestration.** The runtime assigns the task and injects the objective (new sessions only) and unread messages, both bounded. Completion takes one step. MCP mutation tools return receipts. Issue constraints take precedence over generic check steps.
> - **Evidence.** Offline payloads were re-measured: LEAN/2's first request is +0.7% for Claude and identical for Codex. The first revision's −20%/−17% came from capability removal and is withdrawn. Composed prompts grow about 3.3 KB per four-turn round. Total processed tokens are an estimated 20–35% lower, an **estimate**. No native inference was run.
>
---

> **Delivery Management and Human–Agent Collaboration handoff — 2026-12-06.** Reports: [delivery-management-handoff.md](delivery-management-handoff.md) and [human-agent-collaboration-handoff.md](human-agent-collaboration-handoff.md).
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

> **AEP-08 Attempt 2 audit and remediation — 2026-12-05.** Report (Vietnamese): [aep-08-attempt-2-remediation.md](aep-08-attempt-2-remediation.md); the owner's run report: [AEP-08-attempt-2-report.md](AEP-08-attempt-2-report.md).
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

> **M1 engineering and acceptance — 2026-12-05.** Authoritative current report: [pr83-final-audit.md](pr83-final-audit.md), including the independent review findings F1–F5 (a pre-harness failure keeps a resumable session; eviction concurrency; delta-only re-review for a continued reviewer; provider telemetry redelivered after a restart stored once; Settings copy). Reasoning effort is configured, validated, sent to the harness and recorded as configured/requested/effective; request and tool dedup is exact per turn and bounded (no 512-ID window); native events are decoded once; persistent sessions share one race-tested lifecycle and a declined opt-in is recorded; DuckDB no longer drops request/tool/summary telemetry; native compaction is observed; the AgentMock build compiles again. Experiment 2 instrumentation and a Codex resource-limit policy are prepared in [experiment-2-readiness.md](experiment-2-readiness.md). No native inference or Experiment 2 was run; persistent modes stay default OFF; production verification stays disconnected. M1 is **not** accepted.

> **PR83 continuation checkpoint — 2026-12-05.** The current code through `2f5ed9b` adds opt-in Codex app-server sessions, precise context states (DuckDB migration 006), and bounded provider UID memory with durable replay dedup. [pr83-final-audit.md](pr83-final-audit.md) records deterministic evidence and remaining implementation gaps. Persistent modes stay default OFF; production verification stays disconnected. No native inference or Experiment 2 was run. M1 is not accepted.

> **PR83 implementation checkpoint — 2026-12-04.** Acceptance evidence and open boundaries are in [pr83-acceptance.md](pr83-acceptance.md). The four local Claude commits through `1de64e2` were pushed. An offline verification executor prototype lives in `app/internal/verification`: exact argv approval, pinned worktree HEAD checks, bounded output with SHA-256, toolchain binary digest, timeout/process-group cleanup and durable JSON evidence. It remains disconnected from production pending an owner-approved isolation backend; AgentMock scenarios do not exercise that disconnected executor. The Tracer has a request/tool/cache view with cache efficiency, replay and live refresh for open attempts; missing evidence is UNAVAILABLE. LEAN preserves native skills and configured MCP servers, uses scoped reading guidance, and `read_messages` pages are bounded without dropping evidence. Native behavior and Experiment 2 remain unverified. No native inference was run.
>
> **Current addendum — 2026-12-04, execution efficiency, reliability and observability.** Decisions, status per workstream, capability matrix and what is not done: [efficiency-reliability-observability.md](efficiency-reliability-observability.md). Experiment 2 is prepared in [experiment-2-readiness.md](experiment-2-readiness.md) and was **not run**.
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

> **Current addendum — 2026-12-02, native acceptance started and handed off.** First native run (N01, Claude Developer → Codex Reviewer, in the owner's own app) produced a real autonomous review and revision, and exposed a runtime defect (an approval leaving criteria unestablished failed the issue at once); fixed in `08a273e`. DB-19 and DB-20 are implemented (migration 026). Remaining work, the state of the owner's app and the exact next steps are in [handoff-m1-final-to-codex.md](handoff-m1-final-to-codex.md). M1 is **not** accepted.
>
---

> **Current addendum — 2026-12-02, M1 acceptance pass (PR #82).** Knowledge roles now import from the manifest into SQLite (migration 024) and the execution context injects role text once; Accept is idempotent (DB-05); new end-to-end scenarios cover a clean install, concurrent executions and persistence under concurrent streams. Static gates pass: golangci-lint v2.15.0, `govulncheck -tags desktop`, Gitleaks v8.30.1, `go vet` with the `integration` and `nativeacceptance` tags. Authenticated native runs (M1-20 to M1-23) are **not** run and M1 is **not** accepted. A second pass added a scripted-agent run of the real desktop app (`app/tests/ui`, 46 checks), configurable deadlines and download quota, runner-level redaction and migration 025. See [the checklist](m1-runtime-hardening.md#2026-12-02-acceptance-pass-agentmock-no-native-inference).
>
---

> **Current addendum — 2026-12-01, M1 audit and hardening (PR #82).** All M1 items were re-audited against source and tests. M1-01 to M1-18 are implemented with automated evidence; M1-19 and M1-22/23 are partial, and M1-20/21 are unverified. **M1 is not accepted:** authenticated native end-to-end runs and Director acceptance are still required. See [the checklist](m1-runtime-hardening.md) for evidence and fixed findings and [the runbook](m1-acceptance-runbook.md) for the acceptance scenario. No native inference was run in this pass.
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

> **Current addendum — 2026-11-28, Agentic Engineering v2 Knowledge Runtime (draft PR #77).** The November 26 report below is a historical checkpoint, not the current stop-work directive. Engineering Director has authorized continuation on Knowledge Runtime.
>
> - Source of truth: `anvh2/engineering-knowledge/main` v1.0.0, including document-level `status`, `roles`, `languages`, and `load` applicability. The pack being approved does not approve its draft entries.
> - Implemented in `app/`: Go selector + 24 KB bootstrap body cap; agent role/language and direct on-demand assignments; run-scoped local knowledge materialization; native CLI execution events; provider-reported usage parsing; Team Graph/Timeline/Context from actual emitted events rather than a timer.
> - Standards baseline: V2 app code is **actively maintained, not legacy**. Existing code touched by this work is refactored to meet engineering-knowledge standards; no GEN-06 legacy exemption.
> - Usage: Claude `result.modelUsage` invocation totals are preferred over partial `result.usage`. Codex `turn.completed.usage` is reported separately, with cached input included in input. Byte-based context estimates are explicitly not provider usage.
> - **Still not verified:** actual native Claude/Codex document reads on an authenticated macOS desktop, app-level E2E, per-document read telemetry, trace persistence, and session resume. A knowledge file marked available must not be marked read without native evidence.
> - Verification: GitHub Actions on PR #77 exercise frontend typecheck/build, Go vet, race tests and build. Consult the latest run before claiming current-head success. No merge into master has been performed.
>
---

# Agentic Engineering V2 — Progress Report

- **Author:** Claude Code (Opus 5.5), current implementation lead after Codex's handoff (2026-11-26 16:13 UTC).
- **Written:** 2026-11-26, about 17:00 UTC.
- **Status:** consolidation checkpoint. Implementation and investigation are **paused at the Director's request**,
  pending approval.
- **Audience:** the Engineering Director, and any agent resuming the work.

This report distinguishes four kinds of evidence:
- **Verified**: run here, with its output inspected.
- **Advertised**: from CLI help, schema or documentation, not exercised.
- **Historical**: V1 records, not re-run.
- **Environment-blocked**: could not run in the environment that tried it.

Nothing below claims V2 works end to end. **No native agent has yet collaborated through the V2 application itself.**

## 1. Where the code is

| Item | Value |
| --- | --- |
| PR | #76 `feat/v2-desktop-app` (draft). The integration of this checkpoint is pushed there as a merge commit. |
| PR #76 head before integration | `75a45de` (UI refactor plus native CLI discovery). Then `7dae341` (Codex stderr auth detection, harness test console, native chat page), pushed during integration and merged in `28bf6dd`. All PR commits are preserved. |
| Consolidated V2 backend branch | `v2/m1-integration` = `claude/v2-core` (fast-forwarded) at `549a4c3` |
| Claude commits | `52cddde` storage, core, evidence and review; `f1481ed` launcher, live-turn fencing, fixture |
| Codex commit | `6cc2ec8`: an import of Codex's **uncommitted** worktree, byte-verified against its handoff manifest (16 files, archive sha256 `c7f0b45e…2c7f59`). Codex's worktree was not modified and still holds its uncommitted files. |
| Merges | `e698a88` (claude/v2-core), `549a4c3` (codex import, conflicts resolved and explained in the message), then the PR #76 integration merge |
| Worktrees (all kept) | `.worktrees/v2-claude`, `.worktrees/v2-codex` (Codex, untouched), `.worktrees/v2-codex-import`, `.worktrees/v2-m1`, `.worktrees/v2-pr76` |
| Canonical checkout | Not modified. It holds the Director's uncommitted Wails build artifacts and a running app. |

Repository rules respected: no master merge, no force-push, no deleted worktrees, no discarded changes, no global CLI
configuration changes, and V1 source and data untouched.

## 2. Architecture as built

One Go process: the Wails UI, the core, SQLite and an embedded MCP endpoint. Native CLIs run as separate processes,
**one process per turn**. Continuity between turns is the native session id, so no child process outlives its turn.

```
Wails UI ──bindings──▶ app (AgentConnection → agentdiscovery)        [PR #76]
                       core.Service ◀── direct calls ── mcp handler  [V2 backend]
                          │                  ▲ bearer (per turn)
                          ▼                  │ Streamable HTTP, stateless JSON, 127.0.0.1:<ephemeral>
                       storage (SQLite)    claude -p / codex exec   ◀── agent.RunProcess (clean env, own pgid)
```

| Package | Owner | State | Purpose |
| --- | --- | --- | --- |
| `internal/storage` | Claude | done (M1 scope) | modernc SQLite (pure Go), WAL, foreign keys, `BEGIN IMMEDIATE`, embedded forward-only migrations, refuses a newer schema, `VACUUM INTO` snapshot before migrating |
| `internal/core` | Claude | done (M1 scope) | Projects, objectives, participants. Messages: durable sequence, read cursor, idempotency. Tasks: CAS claims, owner updates, trusted verdicts. Turns: DB-enforced single flight, per-turn hashed tokens, opt-in wake budget, usage rows, crash recovery. |
| `internal/core/coretest` | Claude | done | Exported fixture for end-to-end tests |
| `internal/mcp` | Codex | done, with open findings | Official Go MCP SDK v1.8.0. Stateless JSON. Exact Host, Origin refused, auth before protocol, bounded body, concurrency and time. Five tools. Error redaction. |
| `internal/agent` (contract, launcher) | Claude | done | `Adapter` contract; `CleanEnv` (allowlist plus resolved PATH); `RunProcess` (stdin prompt, process group, SIGINT then SIGKILL, bounded lines) |
| `internal/agent/codex.go` | Codex | **partial** | Argument builder and stream parser done; `Run` not implemented |
| `internal/agent/claude.go` | Claude | **not started** | |
| `internal/agentdiscovery`, `app/agent_connection.go` | PR #76 | present | Binary discovery, version and login probe, exposed to the UI |
| Wake coordinator, turn runner, desktop bindings to core | — | **not started** | |

Agent tools (MCP): `send_message`, `read_messages`, `get_objective`, `update_task`, `submit_review` (ADR-013). Agents can never
mint sessions, grant permissions, or set a task `accepted` or `rejected`. Only the trusted core API
(`SetTaskVerdict`) does that, after independent verification. This is the **human acceptance boundary**.

## 3. Milestones

| Milestone | Status | Evidence / what is missing |
| --- | --- | --- |
| M0 Discovery and review | **Done** | Codex analysis, Claude independent review (F1–F14), reconciliation, ADR candidates (`decisions.md`), acceptance matrix |
| M1 Collaboration vertical slice | **~55%** | Storage, core, MCP and launcher are done and tested. **Missing:** Claude adapter, Codex `Run`, turn runner, a core-backed MCP test over a real socket, live two-agent run through V2, dogfood migration off the bootstrap directory |
| M2 Collaborative engineering | Not started | Gated on F4 (headless permissions), compaction survival, live cancellation |
| M3 Desktop integration | Not started | PR #76 UI and discovery exist; no bindings to core yet; UI data is still demo |
| M4 Distribution and dogfooding | Not started | No `wails build`/DMG evidence from this checkpoint (§5) |

Acceptance-matrix rows (`acceptance-matrix.md`):
- **Passed by unit or integration test:** F01–F05.
- **Passed against a fake core only:** F06–F07. Real-core and real-socket tests are pending.
- **Not done:** F08–F10.
- **Partial:** N01–N05 (launcher only).
- **Not started:** V, U, D, E.

## 4. Verified native capabilities

Full tables are in `claude-native-evidence.md` (E1–E11, Claude) and `native-capability-evidence.md` (Codex). Probes
used Haiku and low-effort Codex. The provider-reported API-equivalent estimate was well under $0.10 in total.

| Capability | Claude Code 2.1.332 | Codex 0.161.0 | Kind |
| --- | --- | --- | --- |
| Local Streamable HTTP MCP with bearer token from environment | yes (`headers` + `${AE_TOKEN}`) | yes (`bearer_token_env_var`) | Verified |
| Stateless + JSONResponse server | yes (2.1.332 and 2.1.59; 2.1.59 tolerates a 405 on GET) | yes | Verified |
| Headless MCP tool calls | needs `--allowedTools mcp__<server>__*` | **refused by default and exits 0**; needs `mcp_servers.<name>.default_tools_approval_mode="approve"` | Verified |
| Wake an idle session with a new turn | `-p --resume <id> "<msg>"`, same id | `exec … resume <id> "<msg>"`, same thread id | Verified |
| MCP config persists across resume | **no**; must be re-passed every turn | per invocation | Verified |
| Role bootstrap persists across resume | yes (`--append-system-prompt`; secret never printed) | yes (`developer_instructions`) | Verified |
| Native login with a clean `env -i` launchd PATH | yes (keychain, `apiKeySource: none`) | yes (native binary) | Verified |
| npm Codex shim under launchd PATH | n/a | **fails**: `env: node: No such file or directory` | Verified |
| Parent harness env leaks to children | yes: `CLAUDE_CODE_SESSION_ID`, `CLAUDE_CODE_MESSAGING_TOKEN`, … | — | Verified (fixed by `CleanEnv`) |
| Resume of a thread with zero turns | — | fails, "no rollout found" | Verified (Codex, app-server) |
| Options placed before `resume` | — | parse; after `resume` they are rejected | Verified (no inference) |
| Sandbox and cwd applied to a resumed thread | — | unknown | Not tested |
| Context survival after compaction | unknown | unknown | Not tested |
| Unattended Bash/edit permissions in headless mode | unknown | `workspace-write` is advertised (network off) | Advertised / open (F4) |
| Codex app-server (approvals, interrupt, token notifications) | — | initialize, thread/start and mcpServerStatus/list succeed with isolated home | Verified no-inference; turns untested |

### Usage semantics (verified from raw streams)

- **Claude:**
  - `input_tokens` excludes cache tokens.
  - **The invocation total is `result.modelUsage[model]`, not `result.usage`.** In one run `result.usage.output_tokens`
    was 182 while `modelUsage.outputTokens` was 452 and `cacheReadInputTokens` was 201,441 versus 101,693.
  - `modelUsage` reconciles with `total_cost_usd` and includes API calls absent from `result.usage`.
  - `total_cost_usd` is an API-equivalent estimate. Under subscription login it is not a bill.
- **Codex:**
  - `input_tokens` **includes** `cached_input_tokens`, so uncached input = input − cached.
  - This is proven only for `cache_write_input_tokens = 0`.
  - No cost is reported.
- **Native context floor on a trivial turn:**
  - Claude: about 33k tokens.
  - Codex: about 55–63k tokens.
  - A wake re-reads the whole history (cached): Claude about 100k cache reads, Codex 63.7k → 90.3k input.
  - So wakes must be batched and coalesced, never one per message.

## 5. Quality gates on the integrated tree (this checkpoint)

Run in `.worktrees/v2-pr76` on the PR #76 head merged with `claude/v2-core`, darwin/arm64, 2026-11-26.

| Gate | Command | Result |
| --- | --- | --- |
| Go toolchain | `GOTOOLCHAIN=local go version` | go1.25.10 |
| gofmt (V2 packages) | `gofmt -l internal/{core,storage,agent,mcp}` | clean |
| gofmt (PR #76 Go files) | `gofmt -l internal/agentdiscovery *.go` | 4 files unformatted; left unchanged (debt T1) |
| Go build | `go build ./...` | pass |
| Go vet | `go vet ./...` | pass |
| Go tests | `go test -race -count=1 ./...` | pass: core 14, storage 3, agent 15, mcp 6, agentdiscovery 3 test functions |
| Frontend | `npm install && npm run typecheck && npm run build` in `app/frontend` | pass (vite 6; dist 25 kB JS) |
| Root typecheck | `npm ci && npm run typecheck` | pass |
| Root V1 tests | `npm test` | partial, not awaited by the Director's decision; see §5.1 |
| `wails build` / app launch / DMG | — | **not run at this checkpoint** |

### 5.1 Root V1 test suite

**Not awaited to completion, by the Engineering Director's decision** ("V1 is code to be discarded; push"). At push
time (2026-11-26 16:35 UTC) `npm test` had run for 14 min 26 s: 630 top-level test files reported `ok`, 0
`not ok`, and no suite summary yet. This is a partial result, not a pass. The merge changes no file outside
`app/` and `docs/v2/`, so V1 source is byte-identical to the PR #76 head.

Historical, for comparison: inside Codex's sandbox the same suite reported 1609 tests (1273 pass, 288 fail,
47 cancelled, 1 skip). Codex attributes most failures to loopback-listen and nested-sandbox EPERM
(environment-blocked). They were not individually triaged.

## 6. Review findings still open

The full reviews are in `claude-review.md` (F1–F14), `.workdir/v2-bootstrap/claude-code-review-1.md` (C1–C7), and
the Codex handoff findings (H1–H6). Resolved items: F1, F3, F5, F8, F10, F12 by design or code; H1 by `f1481ed`,
in-transaction live-turn check.

| ID | Severity | Area | Open finding | Planned fix |
| --- | --- | --- | --- | --- |
| C1 | High | Codex adapter | Any failed item, including a red `command_execution`, counts as a tool failure and fails the turn | Count only failed `agentic_engineering` MCP calls; treat an approval refusal as a native error; `Run` errors only when there is no usable result |
| H3 | Medium | core | `RecordNativeSessionID` is not fenced by a running turn, and `FinishTurn` records the id before its terminal-state check | Fence it, and move the id into the finish transaction |
| H5 | Medium | runner | A missing native session ("no rollout found" / no Claude transcript) is not handled | Detect it, then fail the session, start a new one with bootstrap and a focused handoff (once) |
| C2/H4 | Medium | MCP contract | MCP rejects `after < 0`, but core offers `AfterUnread`; omitting `after` rereads all history | `after` becomes optional; absent means unread; explicit replay still works; add tests |
| C3 | Medium | MCP errors | CAS detail ("revision is 4") is stripped | Core returns an explicit `PublicError` for agent-safe detail; everything else stays redacted (keeps Codex's redaction test) |
| C4 | Medium | Codex adapter | Non-fatal `error` events become a generic failure and lose their message | Keep a redacted, truncated message; only `turn.failed` is fatal |
| H6 | Medium | usage | Codex uncached = input − cached is unproven when cache writes are nonzero | Store uncached as unknown when `cache_write > 0` |
| H2 | Low | core | A turn with collaboration-tool failures is recorded `succeeded` | Decided: keep the failure count; the C1 approval-refusal path marks it failed |
| N1 | Medium | core | `requireLiveTurn` does not re-check token expiry; `GetObjective` has no stale check | Add both |
| N2 | Medium | Claude usage | The adapter must use `modelUsage` (per model) for totals | Implement in `claude.go` |
| F4 | High, decision | permissions | Headless native permission model for edits and Bash | Experiment first (Claude `acceptEdits` plus native sandbox settings; Codex `workspace-write`, network off); then a Director decision (§8) |
| F9 | Medium | context | Compaction survival is unproven | Experiment before M2 |
| C5 | Medium | Codex | Sandbox and cwd on resumed threads are unproven | Live test in the first two-agent run |

## 7. Technical debt

1. T1: PR #76 Go files are not gofmt-formatted.
2. T2: Two candidate-path lists exist (`agentdiscovery.candidates`, `agent.ResolvedPATH`); converge them on one.
3. T3: `agentdiscovery.probe` runs with the full inherited environment (E10) and picks the first `LookPath` hit. In a
   GUI app that is Homebrew's stale Claude 2.1.59 while 2.1.332 is installed. It records no realpath. The launcher
   should take its `Binary` from discovery, which must record realpath and version.
4. T4: `go mod tidy` without `GOTOOLCHAIN=local` silently downloaded go1.26.0 earlier. Build scripts must pin it, or
   `go.mod` should get a `toolchain` line.
5. T5: `app/frontend` has no committed lockfile, and `tsconfig` has `strict: false`.
6. T6: The UI renders demo data only, from localStorage. It must stay visibly separate from real execution data.
7. T7: Docs overlap: `claude-review.md` and `reviews/claude-analysis-review.md` both exist (kept for provenance).
   `decisions.md` needs a consolidated ADR pass after the M1 run.
8. T8: Raw native streams are planned as per-turn log files (`turns.log_path`), but no writer exists yet. Retention
   and redaction are undefined.
9. T9: The bootstrap directory is still the live coordination channel. Codex is stopped, so no MCP dogfooding has
   happened.

## 8. Blockers and decisions that need the Director

| # | Decision | Recommendation |
| --- | --- | --- |
| D1 | Headless permission policy for app-launched agents (F4) | Native-only mechanisms, scoped to the session's worktree. Codex `workspace-write` with no network by default. Claude permission mode chosen after the experiment. Never bypass flags. |
| D2 | Default automatic wake budget | 0 (disabled) is implemented. The Director sets a budget per objective. |
| D3 | Packaged data directory | Dev: `<worktree>/.workdir/v2/`. Packaged: `~/Library/Application Support/Agentic Engineering/`. `AE_DATA_DIR` overrides. |
| D4 | Which Claude binary the app uses when several exist | Show all; default to the newest version; allow an explicit choice. |
| D5 | Signing, notarization and update channel | Open (charter §12); not needed until M4 |

None of these blocks finishing M1's message slice except D2, which is already conservatively defaulted.

## 9. Recommended next steps (in order, after approval)

1. Fix C1, H3, C2/H4, C3, C4, H6 and N1, each with a test. These are small and local to existing files.
2. Implement `claude.go` (stream-json parsing with `modelUsage`) and Codex `Run` on `RunProcess` with stdin prompts.
   Add a minimal turn runner in core: `BeginTurn` → `Adapter.Run` → log file → `FinishTurn`, with missing-session
   fallback (H5).
3. Add a core-backed MCP test over a real loopback socket (`mcp.Start` + `coretest`), plus `var _ Core = (*core.Service)(nil)`.
4. Run the first **live two-agent exchange through V2** (gated by `AE_LIVE=1`, Haiku / low effort, run by Claude):
   - Claude and Codex read the objective.
   - Each claims a different task.
   - They exchange a message, with usage recorded.
   - Then restart, recover, and resume; this also covers C5.
   This is the M1 exit evidence.
5. Wake coordinator: single flight, coalescing, notice-only prompts, opt-in budget. Then the F4 and compaction
   experiments.
6. Migrate collaboration from `.workdir/v2-bootstrap/` to V2 MCP (dogfooding); retire the bootstrap directory.
7. M3: Wails bindings from the existing PR #76 pages to core (projects, objectives, collaboration, sessions, usage),
   replacing demo data page by page. Reuse `agentdiscovery` for Settings and the launcher.
8. M4: `wails build`, a clean-user launch on Apple Silicon, the DMG, and an upgrade that preserves the database.

## 10. Coordination state

- Codex stopped at 16:13 UTC and handed implementation ownership to Claude (`.workdir/v2-bootstrap/codex-handoff.md`).
- Codex's raw evidence stays in its worktree's gitignored `.workdir/v2/evidence/` (schema, initialize and thread
  probes, build and test logs). It was not copied or deleted.
- Claude's probe server and its logs live in the session scratchpad and are not durable. The conclusions are recorded
  in `claude-native-evidence.md`.
