# Integration acceptance — PR #147 (M0.1 + M1 #153 + Environment Doctor #152)

Branch `fix/m0.1-usage-reliability`. Base of this pass: `5767d69`. Date: 2026-12-09. Author: Claude, acting as integration engineer; independent review is still pending.

**Evidence classes used below:**

- **Deterministic:** unit tests, fake processes, AgentMock, SQLite.
- **Offline native:** real binaries against a local request recorder; nothing reaches a model.
- **Native:** not run. No paid inference was used.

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
| Claude explicit exclusions enforced | PASS, offline native | Working `--settings` (M1 §5, Claude Code 2.1.332); Chat through ACP (§3) |
| Codex refusal when unsupported | PASS, deterministic | Working: `TestUnenforceableOverrideIsRefusedNotDropped`. Chat: `TestChatRefusesUnenforceableExclusions`, `TestACPLaunchRefusesUnenforceableOverrides`. Preview: refusal text |
| NATIVE unchanged | PASS, deterministic | `TestBothProfilesKeepNativeDefaultsWithoutOwnerOverrides`; native-profile golden tests |
| LEAN/2 keeps native tools, plugins and connectors | PASS, deterministic and offline | Same tests; M1 §5 offline payloads |
| Session fingerprint changes with the effective configuration | PASS, deterministic | Working: `TestRolePreferenceChangeStartsANewSession`, `TestResumesSessionFollowsTheTurnRule`. Chat: `TestChatLaunchMatchesWorkingForTheRole`, `TestACPLaunchChangeStartsANewSession` |
| Working and direct Chat parity | PASS, deterministic and offline | D1 |
| Context and message delivery: limits, read markers, criteria | PASS, deterministic | Unread messages are bounded to 50 messages and 16 KiB. Overflow is announced. The cursor advances only through delivered messages and only after a successful turn; interrupted turns keep their deliveries queued. The objective is bounded to 12 KiB, the description is cut first, and criteria are cut whole and named (D6). Reviewer prompts list every criterion |
| Developer and Reviewer round-trip optimization | PASS, deterministic | `tests/execution/round_trips_test.go` |
| Plugin management deferred | Unchanged | Plugin discovery is read-only. No plugin or other native capability is disabled automatically |
| Migration | PASS | Master stops at 035; this branch adds 036 and 037 (`role_skill_preferences`, FK to `roles` with cascade on delete; roles are never renamed). No migration is added in this pass |
| Native behaviour | NOT RUN | Needs the owner's authorization (M1 §8) |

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
- **Full `go test -race ./...`:**
  - An interrupted run, before the D4 allowlist fix, showed 37 packages passing and `cmd` failing on that allowlist test.
  - The suite was not rerun after the fix.
  - **Pending until final release acceptance**, as are the full tagged `agentmock` and `integration` suites.
- **Wails bindings:** regenerated by `wails dev` for the changed APIs only (the `AgentConnection` and `IssueRuntime` methods, `agent.NativeLaunch`, the `doctor` inventories and `issues.LaunchPreview`). `wails build` was not run.

## 5. Remaining limitations and NO-GO items

- **Full regression is pending:** the complete race suite, the tagged `agentmock` and `integration` suites, `wails build`, and CI on the final HEAD.
- **Native acceptance is pending:** the owner runs AEP-10 under the NATIVE runtime profile. No native inference was run in this pass.
- Claude enforcement is verified offline only, for Claude Code 2.1.332 and `claude-agent-acp` 0.115.0.
- Codex has no verified skill exclusion. Saved Codex exclusions refuse that role's Codex turns and Chat.
- MCP inventories are declarations only: connection state, account connectors, managed settings, Codex profiles and project trust are not verified.
- By the owner's decision, the work stays on the local `integration/pr147` checkout, which tracks `fix/m0.1-usage-reliability`, and is pushed fast-forward to it. `fix/m0.1-usage-reliability` remains checked out in `.worktrees/m01-crash-fix`, which was not touched.
- An independent review of this pass, and of the earlier M0.1 commits, is still required.
