# M1 — Runtime efficiency optimization

Tracking: #138, #140. PR #153 (branch `fix/m0.2-native-telemetry`). Candidate baseline: AEP-09 attempt 1 ([#140 comment](https://github.com/anvh2/agentic-engineering/issues/140), audit in PR #151). Related: PR #152 (Environment Doctor).

**Evidence classes used in this document:**

- **Measured offline:** request payloads recorded from the installed CLIs with no inference.
  - Claude Code 2.1.332 was pointed at a loopback fake API that refuses every model request.
  - codex-cli 0.174.0 was run as `codex debug prompt-input`.
- **Measured deterministically:** prompt bytes the runtime composes, recorded with AgentMock.
- **Estimate:** derived from the AEP-09 baseline; not measured.
- **Unverified:** native model behaviour, which only the owner's native benchmark can show.

No paid native inference was run.

## 1. Principle: native first

Both runtime optimization profiles launch each harness with everything the user configured. That includes tools, skills, plugins, apps, auto-memory, claude.ai connectors, MCP servers, authentication, project instructions, sandbox and permission rules.

- **NATIVE** is the default, and its launch is byte-for-byte unchanged (golden tests).
- **LEAN** (`LEAN/2`) reduces only Agentic Engineering's own overhead.
  - On Claude, the app's collaboration MCP server is `alwaysLoad`, so the six collaboration tools come with the first request instead of behind a ToolSearch round-trip.
  - On both harnesses, the runtime adds scoped reading guidance to the prompt.
  - It changes no Codex launch argument.

A native capability is turned off **only** by an explicit owner preference for a role, for example a Backend Developer role that excludes `ui-ux-pro-max`. A preference the harness cannot enforce is refused before launch, never silently dropped.

> **Correction of the first M1 revision (LEAN/1).** LEAN/1 turned off native capabilities automatically:
> - Claude auto-memory and claude.ai connectors;
> - Claude personal and synced skill descriptions;
> - Codex apps and plugins;
> - and it forced Codex `network_access=false` over the user's own config.
>
> All of that is removed. The version suffix changed, so a LEAN/1 session is never resumed.

## 2. Effective launch configuration: the contract with PR #152

The effective launch configuration combines, in order:

1. **Native defaults:** the user's harness configuration, never enumerated or changed by the runtime.
2. **Explicit role preferences:** today, skills excluded by name.
3. **The runtime optimization profile:** NATIVE or LEAN.

The contract lives in `app/internal/external/agent/isolation.go`:

| API | Purpose |
|---|---|
| `LaunchPreferences{ExcludedSkills []string}` | The owner's explicit overrides for one role and harness. The zero value inherits everything. |
| `ResolveLaunch(kind, lean, preferences) (LaunchConfig, error)` | Validates, sorts and deduplicates the overrides. Returns `ErrInvalidLaunchOverride` for a malformed name or more than 1024 names, and `ErrLaunchOverrideUnsupported` for an override the harness cannot enforce. |
| `LaunchConfig{Kind, Profile, ExcludedSkills}` | The single value used for both preview and execution. |
| `LaunchConfig.Native() NativeLaunch` | Exactly what the runtime applies: Claude `skillOverrides` (name → `"off"`), the Claude MCP `alwaysLoad` flag, and Codex `-c` overrides (none today). A preview renders this value. |
| `LaunchConfig.Fingerprint()` | The session compatibility key. It is the profile name when there are no overrides, otherwise `profile+skills:<sha256/8>`. |
| `issues.Config.RolePreferences` | `func(ctx, role, harness string) ([]string, error)`: the integration hook. Nil means native defaults. |

**Enforcement by harness:**

- **Claude:** exclusions are applied through `--settings {"skillOverrides":{…:"off"}}`. `--settings` outranks user, project and local settings. Measured offline: an excluded skill disappears from the skill listing in the first request (§5).
- **Codex:** there is no verified per-launch skill exclusion. Any exclusion is refused with `ErrLaunchOverrideUnsupported`, and the turn fails before Codex starts (`TestUnenforceableOverrideIsRefusedNotDropped`).

**Integration with PR #152, without changing it:**

- #152's `Registry.RoleSkillPreferences(ctx, role, harness)` has exactly the `RolePreferences` signature, so wiring it up is one line in `cmd`: `RolePreferences: registry.RoleSkillPreferences`.
- The harness strings `"CLAUDE"` and `"CODEX"` match `agent.Kind` and #152's `role_skill_preferences.harness` check.
- #152's preview should render `agent.ResolveLaunch(kind, lean, LaunchPreferences{ExcludedSkills: names}).Native()`. That is the same value execution uses, so it shows LEAN's `alwaysLoad` and the Codex refusal. Its current `PreviewClaudeRoleSettings` emits the same `skillOverrides` object.
- `RoleCapabilities.ValidateNativeSupport` in #152 refuses every harness. Under this contract, Claude is enforceable (verified offline) and Codex is refused.
- The identifiers don't collide: #152 adds `RoleCapabilities`, `NormalizeRoleCapabilities`, `PreviewClaudeRoleSettings`, `ErrRoleSkillExclusionUnsupported` and `capabilitySkillName` to package `agent`; this PR adds `LaunchConfig`, `LaunchPreferences`, `ResolveLaunch`, `NativeLaunch`, `ErrLaunchOverrideUnsupported`, `ErrInvalidLaunchOverride` and `launchSkillName`.

**Responsibility boundary:**

| Environment Doctor (PR #152) | Runtime optimization (PR #153) |
|---|---|
| Native capability discovery and diagnostics | Effective launch configuration (`ResolveLaunch`) |
| Role-scoped preferences and their storage (migration 037) | Provider-specific enforcement, or refusal |
| Configuration preview UI | `NativeLaunch`, the value the preview renders |
| Historical usage and recommendations | Session compatibility (`Fingerprint`) |
| — | Context and orchestration efficiency (§3) |

This PR adds no discovery, no preference store and no role management.

## 3. Findings and resolution

| # | Finding | Resolution | Evidence |
|---|---|---|---|
| G1/G2 | The cold first request carried a large native prefix (AEP-09). | **No automatic reduction.** Native capabilities are a user choice. Explicit role exclusions are enforced (Claude) or refused (Codex). Discovery and recommendations belong to #152. | `isolation_test.go`; `launch_config_test.go` |
| G3 | Claude deferred the collaboration tool schemas behind a ToolSearch round-trip. | The LEAN Claude MCP entry is `alwaysLoad`. | Measured offline: LEAN/2's first request lists all six `mcp__agentic_engineering__*` tools; NATIVE lists none. |
| G4 | A session could be resumed under another launch configuration. | A session is resumed only when its binary, **launch fingerprint** (profile and overrides) and bootstrap all match. The fingerprint is stored in the existing `execution_runs.launch` JSON under the key `launchProfile`, so **no migration** is needed. Records without one count as NATIVE. | `runner_test.go`; `round_trips_test.go`; `launch_config_test.go`; `isolation_test.go` |
| G5 | Agents reread `AGENTS.md`/`CLAUDE.md`. | The bootstrap says these files are already loaded for the working directory. This is guidance only. | Scenario `round1-simple` |
| G6 | Telemetry degradation was reported inconsistently. | Persistent Claude reports `TelemetryInvalidConfiguration` as the per-turn path does. | `isolation_test.go` |
| R1 | Agents spent requests on `get_objective`, `read_messages` and `claim_task`. | The runtime assigns the task (`core.AssignTask`: the same CAS transition, idempotent). New sessions get the objective, bounded to 12 KiB. Each turn gets its unread messages, bounded to 16 KiB and marked read only after a successful turn. | `tests/core/dispatch_test.go`; `round_trips_test.go` |
| R2 | Completion took separate steps. | The prompts name the task and revision, so `update_task SUBMITTED` and the handoff happen in one step. | `mock_e2e_test.go` |
| R3 | Generic "run all checks" steps contradicted issue limits. | Issue constraints take precedence. Commands are asked for only for build, test, lint and typecheck criteria. | `verification_test.go` |
| C1 | Resumed sessions were re-sent context they already held. | A resumed session gets only the delta. Director comments in the prompt aren't repeated, and the quoted review notice is condensed. | `round_trips_test.go`; `dispatch_test.go` |
| C2 | MCP mutation results echoed back their content. | They now return receipts (`{seq,id,to,created_at}` and `{id,status,owner,revision,updated_at}`), and `read_messages` drops `objective_id` from each message. | `server_test.go` |

## 4. Before and after orchestration

```
Before  Dev (Claude): ToolSearch → get_objective + read_messages → claim_task → work
                      → update_task SUBMITTED → send_message
        Rev (Codex):  get_objective + read_messages → checks (incl. developer-only) → submit_review
After   Runtime:      AssignTask · objective (new session) + unread messages in prompt
        Dev (Claude): work → update_task SUBMITTED + send_message (one step)
        Rev (Codex):  checks the criteria and issue allow → submit_review
        Resumed:      delta only
```

The calls the contract requires for the smallest complete turn:

| Role | Before | After |
|---|---|---|
| Developer | ToolSearch on Claude NATIVE; `get_objective`, `claim_task`, `update_task`, `send_message` | `update_task`, `send_message` |
| Reviewer | `get_objective`, `read_messages`, `submit_review` | `submit_review` |

Ownership, authorization, revisions, idempotency, transitions and the audit trail are unchanged. Developer → independent Reviewer → Human Acceptance is unchanged.

## 5. Revalidated evidence

**Offline first-request payload.** Same method as the first revision, 3 runs per arm, median shown:

| Arm | Request 1 | Tools in request 1 | Collaboration tools up front | `ui-ux-pro-max` listed |
|---|---|---|---|---|
| Claude NATIVE | 77,600 B | 12 (deferred) | no; needs ToolSearch | yes |
| Claude LEAN/2 | 78,163 B (+0.7%) | 18 | **yes** | yes |
| Claude LEAN/2 with explicit exclusion | 77,340 B | 18 | yes | **no** |
| Codex NATIVE | 87,281 B | — | — | — |
| Codex LEAN/2 | 87,281 B (identical) | — | — | — |

What the payload numbers show:

- **Agentic Engineering overhead saving.** LEAN/2's first request is not smaller. It carries the six tool schemas (+0.9 KB), and in exchange the ToolSearch request is no longer needed.
- **Native capability reduction.** This happens only by explicit choice: one excluded skill saved 0.8 KB.
- **The first revision's figures came from capability removal.** Its −20% (Claude, 77.2 KB → 61.6 KB) and −17% (Codex) were native capability removal (auto-memory, connectors, skill descriptions, apps, plugins), not Agentic Engineering overhead. Those figures are withdrawn as M1 savings.

**Prompt bytes the runtime composes.** Measured with AgentMock on one rejection followed by an approval, at `99d74b0` (before M1) and at this revision:

| Turn | Before M1 | After |
|---|---|---|
| Developer, new session | 2,511 B | 3,510 B |
| Developer, resumed (revise) | 1,705 B | 2,101 B |
| Reviewer, new session | 3,826 B | 5,175 B |
| Reviewer, resumed (re-review) | 2,498 B | 3,087 B |
| **Total** | 10,540 B | 13,873 B (+3.3 KB, about +0.8k tokens est.) |

The prompts grow because the objective, the task and revision, and the unread messages now arrive in the prompt instead of through tool calls. The bootstrap also gained three rules: the instruction-file note, the precedence of issue constraints, and that the runtime provides this context. Each removed round-trip saves a full re-read of the context, which is far larger.

**Estimates against AEP-09 attempt 1 (not measured):**

| | AEP-09 a1 | Estimated after | Basis |
|---|---|---|---|
| Developer requests | 7 | about 4 | ToolSearch, the objective/messages read and the claim removed; completion in one step |
| Developer processed tokens | 266k | 150–180k | about 3 early requests of 30–35k removed; +1k from the larger prompts |
| Reviewer requests | 8 | 6–7 | the objective/messages read removed; developer-only checks skipped where the issue limits them (task-dependent) |
| Reviewer processed tokens | 242k | 190–215k | 1–2 requests of about 28k removed; +2.4k from the larger prompts |
| **Total processed tokens** | 508k | **340–395k (about 20–35% fewer)** | the first revision's 30–45% assumed the LEAN/1 capability removal |

The cold native prefix (about 28k of Claude's 31.8k first-request cache write) stays as long as the user's own configuration stays. Reducing it is a role-preference decision supported by #152, not an M1 runtime default.

## 6. Decisions

- Native-first: no automatic capability reduction under any profile. Overrides are explicit, per role and harness, and enforced or refused.
- A single `LaunchConfig` is used for both preview and execution, and its `Fingerprint` keys session compatibility. Discovery and preference storage stay in #152.
- No migration: the fingerprint uses the existing `launchProfile` key of `execution_runs.launch`.
- `claim_task` keeps its single-winner contract; the trusted `AssignTask` is idempotent.
- The runtime never judges work.

## 7. Remaining limitations

- Native behaviour and the request and token reductions are unverified until the owner's benchmark.
- Claude's `skillOverrides` enforcement is verified offline for 2.1.332 only. Another version may change it, and the goldens pin argv only.
- There is no Codex skill exclusion until one is verified. Such a preference fails the turn.
- G5 is guidance, not enforcement.
- Composed prompts grow by about 0.8k tokens est. per four-turn round. This is offset only if the removed round-trips happen as estimated.
- T1–T4 (#149) still apply.
- The `RolePreferences` hook stays unwired until #152 merges.

## 8. Manual acceptance (owner, one lightweight task)

1. Restart the app on this PR's HEAD. In **Settings → Native harness profile**, choose **Lean** and save.
2. In a Mock/Test project, run a docs-only issue such as "Fix one typo in README.md", with Claude as Developer and Codex as Reviewer.
3. In the Tracer, check the developer's first turn:
   - there are no ToolSearch, `get_objective`, `read_messages` or `claim_task` calls;
   - `objective_context` is present, plus `unread_messages` if any messages were pending;
   - `update_task` and `send_message` happen in the same step;
   - personal skills, plugins and connectors are still listed natively.
4. Check the reviewer's turn: there are no `get_objective` or `read_messages` calls, and no developer-only checks run when the issue forbids them.
5. Request changes once. The revise turn should resume its session, without `objective_context`, and show the review notice as one line.
6. Compare requests, processed tokens and turn time with AEP-09 attempt 1: Developer 7 requests and 266k tokens; Reviewer 8 requests and 242k tokens.
