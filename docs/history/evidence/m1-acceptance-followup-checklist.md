# Antra M1 — follow-up acceptance checklist

> **Historical** (dated 2026-12-06). Kept as evidence; may not match `master`. Current docs: [map](../../README.md).

Companion to [m1-acceptance-test-report.md](m1-acceptance-test-report.md). Tester: independent QA, no production fixes. Status: **implementation handed off on 2026-12-06 (section E); waiting for the independent retest.** Tick a box only with evidence (command output, git state, screenshot or trace). No unrun test is marked passed.

Rules for every retest: use an isolated `AE_DATA_DIR` unless a step says otherwise; use AgentMock for logic and native only for the final E2E; back up before touching any real database; do not push, merge or publish without explicit owner approval.

## A. Remediation and retest (release blockers)

| ID | Priority | Fix is accepted when | Retest steps |
| --- | --- | --- | --- |
| D-01 | **P0** | Commenting on an issue with an execution never blocks the service | [ ] Run an AgentMock issue to In Review. [ ] Post a plain comment and an `@agent` mention; `GetIssueExecution`, `ListIssueExecutions` and `IssueConversation` still return. [ ] The mention gets a `message_deliveries` row. [ ] Repeat after an app restart. [ ] A Go regression test covers the real runner wiring. Script: `scripts/48-deadlock-repro.mjs`. |
| D-02 | **P0** | Migration drift is detected and repaired **without losing user data** | [ ] Copy the pre-test snapshot (private) to a temp data dir. [ ] Record row counts for projects, agents, issues, executions, turns, messages, evidence, usage before. [ ] Start the fixed build: drift is reported with an actionable message, repair runs once. [ ] Counts and sample rows are identical afterwards (messages keep content; `messages.issue_id` exists). [ ] An execution now starts on that copy. [ ] Re-running the repair is a no-op. [ ] A tampered or newer schema fails safely. [ ] Never repair the live DB without a verified backup. |
| D-03 | P1 | Claude turns can run `go test` | [ ] Preflight reports the build cache as usable or fails early with the cause. [ ] AgentMock-protocol or integration test proves the cache path is allowed. [ ] Native Claude turn runs `go test ./...` (part of E2E, section C). |
| D-04 | P1 | Outcome matches final criteria and review | [ ] All criteria PASSED plus APPROVED review gives a succeeded outcome. [ ] A failed criterion gives FAILED with the reason shown. [ ] The report never shows Approved next to Failed without an explanation. |
| D-05 | P1 | Invalid dependencies are rejected visibly | [ ] A→B and B→A is rejected with a message and not persisted. [ ] Unknown repository is rejected with a message. [ ] A valid dependency still saves and persists. |
| D-06 | P1 | Assignee and reviewer must differ | [ ] UI and API reject the same agent. [ ] Start-time check also rejects (edit via bridge, then Start). |
| D-18 | High | Token usage is honest | [ ] A resumed multi-turn Claude session stores per-turn usage: sum of stored rows equals the sum of per-request usage in the raw stream. [ ] Peak per-request context and cache-read share are visible next to totals. [ ] "Reported input" says what it includes. [ ] Codex deltas still correct. [ ] The fixed prefix size is explained or reduced (target stated by the owner). |
| D-19 | P1 (proposed) | Fresh install has no demo data | [ ] Empty data dir and a clean browser profile: 0 issues, 0 agents, 0 projects, no Recent activity. [ ] Home, Team, Working and Chat show proper empty states. [ ] Existing user data is untouched on upgrade (unedited-sample cleanup removes only records proven to be samples). |

## B. Untested scenarios (must be executed or explicitly accepted by the owner)

**Delivery Management (in release scope)**
- [ ] Keep isolated: no branch or patch is created, worktrees kept.
- [ ] Export patches: patch files exist, apply cleanly to a fresh clone, one per repository.
- [ ] Dependency ordering: dependent repository delivered after its dependency; cycle and unknown repository blocked.
- [ ] Pull requests: push and PR creation need explicit authorization; a decline pushes nothing; PR text and head are correct (use a disposable remote only).
- [ ] Merge uses the exact reviewed head; a moved head blocks the merge.
- [ ] Restart recovery mid-delivery: no second PR, no duplicate branch.
- [ ] Retry after partial failure (one repository delivered, one failed) resumes correctly.
- [ ] Local commits: re-run after D-01/D-04 to confirm nothing regressed.

**Chat**: direct message to an agent, streaming, persistent session, history reload, ACP adapter install and use (Claude 0.115.0, Codex 2.13.0), unavailable-adapter message.

**Knowledge**: Global document create/edit/delete, assignment to roles and agents, GitHub knowledge sync (network, read-only), invalid-source errors (D-11).

**Projects and Team**: "Add folder" native dialog (manual on macOS), agent delete, deactivated agent assigned to an issue.

**Working**: edit issue, delete issue, Backlog column, drag between columns, Start fresh, lifecycle tab routing.

**Execution and workspace**: workspace locks and cleanup, Stop during review, restart recovery while Reviewing.

**Collaboration**: archive and reopen, mention delivery to idle and running agents, delivery indicator (after D-01).

**Observability and Settings**: Tracer waterfall (select a trace point), other Settings selectors, budget enforcement beyond warn-only, per-request context metric (D-18).

**UX**: Escape/overlay close (D-09), timestamps (D-10), negative budget message (D-12), Stopped vs Interrupted (D-13), Home attempt outcome (D-08), stale Profile text (D-07).

**First run**: empty states for Home, Projects, Team, Working, Chat, Knowledge on a fresh install (blocked by D-19).

## C. Native E2E after fixes (needs new paid-run authorization)

- [ ] One Claude-led and one Codex-led execution on a disposable Go repo, effort low, max two runs, no retries.
- [ ] Both reach In Review with all criteria PASSED, APPROVED review, outcome consistent (D-03, D-04).
- [ ] Usage rows match raw streams (D-18); Codex cost shown as unreported, not zero.
- [ ] Capture raw turn streams for comparison; do not run extra paid executions without approval.

## D. Evidence handling

- [ ] `docs/v2/m1-acceptance-evidence/` (about 160 MB) stays untracked and local-only; never committed or uploaded.
- [ ] Before sharing any part: remove `/Users/<owner>` paths and real-database names (scan results are in report section 8).
- [ ] `collaboration-before.sqlite` stays private. Delete scratch copies when the retest is done.
- [ ] Do not re-record videos; screenshots and traces are the record.

## E. Implementation evidence (engineering, for the retest; not acceptance)

Engineering records what changed and which automated tests cover it. **No box in sections A to D is ticked here**: each stays open until independent QA retests it. Branch `feat/v2-runtime-efficiency-observability` (PR #83). No paid native run, real remote delivery or change to the owner's database was made.

| ID | Root cause | Change | Automated evidence | Commit | Limitations |
| --- | --- | --- | --- | --- | --- |
| D-01 | `Service.comment` held the service lock while delivering the message; the runner's message callback (`ObjectiveChanged`) took the same lock again. The test fixture never wired that callback, so no test saw it. | `ObjectiveChanged` only records the objective and signals a worker that refreshes executions under the lock afterwards. Ordering, durability and idempotency of the message itself are unchanged. The fixture now wires `runner.OnMessage` as `cmd/issues.go` does. | `TestCommentOnAnExecutedIssueNeverBlocksTheService` (real runner wiring; plain comment and mention, reads still return, one DELIVERED delivery, again after restart). Hung until the 600 s timeout before the fix; about 7 s after. | e476acd | — |
| D-02 | Migration 031 was rewritten after the owner's database had applied it. The old version created `issue_conversation_messages`, the new one adds columns to `messages`. Nothing compared applied migrations with the embedded ones. | New migration 034 carries issue and attempt attribution into `messages` and drops the old table only when every row was carried. `schema_migrations` gains a checksum; startup verifies checksums and compares the schema structure with a reference built from all migrations, and refuses drift (`ErrSchemaDrift`) naming the object. A backup is written before any upgrade. Applied migrations are not edited. | `repair_migration_test.go`: affected DB (counts, bodies, attribution preserved, one backup, reopen is a no-op), a row that cannot be carried keeps the table, healthy DB unchanged, changed checksum and dropped index refused. Replayed on a scratch copy of the QA snapshot: version 33 to 34, counts identical across 11 tables, reopen a no-op (copy deleted). | 22ba272 | The repair is not run against the owner's live database; QA retests on a copy. |
| D-03 | The runtime puts `GOCACHE` under `$TMPDIR/ae-native-cache/<session>`, which the Claude sandbox does not allow writing. | The Claude `--settings` sandbox now allows writing exactly that cache directory (clean, absolute, below the cache root). `allowUnsandboxedCommands` stays false; nothing else is opened. | `TestClaudeSandboxGrantsOnlyTheBuildCache`. | 25dfc19 | Not verified with a native turn (paid; section C). CLI 2.1.329 contains the `sandbox.filesystem.allowWrite` setting. |
| D-04 | The reviewer added a passed entry for `TST-12`, a standards ID, not an acceptance criterion; verification failed it silently and the settlement became FAILED with no reason. | A passed check that is not a criterion is supplementary and ignored; a non-passed one blocks and is shown; an unknown `AC-n` is reported as "not an acceptance criterion of this issue". The activity line names the unresolved criteria. | `TestASupplementaryCheckNeitherHidesNorFailsTheSettlement` (replays the native NT1-01 verdict), `TestSettlementFollowsCriteriaAndReviewWithSupplementaryChecks` (reproduced the native outcome before the fix). | c4211f7 | Native replay is deterministic, not a new native run. |
| D-05 | Project dependencies were saved without validation. | Save validates against the linked repositories (self, duplicate, cycle, unknown) and refuses with `DeliveryInvalid`; the Projects page validates first and shows the reason inline, keeping the typed text. | `TestValidateDependencies`, `delivery-config.test.mjs`, `TestProjectSaveRefusesDependenciesThatCouldNeverDeliver`. | 831c77a | The desktop boundary shows only catalog messages, so a backend refusal reads as the generic delivery message; the page's own check gives the specific reason first. |
| D-06 | `SaveIssue` accepted the same agent as assignee and reviewer (Start already refused it). | Save refuses it with `IssueAssignmentRequired`; the board and the inline property editor refuse it too. | `TestAssigneeAndReviewerMustBeDifferentAgents` (save refused and unchanged; a record written directly is refused at Start with zero turns). | f29b22a | — |
| D-07 | The Profile tab kept a disabled pre-delivery selector with the same element ID as the live one in General. | Removed; the policy is set in General only. | Typecheck and build. | 57be87f | UI only; no automated UI assertion. |
| D-08 | Home showed each turn's own state without the attempt's outcome. | Rows read "Succeeded · attempt 2 failed" or "· earlier attempt N". | `activity-status.test.mjs`. | eeaebfd | Earlier attempts show "earlier attempt", since the view keeps only the current attempt's outcome. |
| D-09 | No Escape handling for dialogs. | Escape closes an open modal dialog through its own close button, unless a control inside handled the key. | Typecheck and build. | 919194d | UI only; no automated UI assertion. |
| D-10 | Home printed `startedAt` raw. | Local short time with the full time as a tooltip (same formatter as the conversation). | Typecheck and build. | eeaebfd | — |
| D-11 | The knowledge handler logged the reason and returned one generic error. | Invalid JSON, unsupported manifest, non-GitHub URL, invalid branch or tag and oversized checkout each map to their own catalog error saying what to correct; other causes stay private. | `TestKnowledgeErrorsSayWhatToCorrect`, catalog uniqueness test. | 9def3d7 | — |
| D-12 | A refused budget was reported with `window.alert`, which automation dismisses silently. | The field keeps the value, is marked invalid and the reason is shown beside it. | Typecheck and build. | 919194d | UI only. |
| D-13 | A turn cut short by Stop showed "Interrupted" while the execution said "Stopped". | Such a turn reads "Stopped" in Home and the member log; a restart interruption stays "Interrupted". | `activity-status.test.mjs`. | eeaebfd | — |
| D-14 | The execution suite runs past Go's default 10 minutes under `-race` (2146 s here). | CI and docs use `-timeout 45m` (unit) and `60m` (integration); a timeout still fails the step. A preflight test's 1 s probe timeout, killed under load, is 10 s. | CI on the final head. | f4fb821 | — |
| D-15 | The runbook cited Claude 2.1.59 and Codex 0.161.0 and global npm adapters. | Harness compatibility table from the pinned manifest (Claude ≥ 2.1.328, Codex ≥ 0.172.0, adapters installed by the app); the dated record is marked historical. | Docs. | f4fb821 | — |
| D-16 | The Wails dev server does not recognise its own runtime's `runtime:ready` message in browser mode. | Documented as harmless; the framework is not patched (needs an explicit decision). | Docs. | f4fb821 | Message still appears in browser-mode dev logs. |
| D-17 | Wails always builds with `-buildvcs=false`. | `tools/ldflags.sh` stamps the commit at link time and `buildinfo` uses it when the toolchain recorded nothing; CI's production build and the documented commands pass it. | `TestLinkTimeStamp`; a `-buildvcs=false` build with the flags contains the commit. | f4fb821 | A build without the flags still reports `unknown`. |
| D-18 | On `--resume`, Claude 2.1.329 reports session-cumulative `modelUsage` and `total_cost_usd`, while `result.usage` is the turn's own; the turn was stored from the cumulative values. | Claude totals are recognised as cumulative and stored per turn from the verified turn counters; cost is the difference of totals, or unknown when no earlier total exists (never double-counted). Codex accounting unchanged. Usage records gain `peak_context` (migration 035); the usage view shows processed input (summed over requests), uncached input, cache read and its share, cache write and peak request context. | `TestClaudeResumedSessionTotalsAreRecognised`, `TestResumedClaudeSessionTotalsAreStoredPerTurn` (QA turns: $0.00558494, 735,456 input across both turns, peaks 56,090 and 65,410), `usage-totals.test.mjs`. | 41800ed, c6d9a37 | See the prefix note below. |
| D-19 | The records on a fresh `AE_DATA_DIR` came from earlier builds' browser storage, which the desktop webview keeps across runs; the one-time import ran again for every new database. AEP-01 is real earlier work, not seeded. | Only the default data directory imports browser storage; an explicit data directory starts empty. The storage is never cleared and no record is deleted. The issue panel no longer shows a fixed sample criterion. | `TestBrowserRecordsImportOnlyIntoTheDefaultDataDirectory`, `TestBrowserImportOnlyForTheDefaultDataDirectory`. | 76e723c | Records already imported into the owner's database stay; nothing deletes them. |

**D-18 fixed prefix.** The first request of a QA Claude turn carried 50,403 tokens (40,664 cache write, 9,737 cache read, 2 uncached). The app controls about 6k of it: the role and knowledge bootstrap (12.7 KB, about 3.2k tokens, within the 24 KB budget), the turn prompt (about 0.5k) and its six MCP tools (under 2k). The rest is Claude Code's own system prompt and 27 built-in tools plus the owner's user-level configuration loaded into every native session: 110 tools from five personal MCP servers (Atlassian, Gmail, Google Calendar, Claude Docs, chrome-devtools), 77 agents, 363 skills and 7 plugins. Nothing app-controlled was cut, as the remaining candidates (absolute knowledge paths, about 250 tokens) would save under 1%. Excluding the owner's servers (for example `--strict-mcp-config`) would change the owner's native harness and needs an owner decision; no context limit was imposed.

**Checklist scenarios reviewed (section B).** Deterministic coverage exists for: Keep isolated, Export patches, Local commits, dependency ordering and blocking, PR authorization and decline, exact-head merge and moved head, crash recovery without a second push or PR, retry after partial failure (deliveries service and execution suites with mocked remotes); mention delivery to running and idle agents; Start fresh; workspace busy and dirty checks; ACP adapter install, offline, incompatibility and consent; hard and warn budgets; DuckDB traces. Added: `TestDeactivatedAgentCannotStartAnExecution` and `TestStopOrRestartDuringReviewKeepsTheChangeForRetry` (2153bb5). Not implemented because M1 has no such feature: deleting an issue. Manual only: the macOS "Add folder" dialog.

**Process note.** Early in this remediation `git stash` was used three times to prove failures before fixes, each immediately restored without loss; later checks copied files aside instead.
