# Integration acceptance — PR #147 (M0.1 + M1 #153 + Environment Doctor #152)

> **Historical** (dated 2026-12-09). Kept as evidence; may not match `master`. Current docs: [map](../../README.md).

Branch `fix/m0.1-usage-reliability`. Base of this pass: `5767d69`. Date: 2026-12-09. Author: Claude, acting as integration engineer; independent review is still pending.

**Evidence classes used below:**

- **Deterministic:** unit tests, fake processes, AgentMock, SQLite.
- **Offline native:** real binaries against a local request recorder; nothing reaches a model.
- **Native:** owner-run Working evidence is recorded in §§6–7; the original integration probes used no paid inference.

## 1. Defects found and fixed

| # | Defect at `5767d69` | Fix | Evidence |
|---|---|---|---|
| D1 | Direct Chat ignored role preferences: an exclusion applied in Working but silently not in Chat | Chat reads the same store (`chat.Service.UsePreferences`) and resolves `agent.ResolveLaunch` for the agent's role. Claude: ACP `_meta.claudeCode.options.settings.skillOverrides` on new and resumed sessions, and `--settings` on the legacy CLI path. Codex: refused before any adapter starts. The launch fingerprint joins the Chat session identity and the ACP pool key | `TestChatLaunchMatchesWorkingForTheRole` (agentmock), `TestChatLaunchResolvesRolePreferences`, `TestChatRefusesUnenforceableExclusions`, `TestACPLaunch*`; offline ACP probe (§3) |
| D2 | The preview used a second resolver (`PreviewClaudeRoleSettings`). It ignored the runtime profile and the Codex refusal, and its "no provider enabled" rule contradicted execution | `IssueRuntime.PreviewRoleLaunch` → `issues.Service.PreviewLaunch`: the same profile rule and `ResolveLaunch` as a turn. The duplicate `role_capabilities*.go` files are removed | `TestLaunchPreviewMatchesExecution` (NATIVE and LEAN) |
| D3 | `RoleSkillPreferences` returned `IssueInvalid` for a profile role that validation accepts (padded, or over 128 bytes), which failed every Working turn of that agent | Such a role has no saved preferences, so it reads as none and inherits native defaults | `TestRoleSkillPreferencesValidation` |
| D4 | The Wails binding allowlist test failed: #152's methods were never added | Allowlist updated after reviewing each method. All are read-only discovery, names-only inventories or role-preference operations, and none takes a filesystem path from the frontend | `TestWailsBindingsExposeOnlyDesktopOperations` |
| D5 | The Team page said exclusions were "not enforced" and "pending", offered Exclude for Codex (which fails every Codex turn of the role), and hid saved exclusions absent from the workspace | The page states where exclusions are enforced. Exclude is disabled for Codex, including bulk and suggestion apply. Absent saved exclusions are listed | `npm run typecheck`, `npm run build` |
| D6 | A Developer objective whose criteria alone exceeded 12 KiB was cut mid-criterion, without saying which criteria were missing | Criteria are cut only between whole lines, and the marker names the first omitted one, which `get_objective` returns in full | `TestObjectiveContextCutsCriteriaWhole` |
| D7 | Codex MCP discovery reported "unsupported", for both the user inventory and the selected workspace | Names-only scan of `$CODEX_HOME/config.toml` (default `~/.codex`) and `<repo>/.codex/config.toml` for `[mcp_servers.*]` tables and `[mcp_servers]` keys. Commands, arguments, env, URLs, headers and tokens are never returned | `TestCodexMCPInventoryRedactsConfiguration` |
| D8 | Several #152 and integration Go files were not gofmt-formatted | Formatted | `gofmt -l` is clean on tracked files |

## 2. Acceptance matrix

| Checklist item | Status | Evidence |
|---|---|---|
| Role preferences → `ResolveLaunch` → native execution (Working) | PASS, deterministic | `tests/execution/launch_config_test.go`: per-role exclusions, a change starts a new session, Codex refused, native defaults unchanged |
| Preference persistence (Save → reload) | PASS, deterministic | `TestRoleSkillPreferencesPersistAcrossReopen`: reopened SQLite file, per role and harness; an empty save restores defaults. The UI also re-reads after saving and reports a mismatch |
| Skills inventory: global and selected project; workspace changes | PASS, deterministic | `doctor.TestDiscoverSkills`. The workspace is the persisted selected project's default repository, never a frontend path. Stale scan responses are discarded. Preferences are per role and harness, not per workspace |
| MCP inventory, Claude and Codex; no secret leaks | PASS, deterministic | `TestClaudeMCPInventoryRedactsConfiguration`, `TestClaudeMCPWorkspaceIsolation`, `TestCodexMCPInventoryRedactsConfiguration`; the UI escapes every name |
| Preview equals execution | PASS, deterministic | `TestLaunchPreviewMatchesExecution` |
| Claude explicit exclusions enforced | PASS: Working native (AEP-10 attempt 1, §6.2); Chat offline native | Working `--settings` (M1 §5, Claude Code 2.1.332). In AEP-10 attempt 1, the Developer's native skill listing omitted exactly its 8 saved Claude exclusions. Chat through ACP (§3) |
| Codex refusal when unsupported | PASS, deterministic | Working: refused at preflight, before any agent works, with `PREFLIGHT_SKILL_EXCLUSION_UNSUPPORTED` (§6, F04). Tests: `TestUnenforceableOverrideIsRefusedNotDropped`, `TestUnenforceableReviewerOverrideFailsPreflightBeforeDispatch`, `TestUnenforceableOverrideSavedMidRunIsReported`. Chat: `TestChatRefusesUnenforceableExclusions`, `TestACPLaunchRefusesUnenforceableOverrides`. Preview: refusal text |
| NATIVE unchanged | PASS, deterministic | `TestBothProfilesKeepNativeDefaultsWithoutOwnerOverrides`; native-profile golden tests |
| LEAN/2 keeps native tools, plugins and connectors | PASS, deterministic and offline | Same tests; M1 §5 offline payloads |
| Session fingerprint changes with the effective configuration | PASS, deterministic | Working: `TestRolePreferenceChangeStartsANewSession`, `TestResumesSessionFollowsTheTurnRule`. Chat: `TestChatLaunchMatchesWorkingForTheRole`, `TestACPLaunchChangeStartsANewSession` |
| Working and direct Chat parity | PASS, deterministic and offline | D1 |
| Context and message delivery: limits, read markers, criteria | PASS, deterministic | Unread messages are bounded to 50 messages and 16 KiB. Overflow is announced. The cursor advances only through delivered messages and only after a successful turn; interrupted turns keep their deliveries queued. The objective is bounded to 12 KiB, the description is cut first, and criteria are cut whole and named (D6). Reviewer prompts list every criterion |
| Developer and Reviewer round-trip optimization | PASS, deterministic | `tests/execution/round_trips_test.go` |
| Plugin management deferred | Unchanged | Plugin discovery is read-only. No plugin or other native capability is disabled automatically |
| Migration | PASS | Master stops at 035; this branch adds 036 and 037 (`role_skill_preferences`, FK to `roles` with cascade on delete; roles are never renamed). No migration is added in this pass |
| Native Working NATIVE | PASS for AEP-11 attempt 2 | §7; human acceptance and broader release gates pending |

## 3. Offline native probe: direct Chat through ACP

Setup:

- the managed `claude-agent-acp` 0.115.0 with Claude Code 2.1.332;
- an isolated `HOME` and one project skill, `probe-skill`;
- a dummy API key, with `ANTHROPIC_BASE_URL` pointing at a local recorder that answers 400.

The adapter passes `_meta.claudeCode.options.settings` to Claude Code in the SDK `initialize` control request (`--initialize-fields=settings`), as `{"skillOverrides":{"probe-skill":"off"}}`.

Results:

- **Without the override:** all 8 recorded `/v1/messages` requests that carry the skill listing include `probe-skill`.
- **With the override:** none of them do, and each is exactly 136 B smaller, the size of the listing entry.

No request reached a model.

## 4. Verification on this pass (targeted; full regression pending)

- **Frontend:** `npm run typecheck`, `npm run build` and the five node tests pass.
- **Go static checks:**
  - `gofmt` is clean on tracked files.
  - `go vet ./...` passes, plain and with the `nativeacceptance`, `agentmock`, `duckdbintegration` and `integration` tags.
  - golangci-lint v2.15.0 reports 0 issues.
- **`go test -race`** passes on the changed packages: `cmd`, `internal/external/acpclient`, `internal/external/agent`, `internal/service/{chat,doctor,issues,team}`, `internal/handler/desktop` and `tests/team`.
- **`-tags agentmock`:** the Chat launch tests pass.
- **`tests/execution`:** six tests pass:
  - `TestBothProfilesKeepNativeDefaultsWithoutOwnerOverrides`
  - `TestRolePreferencesApplyOnlyToTheirRole`
  - `TestRolePreferenceChangeStartsANewSession`
  - `TestUnenforceableOverrideIsRefusedNotDropped`
  - `TestLaunchPreviewMatchesExecution`
  - `TestRuntimeProvidesTheObjectiveTaskAndMessagesWithoutAgentRoundTrips`
- **Full `go test -race ./...` (historical, corrected in §6):**
  - The run before the D4 fix was reported here as 37 packages passing and only `cmd` failing. That was wrong.
  - The run's complete result: 42 packages passed and 3 failed: `cmd`, `tests/mockisolation` and `tools`.
  - `cmd` failed on the D4 Wails allowlist test, fixed at `9a4b68a`.
  - `tests/mockisolation` (F01) and `tools` (F02) failed on code from PR #152, commit `9bdcf9a`. Both are fixed in §6.
  - The full regression was therefore never passing. It was not rerun, and stays **pending until final release acceptance**, as do the full tagged `agentmock` and `integration` suites.
- **Wails bindings:** regenerated by `wails dev` for the changed APIs only (the `AgentConnection` and `IssueRuntime` methods, `agent.NativeLaunch`, the `doctor` inventories and `issues.LaunchPreview`). `wails build` was not run.

## 5. Remaining limitations and NO-GO items

- **Full regression is pending:** the complete race suite, the tagged `agentmock` and `integration` suites, `wails build`, and CI on the final HEAD.
- **Native Working NATIVE:** AEP-11 attempt 2 passed at 3906ad6 (§7); human acceptance and live Direct Chat acceptance remain pending.
- Claude enforcement is verified natively for Working (one Developer turn, AEP-10 attempt 1) and offline only for Chat, for Claude Code 2.1.332 and `claude-agent-acp` 0.115.0.
- Codex has no verified skill exclusion. Saved Codex exclusions now fail the execution at preflight, naming the agent and the count (§6, F04). Chat still refuses them.
- **Historical configuration before AEP-10 attempt 2:** the owner's store still holds Codex exclusions for Developer (9) and Reviewer (9). With the Reviewer on Codex, attempt 2 fails at preflight until they are removed in Team or the Reviewer runs on Claude.
- MCP inventories are declarations only: connection state, account connectors, managed settings, Codex profiles and project trust are not verified.
- By the owner's decision, the work stays on the local `integration/pr147` checkout, which tracks `fix/m0.1-usage-reliability`, and is pushed fast-forward to it. `fix/m0.1-usage-reliability` remains checked out in `.worktrees/m01-crash-fix`, which was not touched.
- An independent review of this pass, and of the earlier M0.1 commits, is still required.

## 6. Stabilization pass on `9a4b68a`: AEP-10 attempt 1 investigation

**Evidence:**

- recorded native logs, read only:
  - `evidence/trn_3kudmwkihycwzu5i.jsonl` (AEP-10 Developer);
  - `trn_ciblzjy5rb2up4ve` and `trn_r2nr63ivr5llgy5g` (AEP-09 Developer and Reviewer);
  - the Developer's native Claude session;
- the owner's SQLite, opened read-only;
- a copy of the DuckDB telemetry store.

**Constraints observed:** bounded queries only; no data was changed or deleted; no execution was started or retried; no native inference.

| # | Finding | Class | Root cause and evidence | Fix | Tests |
|---|---|---|---|---|---|
| F01 | `TestEveryHarnessLaunchSiteIsGuarded` failed | CONFIRMED | `doctor.gitExecutionCheck` (#152, `9bdcf9a`) ran `git --version` without `agent.NativeLaunchAllowed`, so an agentmock build started a process | The check calls the guard first and reports `Not checked` when it refuses. The probe takes the caller's context instead of `context.Background()`. Native builds still run the bounded probe | `TestEveryHarnessLaunchSiteIsGuarded`; `TestEnvironmentRunsGitInANativeBuild`; `TestEnvironmentNeverRunsGitInAnAgentMockBuild` (`-tags agentmock`); `TestEnvironmentGitProbeHonoursCancellation`. Each uses a fake `git` that records runs |
| F02 | `TestProductionDependencyBoundaries` failed | CONFIRMED | `doctor/environment.go` (#152) imported `app/config` and called `config.Load()`; only `cmd` may import it | `doctor.Environment(ctx, dataDir, cacheDir)`. `cmd` passes `cfg.DataDir` and `cfg.CacheDir` through the existing `desktop.WithEnvironmentHealth`. A location that was not supplied is reported `Not checked`. The architecture test is unchanged | `TestProductionDependencyBoundaries`; `TestEnvironmentInspectsTheSuppliedLocations` |
| F03 | The historical full race run was misreported | CONFIRMED | 42 packages passed and 3 failed (`cmd`, `tests/mockisolation`, `tools`); only `cmd` was reported | §4 corrected. The full regression is not claimed as passing | — |
| F04 | AEP-10 Reviewer failed to initialize | CONFIRMED | The store holds `Reviewer/CODEX` exclusions (9 skills, saved before #147 disabled Codex Exclude). The Reviewer (Codex) turn resolved its launch, `ResolveLaunch` refused it (`ErrLaunchOverrideUnsupported: CODEX skill exclusions`), and the turn failed in 622 ms with no model request (DuckDB `agent.turn` FAILED, no model spans). The model is not the cause: the AEP-09 Reviewer ran `gpt-5.6-luna` successfully. node_modules is not involved | `preflightParticipant` resolves each participant's launch preferences before any agent works. An unenforceable exclusion becomes a `PreflightError` `PREFLIGHT_SKILL_EXCLUSION_UNSUPPORTED`. `launchConfig` returns the same error, so an exclusion saved mid-run is reported identically at the next turn | `TestUnenforceableReviewerOverrideFailsPreflightBeforeDispatch`, `TestUnenforceableOverrideSavedMidRunIsReported` (both failed before the fix); `TestUnenforceableOverrideIsRefusedNotDropped` |
| F05 | The failure was not actionable | CONFIRMED | The refusal was not cataloged, so the issue showed the generic "issue execution failed; see application diagnostics" | The existing preflight mechanism now carries it. The public error is `IssuePreflightFailed`. The Execution Log names the agent (`Matthew (Reviewer, Codex)`), the exclusion count (never the skill names) and the remediation; the trace carries code and key. No redesign | Same tests |
| F06 | Usage reconciliation | CONFIRMED discrepancy, no accounting defect | See §6.1. Displayed per-request output is the streamed lower bound | None. A per-request "output is a lower bound" label is recommended, deferred | — |
| F07 | 14 requests vs 7 | NOT an orchestration defect | See §6.3. The difference is task-driven agent research, not duplicated runtime work | None. Larger opportunities reported only | — |
| F08 | node_modules preflight warning | CONFIRMED advisory, correct | `environmentWarnings` (stat calls only) records a conditional warning ("before frontend checks") once per agent in the Execution Log. It is not injected into prompts: 0 occurrences of "node_modules" in the Developer's evidence | None | — |

**AEP-10 attempt 2 (owner-run, 2026-12-08 18:51Z):**

- The owner's `wails dev` had reloaded this pass's F04 fix, still uncommitted.
- Preflight failed with `PREFLIGHT_SKILL_EXCLUSION_UNSUPPORTED` for `Matthew (Reviewer, Codex)`, reporting 9 Codex exclusions and the remediation.
- No turn started, so no inference was spent.
- Both attempt-1 worktrees were kept, including the Developer's uncommitted `README.md` change. Only the 2 worktrees this preflight created were removed.
- This is native evidence for F04 and F05 in the preflight path; the mid-run path is covered by a deterministic test only.

### 6.1 Usage reconciliation: Developer turns

**AEP-10 attempt 1, Developer:**

- Raw Claude events contain 14 distinct requests.
- Input sums exactly to the `result` usage and to SQLite `usage_records` id 114:
  - uncached 30;
  - cache read 591,817;
  - cache write 54,492;
  - input 646,339.
- Output: `result` reports 4,793. The streamed per-request values sum to 781; in Claude's per-turn stream these are lower bounds.
- Sum of the 14 displayed requests (prompt plus streamed output) = 647,120, against a turn total of 651,132. The 4,012 difference is entirely output.
- DuckDB has 14 `model.request` events with identical sums; the turn-level `model.usage` matches the result.
- Cost $0.3251397 equals `modelUsage.costUSD`. Coverage COMPLETE. Peak context 54,494 tokens.
- No duplicate or missing request.

| Developer turn | Requests | Uncached | Cache read | Cache write | Output | Total | Cost |
|---|---:|---:|---:|---:|---:|---:|---:|
| AEP-09 (`trn_ciblzjy5rb2up4ve`) | 7 | 14 | 222,150 | 41,652 | 2,478 | 266,294 | $0.213631 |
| AEP-10 attempt 1 (`trn_3kudmwkihycwzu5i`) | 14 | 30 | 591,817 | 54,492 | 4,793 | 651,132 | $0.325140 |

The semantics are identical. AEP-10 processed about 2.45× the tokens for 1.52× the cost, almost all of it cache reads.

### 6.2 AEP-10 attempt 1: Developer context review

Sources: the run's `init` event and the attachments recorded in its native session; the owner's `role_skill_preferences`.

- **Launch:** cwd is the assignee worktree; Claude Code 2.1.332; `claude-sonnet-5-5`; `acceptEdits`; sandbox enabled.
  - One additional directory: the turn's on-demand knowledge folder.
  - MCP: `agentic_engineering` connected.
  - 30 tools, including the 6 collaboration tools, deferred under NATIVE.
  - 5 user plugins and 6 agents.
- **Skill exclusions enforced natively:**
  - `Developer/CLAUDE` holds 8 exclusions: `comfy`, `comfy-build`, `comfy-custom-nodes`, `comfy-debug`, `comfy-deploy`, `comfy-director`, `comfy-relay` and `ui-ux-pro-max`.
  - The `skill_listing` the model received (18,596 B) contains none of them. It keeps `find-skills`, which is excluded only for Codex.
  - 32 skills in the run, against 40 in AEP-09.
  - This is the first authenticated native evidence that Working enforces a role's Claude exclusions.
- **claude.ai connectors are preserved:**
  - In AEP-09 they were listed as `pending` in `init`. In AEP-10 they connected after `init` and reached the model through `deferred_tools_delta` and `mcp_instructions_delta` attachments.
  - The runtime passes no flag that filters MCP servers.
- **Instructions:** project `AGENTS.md` and the user's auto-memory index (`MEMORY.md` of the main checkout, which Claude shares with its worktrees). This is native behaviour, preserved under NATIVE.
  - Note for the owner: that memory index is written for owner-facing sessions, but it also reaches every Claude agent working in this repository's worktrees.
- **Prompt:** the first request was 31,326 prompt tokens. The runtime's share was the bootstrap (14,338 B) and the phase prompt (2,033 B). 16 tool calls; 0 knowledge reads.
- **`/context` from a terminal resume is not the run's context.**
  - At 18:28Z the session was resumed interactively (`entrypoint: cli`) from the repository root, not the worktree, and `/context` was run twice.
  - That process had none of the runtime's launch flags:
    - no `--settings` (so the excluded `comfy*` and `ui-ux-pro-max` skills reappear);
    - no `--mcp-config` (so no `agentic_engineering` server);
    - no sandbox settings and no knowledge directory;
    - the terminal's own effort.
  - Its figures (54.5k) describe that terminal process, not the turn. The resume appended local-command entries to the native session the runtime created. Resuming runtime sessions interactively should be avoided, because a later runtime turn resumes the same transcript.

### 6.3 Request count and optimization coverage

**AEP-09: 7 requests.** 3 were orchestration requests (ToolSearch; `get_objective` with `read_messages`; `claim_task`), with large receipts (`update_task` 1,402 B, `send_message` 873 B).

**AEP-10: 14 requests.**

- 1 orchestration request: request 12, a ToolSearch for the deferred `update_task` and `send_message` under NATIVE. Receipts were 143 B and 113 B.
- Requests 1–9 were the agent's own research: greps and reads of Go source, about 30 KB of tool results. The task asked the agent to explain runtime profiles accurately; AEP-09 read only the README.
- The first requests are the same size (31.3k vs 31.8k), so no context was injected twice.

| Optimization | NATIVE | LEAN only |
|---|---|---|
| Runtime supplies objective, unread messages and claimed task (no `get_objective`, `read_messages`, `claim_task` round-trips) | yes | |
| Compact tool receipts; one-step completion (`update_task` with `send_message`); criteria precedence | yes | |
| Collaboration tools loaded up front (`alwaysLoad`): removes the ToolSearch request, about 52k processed tokens in this turn | | yes |
| Scoped reading guidance (filtered searches, bounded reads, relevant knowledge only) | | yes |

Larger opportunities, reported and not implemented:

- task-scoped reading for documentation tasks;
- recommending LEAN for routine work.

NATIVE semantics are unchanged, and nothing is disabled automatically.

### 6.4 Verification on this pass (targeted; full regression still pending)

- **Before the fixes:** `tests/mockisolation` and `tools` failed in the historical full run, on the same code. Both F04 reproduction tests were run in this pass before the fix, and failed.
- **`go test -race`**, all pass:
  - `internal/service/doctor`, plain and with `-tags agentmock`;
  - `internal/service/issues`, `internal/handler/desktop`, `cmd` (including the Wails allowlist), `tests/mockisolation`, `tools` and `tests/execution`.
- **Static checks:**
  - `gofmt` is clean on tracked files.
  - `go vet ./...` passes plain and with the `agentmock`, `integration`, `nativeacceptance` and `duckdbintegration` tags.
  - golangci-lint reports 0 issues.
- **Fixed during this pass:** the first version of the preflight check read the desktop settings again to resolve the profile. That broke `TestUnreadableSettingsKeepRunningUnderAKnownWarnOnlyBudget`, whose injected settings failure then hit the budget read. The check now resolves with NATIVE, because enforceability does not depend on the profile, and the test passes.
- **Not run:**
  - the frontend (no frontend contract changed);
  - full `go test -race ./...`;
  - the full tagged suites;
  - `wails build`;
  - any native inference.


## 7. AEP-11 — post-M1 NATIVE benchmark (2026-12-08 UTC)

**Code HEAD:** `3906ad667ee4a1c1e145d91416c4c189c7af577f`. **Result:** native Working Developer → Reviewer PASS; reviewer approved per integration engineer's read-only report; human acceptance pending (IN_REVIEW / AWAITING_REVIEW). This is not release acceptance.

Attempt 1 (18:58:59Z) was blocked by nine saved Reviewer/CODEX exclusions. Attempt 2 (18:59:42Z) succeeded after they were removed. Andrew used Claude Sonnet 5.5; Matthew used GPT-5.6 Luna. NATIVE profile, no active Claude or Reviewer/Codex exclusions; Andrew received 40 skills. Exact effort/session settings are not independently verified here.

| Metric | AEP-09 | AEP-11 attempt 2 | Reduction |
|---|---:|---:|---:|
| Developer tokens | 266,294 | 222,439 | 16.5% |
| Reviewer tokens | 241,515 | 137,057 | 43.2% |
| Total processed tokens | 507,809 | 359,496 | 29.2% |
| Developer requests | 7 | 6 | 14.3% |
| Reviewer requests | 8 | 5 | 37.5% |
| Total requests | 15 | 11 | 26.7% |
| Reviewer tool steps | 10 | 3 | 70.0% |
| Agent turn duration (seconds) | 103.8 | 61.0 | 41.2% |
| Known Claude cost (USD) | 0.213631 | 0.201143 | 5.8% |

```mermaid
xychart-beta
    title "Processed tokens by benchmark"
    x-axis ["AEP-09", "AEP-11"]
    y-axis "Tokens" 0 --> 550000
    bar [507809, 359496]
```

### Evidence and reconciliation

Owner screenshots show 359,496 tokens, 11 observed requests, two turns, 83.6% cache hit rate, 66.2 seconds elapsed to AWAITING_REVIEW, and partial cost coverage (1/2). Developer turn: 18.9s; Reviewer: 42.1s. Usage monitor and Tracer agree:

| Agent | Input | Output | Total |
|---|---:|---:|---:|
| Andrew | 220,144 | 2,295 | 222,439 |
| Matthew | 135,214 | 1,843 | 137,057 |
| Total | 355,358 | 4,138 | 359,496 |

Aggregate input = 18,364 uncached + 296,955 cache read + 40,039 cache creation. The integration engineer reports exact reconciliation of the six Developer requests' input to 220,144 and COMPLETE stored coverage. Codex cost is unavailable; known cost is not subscription quota.

Developer read README.md, edited it, ran only `git diff -- README.md`, and submitted task and handoff. Reviewer read one code-review knowledge file, diffed the submission against 3906ad6, and approved (reported). Tracer shows submit_review and acceptance.verify. No build, test, lint, commit or push was required for the benchmark task.

The runtime supplied the objective, unread messages and claimed task, eliminating Developer get_objective/read_messages/claim_task and Reviewer get_objective/read_messages calls. Reviewer read one knowledge file rather than three plus AGENTS.md. NATIVE still incurred a ToolSearch for deferred collaboration tools; LEAN removal is a hypothesis for AEP-12, not a measured result.

**Provenance:** owner-provided Tracer and Usage Monitor screenshots plus integration engineer's read-only report. The documentation editor checked screenshot arithmetic, not raw SQLite/DuckDB/native logs independently. Original screenshots are not embedded in this commit. Manual terminal resume /context is excluded from original launch evidence. Same issue text is reported for AEP-09 and AEP-11; model effort, snapshot and stochastic variability prevent a causal or generalized savings claim from this single pair.

**Open gates:** full regression, independent review, CI/final release verification, live Direct Chat acceptance, human acceptance and LEAN benchmark. Existing nine Developer/CODEX exclusions reportedly cannot be viewed/cleared in Team; track as a configuration management defect, without changing the owner's database. Keep PR draft / NO-GO.

## 8. Follow-up audit and stabilization (2026-12-09)

Full report: [native-milestone-audit-2026-12-09.md](native-milestone-audit-2026-12-09.md). It supersedes the "full regression pending" statements in §4 and §6.4 for the code head named there, and closes the open gate in §7 about Developer/CODEX exclusions that could not be viewed or cleared in Team (fixed; the owner's database was not touched, and the on-screen check is owner step 1 of the report's checklist).

- Two confirmed defects fixed with regression tests: saved Codex exclusions could not be cleared, and an unmeasured cumulative-usage turn was stored `COMPLETE`.
- The AEP-11 attempt 2 totals in §7 were re-derived from the owner's SQLite and a DuckDB copy (359,496 tokens, 11 requests), not only from screenshots.
- Still open: Codex as Developer natively, live Direct Chat, human acceptance of AEP-11, independent review, CI on the final head.
