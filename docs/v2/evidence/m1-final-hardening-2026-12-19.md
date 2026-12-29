# M1 final hardening, round 5: native harness control and acceptance (2026-12-19)

Branch `hardening/m1-final-staging`, from `hardening/m1-alpha3` at `aaa96acf` (PR #220), worktree `.worktrees/m1-final-staging` of the canonical checkout. **Nothing is committed, pushed, merged, tagged or applied to the Owner's checkout.** It supersedes the open-items table of [the 2026-12-18 handover](m1-final-hardening-2026-12-18.md) where they differ.

Four claims are kept apart throughout, because they are not the same thing:

| Claim | Meaning here |
|---|---|
| **Implemented** | The code exists in the staging tree. |
| **Tests passed** | A named test passes on the final staging tree (section 6), and for a fix, failed before it (**mutation-checked** where marked). |
| **Native verified** | Observed against the real Claude Code / Codex CLI on this Mac, read-only, no model call (**probe**), or by an authenticated native session (**none was run**). |
| **Outstanding** | Not done, not verified, or an Owner decision. |

A finding is called **Fixed** only with an implementation and a regression test. An audit without a failing case is **Audited**.

## 1. Method and constraints kept

- The Owner's checkout (clean at `aaa96acf`), `wails dev` (pid 37065), its vite watcher and the running `Antra.app` (pid 75454) were not touched; their uptimes were unchanged at the end. No `wails dev`, VS Code or Claude Desktop was used. All edits are in the staging worktree, outside `app/`, the directory Wails watches.
- No paid inference, no real PR, no external mutation. Native CLI use was `--version`, `--help`, `mcp list` and `codex mcp list --json` with and without a `-c` override, which are listings.
- Personal Claude/Codex configuration was not modified. Five `prunable` worktree registrations in the shared git metadata predate this work and were left alone because they may be Owner evidence (`git worktree prune` is the Owner's call).
- UI-to-backend evidence uses a jsdom page running the **real** controller (`src/main.ts`) against the **real** Go `IssueRuntime`/`HarnessConsole` handlers on a temporary data directory, through a loopback bridge (section 5). No second Antra instance is started and the WebView is not involved.

## 2. Findings

| ID | Area | Status | Summary |
|---|---|---|---|
| L-01 | Workspace link | **Verified, no defect** | Linking a folder with five repositories (one nested, one behind a symlink, one broken checkout) works UI to backend. The broken checkout is named in a notice, not dropped silently. |
| L-02 | Repository unlink | **Fixed** (UI) | Repositories found through a workspace folder were rendered with unlinking disabled and the folder offered only Rescan, so **no repository of a linked folder could be unlinked**; the rescan message itself said "unlink it". Per-repository Unlink and a confirmed "Unlink folder" now exist. Mutation-checked: the scenario fails on the old rendering. Backend tests could never see this. |
| P-05 | Repository unlink guard | **Verified existing fix** (`cf1404c1`) | Refused while an unfinished execution or incomplete delivery uses the repository. Store, service, `tests/execution` and QA-006 tests. The UI shows the refusal through the existing notice path; the UI path with a real running execution is not exercised (needs an agent). |
| H-01 | Native harness | **Fixed** | Claude `STRICT/1` was applied silently and unconditionally, and the Settings text claimed memory, connectors and MCP were kept. Now Owner-selectable (Native defaults / Optimized / Custom), with reason, impact, limit and session timing per lever, the fixed changes, and the effective launch. |
| H-02 | Role capability policy | **Fixed, Owner acceptance needed** | A legacy Codex skill exclusion refused every Codex turn. Now a **preference by default** (reported on the issue before any turn, in the chat, the preview and the turn span) and a **requirement by Owner choice** (the old refusal). Mandatory controls are unaffected. See ADR-008 amendment. |
| H-03 | Discovery | **Fixed** | One caller leaving a shared native `mcp list` run cancelled it for every other waiting caller (they got "cancelled"); a data race on the declared slice sat behind it; the run now stops only when the last caller leaves. |
| H-04 | Role capability | **Fixed (visibility)** | The MCP table separates native connection state from "In Antra sessions"; account connectors read "Excluded" when the lever is applied. |
| H-05 | Workspace | **Fixed** | `go.work` named symlinked paths (macOS `/var` vs `/private/var`), so Go saw the working directory outside the workspace. Closes the failing `TestGoWorkBuildsOneWorktreeAgainstAnother`. |
| K-01 | Knowledge enforcement | **Fixed (Owner choice)** | Direct Chat never injected the mandatory tier that Working injects, so those rules depended on the agent. The Owner can now inline that tier (default off, the 2026-12-18 design). |
| K-02 | Knowledge evidence | **Fixed** | Whether the agent read a document was unobservable in chat. `antra knowledge show` now notes the read and the chat records `knowledge.read.observed`; an available or listed document is not shown as read. |
| S-01 | Settings persistence | **Fixed** | A new Settings field would have been reset by every budget save (`SaveDesktop` overwrote the whole struct). The three new fields are preserved by it, and unset values from older builds decode to the old behavior. |
| S-02 | Settings read failure | **Fixed** | Launch resolution now reads settings; a store hiccup would have failed runs in progress or reverted the Owner's choice. The last known choices are reused. Caught by two existing fail-closed budget tests during the first full run. |
| O-01 | Observability | **Audited, no defect found** | Counters are nullable end to end; frontend totals keep `null`; SQL sums are paired with reporting-reply counts; chat cost is a per-session cumulative difference left unknown when it cannot be derived. Cancel, quota and concurrent-agent attribution have **no native evidence**; not claimed fixed or verified. |
| W-02 | Worktrees | **Verified existing fix** | `Retire` removes only a worktree matching the reviewed snapshot (undelivered changes are kept); Jest/Vitest collection is named; `go.work` leaves vendored modules alone; sibling checkouts outside scope are reachable; keep-isolated delivery keeps worktrees. Existing tests; not re-derived. |
| R-01 | Per-role MCP exclusion | **Deferred**, mechanism verified | Codex 0.174.0 honors `-c mcp_servers.<name>.enabled=false` in its own effective listing (**probe**). Delivering it needs role metadata, a preferences-signature change and the codex-acp startup-argument path for Chat; the latter cannot be verified without a native session, and a Working-only enforcement is what ADR-008 rejects. Not started. |
| R-02 | Per-role Claude MCP/plugin exclusion | **Deferred** | No per-server session switch exists for user-level servers (`--strict-mcp-config` is all-or-nothing and would need server configuration copied); an `enabledPlugins` overlay is unverified. Nothing simulated. |
| R-03 | Discovery speed | **Partial** | `claude mcp list` took 6 to 9 s here (it health-checks every server), `codex mcp list --json` under 1 s. Bounded at 20 s, process group killed, requests shared. Deliberately no result cache: a stale "Connected" is worse than a wait. A Refresh-bypassing short cache needs a binding signature change. |
| I-01 | Jira/GitHub issue sync | **Deferred, not M1** | No Jira code or document exists; `external/github` is git push and `gh` draft PR delivery only. Backlog, not implemented. |
| E-01 | Release | **Blocked (Owner)** | Signing secrets (D-01), entitlements (D-02), no native E2E. |

## 3. Implementation completed

### Native harness settings

- **Storage:** `settings.metadata.desktop.claude_isolation`, `claude_isolation_levers`, `require_skill_exclusions`, `inline_chat_knowledge` (existing JSON, no migration). Unset means Optimized, preferences, on-demand: exactly what every install did before. Written only by `SaveClaudeIsolation` and `SaveLaunchPolicy`; `SaveDesktop` preserves all of them.
- **Resolver:** `agent.ResolveLaunch` takes the Owner's `IsolationChoice` and `RequireExclusions`. Fingerprints: all levers `NATIVE+isolation:STRICT/1` (live sessions and stored turn records still match), none `NATIVE`, a subset `NATIVE+isolation:CUSTOM/1:<levers>`. A record written before levers existed and naming `STRICT/1` still means the full set.
- **Consumers:** Working turns (`--settings`, `--disallowedTools`), agent chat and the console (ACP `_meta.claudeCode.options`), the role launch preview and the Settings view call the same resolver. `launch.effective` is recorded on every Working turn span; a chat reads the settings once per turn.
- **Active sessions:** nothing is stopped or changed. The ACP pool key and the chat scope contain the fingerprint, so the next message of a conversation starts a new native session (earlier messages restored as a recap) and an issue's native session is not resumed under another fingerprint. The Settings page says this.

### Levers (Claude Code 2.1.332; figures are the 2026-12-18 one-session-each measurements on one Mac, not a guarantee)

| Lever | Native | Optimized applies | Mechanism | Measured first-request effect |
|---|---|---|---|---|
| Auto-memory | on | off | flag setting `autoMemoryEnabled: false` | about -2,000 tokens |
| Account connectors | on | off | `disableClaudeAiConnectors: true` | with 120-char descriptions about -5,700 |
| Skill listing | full descriptions | cut | `skillListingMaxDescChars: 120`, `skillListingBudgetFraction: 0.0001` | about -1,000 beyond 120 chars |
| Native subagents | `Agent` tool | denied | denied tool `Agent` | about -2,600 |
| Host-only tools | `ScheduleWakeup`, `ListAgents`, `ReportFindings` | denied | denied tools | about -3,200 |

Not levers, never options: permissions, sandbox, sign-in, approvals, setting sources, project instructions, project MCP servers, hooks, `AskUserQuestion`. The page also lists the fixed changes Antra makes (Antra MCP server, pre-approved Antra tools, sandbox and `acceptEdits` for implementing turns, worktree and `--add-dir`, model/effort/budget, session identity, read-only chat start, telemetry) and states none relaxes a permission. Codex has no levers; only its fixed changes are listed. The page text that said both profiles "keep memory, connectors, MCP servers" was false for Claude under `STRICT/1` and was corrected.

Initial context target (10,000 tokens): unchanged from 2026-12-18, execution (`claude -p`) 9,653 and Direct Chat 11,458 under Optimized; Native defaults is about 24,000 to 26,000 by the same measurement. **Not re-measured**: it needs paid native runs.

### Other implementation

- Discovery single-flight with a group-owned run context and waiter count (`doctor/native.go`); MCP table column.
- `go.work` resolves symlinks (`workspace/gowork.go`).
- Folder-source Unlink and Unlink folder (`projects.ts`, `controller.ts`).
- Inline mandatory knowledge (`KnowledgeContextRequest.InlineMandatory`) and observed reads (`reads.log`, `knowledge_reads.go`).
- UI: Native harness panel with two policies (`native-harness.ts`, bridge module), updated Team wording; bindings regenerated (`NativeHarnessSettings`, `SaveClaudeIsolation`, `SaveLaunchPolicy`).

## 4. Native capability compatibility matrix

Installed: Claude Code 2.1.332, Codex CLI 0.174.0, `claude-agent-acp` 0.115.0, `codex-acp` 2.13.0.

| Capability | Claude Code | Codex CLI |
|---|---|---|
| Discovery of MCP | `claude mcp list` + declared files. **Probe: discovery rows equal the CLI's, 6 s** (account connectors included) | `codex mcp list --json`. **Probe: discovery rows and enabled states equal the CLI's, under 1 s** |
| Discovery of skills / plugins | filesystem inventory; `claude plugin` CLI | filesystem inventory; `codex plugin` CLI. Not compared against the CLI in this pass |
| Per-session skill exclusion | Implemented through `skillOverrides`; **native effect Not run** | Not supported; preference (reported) or requirement (refused), by Owner choice |
| Per-session MCP exclusion | Not available for user servers; not implemented | `-c mcp_servers.<n>.enabled=false` honored (**probe**); not implemented (R-01) |
| Per-session plugin exclusion | Unverified; not implemented | Not verified; not implemented |
| Context levers | 5 levers via flag settings and denied tools; **native effect of each mode in Antra Not run** | None |
| Sandbox / permissions | Native, never relaxed | Native `workspace-write`, never relaxed |
| Resume | `--resume <id>`; refused when binary, version, workdir or fingerprint changed | `resume <id>`; same rule |
| Telemetry | OTLP loopback, authenticated | Not offered (no target) |

## 5. UI-to-backend reproduction

`frontend/tests/e2e/` (`npm run test:e2e`, opt-in because it needs Go): `go-bridge.mjs` starts `TestServeUIBridge` (in `cmd/application_test.go`), which starts the real issue runtime on a temporary data directory and serves the real `IssueRuntime` and `HarnessConsole` handlers over loopback JSON, with the same error text Wails gives the page. The folder picker and native dialogs stay scripted (they are the Owner's answers). `link-unlink.e2e.mjs` links a workspace folder of git repositories (one nested, one behind a symlink, one broken), checks the stored result and the notices, unlinks one, rescans, declines then accepts Unlink folder, and checks the disk. `native-harness.e2e.mjs` chooses modes and policies on the Settings page and reads the saved values and effective launch back, including that budget and isolation saves keep each other.

## 6. Tests and results

@@RESULTS@@

## 7. Outstanding

1. **No authenticated native session was run.** Real `claude -p` / `codex exec` turns, real permission and decision cards, native token counts, the effect of Native defaults and Custom on a real session, a real Direct Chat reading (or not reading) mandatory knowledge, and install from the DMG are **not verified**. No paid inference was authorized.
2. **Owner decisions:** accept the ADR-008 amendment; keep Optimized, preferences and on-demand as defaults (or choose differently in Settings); D-01 signing and D-02 entitlements; RC name (`v0.1.0-alpha.4` suggested).
3. **Quality of Optimized is unverified** by an independent graded run (the 2026-12-18 QA was blocked by quota). The panel makes the trade visible; it does not prove it is free.
4. R-01, R-02, R-03 (section 2); QA-04 (repositories linked with `~/` before alpha.3 keep the old path); C-02 and C-05 from the 2026-12-18 handover.
5. `golangci-lint` could not run locally (the installed binary was built with Go 1.25 and refuses this module, as on 2026-12-18); left to CI.
6. The UI refusal path for an unlink blocked by a running execution is covered by backend tests and the existing notice, not by a UI-to-backend scenario.

Internal alpha readiness: **conditional yes** (section 9). Public release readiness: **no**.

## 8. Owner acceptance checklist

- [ ] Read the staging diff (`git -C .worktrees/m1-final-staging diff hardening/m1-alpha3`) and the ADR-008 amendment.
- [ ] Accept or reject: saved skill exclusions are preferences by default, requirements by an Owner switch.
- [ ] After applying: Settings → Native harness shows Optimized and `STRICT/1`, the same effective launch as before; both policies off.
- [ ] Choose Native defaults, save, start a new chat: the context meter should read about 24k or more and the effective launch shows no settings or denied tools. Choose Optimized again.
- [ ] Choose Custom with one lever; the fingerprint shown is `CUSTOM/1:<lever>`.
- [ ] Projects → Repositories: link a folder with several repositories; each has Unlink, the folder has Unlink folder; nothing is deleted from disk.
- [ ] Team → role → MCP: the Claude table has an "In Antra sessions" column; connectors read "Excluded" under Optimized.
- [ ] Turn on "mandatory knowledge in the first message": a new chat's first reply is a paid check that the agent follows the rules; the chat trace lists observed reads when it is off.
- [ ] One authenticated native run of a small issue under Optimized (paid, Owner's call) to close outstanding item 1.

## 9. Safe application plan (no active session lost)

The change is Go and frontend code only: no migration, no settings rewrite, no data change. A running `wails dev` rebuilds the moment the files land, which restarts the app and drops live ACP sessions.

1. In Antra, let running issues finish or stop them; stop chats you care about (history is kept, native sessions are not).
2. Back up `~/Library/Application Support/agentic-engineering/v2` (this change has no migration).
3. After the Owner approves a commit in the staging worktree, fast-forward the canonical checkout's `hardening/m1-alpha3` to it (`git merge --ff-only hardening/m1-final-staging`) from a clean tree. `wails dev` watches `app/`, so this causes exactly one rebuild and reload; that is why step 1 comes first.
4. First launch: the same sessions, projects and conversations; Settings → Native harness reads Optimized.
5. Rollback is the previous commit; the stored keys are ignored by the old build.

The staging worktree path is `/Users/anvh/go/src/github.com/anvh2/agentic-engineering/.worktrees/m1-final-staging`.
