# M1 — Runtime efficiency optimization

Tracking: #138, #140. Branch: `fix/m0.2-native-telemetry`. Candidate baseline: AEP-09 attempt 1 ([#140 comment](https://github.com/anvh2/agentic-engineering/issues/140), audit in PR #151).

**Evidence class.** Everything here is deterministic. It comes from unit tests, AgentMock execution tests, MCP handler tests and offline probes of the installed CLIs. The probes sent requests to a loopback fake API endpoint (Claude Code 2.1.332) or used `codex debug prompt-input` (codex-cli 0.174.0). **No native inference was run.** All token, request and time reductions below are **estimates**. The owner's native benchmark measures the real values.

## 1. Findings and resolution

| # | Finding (M1.1 / AEP-09) | Resolution | Evidence |
|---|---|---|---|
| G1 | Claude's cold first request carried about 28k tokens of unrelated personal configuration: auto-memory, claude.ai connectors, personal and synced skills. | LEAN sends one `--settings` object that sets `autoMemoryEnabled:false` and `disableClaudeAiConnectors:true`. It adds name-only `skillOverrides` for skills discovered under `~/.claude/skills` and `~/.claude/skills/synced/*/manifest.json`: names are validated, sorted and capped at 256, and manifest reads are bounded. Nothing is hardcoded and no personal file is written. | `isolation_test.go`; the probe's first request shrank from 77,205 to 61,630 bytes (−20%): system prompt −2.6 KB, injected context −13.8 KB. |
| G2 | Codex loaded apps and unrelated plugins. | LEAN adds `-c features.apps=false -c features.plugins=false` on both the `exec` and `app-server` transports. Configured MCP servers, the sandbox, approvals, authentication and project instructions are unchanged. LEAN keeps the network denied, the same as NATIVE. | `isolation_test.go`; the probe's prompt input shrank from 87,703 to 73,139 bytes (−17%). |
| G3 | Claude deferred the AE MCP schemas behind a ToolSearch round-trip. | The LEAN MCP config marks the `agentic_engineering` server `alwaysLoad`, so its six tools are loaded up front. | The probe's first LEAN request already lists all six `mcp__agentic_engineering__*` tools; the NATIVE request lists only `ToolSearch`. |
| G4 | A session could be resumed under a different launch profile or bootstrap. | A session is resumed only when its binary, launch profile and bootstrap instructions all match. The profile is read from the `launch` JSON of the session's latest execution run, so **no migration is needed**. A session recorded before this change counts as NATIVE. | `runner_test.go` (TestResumesSessionFollowsTheTurnRule); `round_trips_test.go` (TestProfileChangeBetweenTurnsStartsANewSession); `isolation_test.go` (persistent restart on a profile change). |
| G5 | Agents reread `AGENTS.md` and `CLAUDE.md` even though the harness had already loaded them. | The bootstrap now says these files are already loaded for the working directory. Other repositories' files are read only when present and not already in context. This is guidance, not enforcement. | Scenario `round1-simple` instruction expectations. |
| G6 | Telemetry degradation was reported inconsistently. | An invalid Claude telemetry configuration now marks the turn `TelemetryInvalidConfiguration` on both the per-turn and the persistent path. | `isolation_test.go` |
| R1 | Agents spent round-trips on `get_objective`, `read_messages` and `claim_task`. | The runtime assigns the task through `core.AssignTask`, the same transition and owner as `claim_task`; it is idempotent and conflicts if another participant owns the task. A new session gets the objective, bounded to 12 KiB with any cut marked. Each turn gets the participant's unread messages, bounded to 16 KiB with an overflow notice. | `tests/core/dispatch_test.go`; `round_trips_test.go`; `dispatch_test.go` |
| R2 | Completion and reporting took separate steps. | The implement, revise and handoff prompts give the task ID and expected revision. They ask for `update_task SUBMITTED` and the `send_message` handoff in the same step. | `mock_e2e_test.go` (the scripted agent uses only the prompt) |
| R3 | Generic "run all checks" instructions contradicted issue-level restrictions (AEP-09 priority 2). | Issue constraints take precedence. Verification instructions ask for commands only for build, test, lint and typecheck criteria; other criteria cite inspection evidence. The reviewer is told that steps specific to the assignee's worktree do not apply to its snapshot. LEAN guidance no longer says "Run all required checks". | `verification_test.go`; scenario fixtures |
| C1 | Resumed sessions were sent context they already held. | A resumed session gets only the delta: no objective, and none of the unread messages already fetched. Director comments already in the prompt are not repeated. In a revise turn, the review notice whose findings are quoted is condensed to one line. | `round_trips_test.go`; `dispatch_test.go` |
| C2 | MCP mutation results echoed back the content the agent had just sent. | `send_message` returns `{seq,id,to,created_at}`. `claim_task` and `update_task` return `{id,status,owner,revision,updated_at}`. `submit_review` returns `{id,verdict,created_at}`. `read_messages` no longer repeats `objective_id` on each message. Errors, identifiers, revisions and pagination are unchanged. | `server_test.go` |

**Message cursor safety.** Injected messages are marked fetched only after the turn succeeds, and only through the last message injected. The cursor never moves backwards. Any message that does not fit stays unread, and the agent is told to read it. A failed turn loses nothing (TestInjectedMessagesStayUnreadWhenTheTurnFails). A fetched message is still not an acknowledged one, as ADR-004 requires.

## 2. Before and after orchestration

Before (AEP-09, first turn of each role):

```
Developer (Claude): ToolSearch → get_objective + read_messages → claim_task
                    → work → update_task SUBMITTED → send_message handoff
Reviewer  (Codex):  get_objective + read_messages → inspect / run checks
                    (including the developer's own verification steps) → submit_review
```

After (LEAN):

```
Runtime:            AssignTask (trusted claim) · objective + unread messages in the prompt
Developer (Claude): work → update_task SUBMITTED + send_message handoff (one step)
Reviewer  (Codex):  inspect / run only the checks the criteria and issue allow → submit_review
Resumed turns:      only the delta (findings, new messages); no objective
```

Ownership, authorization, revisions, idempotency, state transitions and the audit trail are unchanged. The assignment uses the same CAS transition as the agent's claim. Judgment and review stay with the agents. Developer → independent Reviewer → Human Acceptance is unchanged.

## 3. Estimated reductions (estimates, not measurements)

These are derived from the AEP-09 candidate baseline and the probe byte counts, assuming about 4 bytes per token:

- **Requests.**
  - Developer: about 7 → 4. It drops ToolSearch, the objective/messages read and the claim, and merges completion into one step.
  - Reviewer: about 8 → 6–7. It drops the objective/messages read and skips verification steps that are not its own.
- **Processed tokens.**
  - Developer: about 266k → 120–160k. Three early requests of about 32k each are removed, and LEAN takes about 3.9k off each remaining request.
  - Reviewer: about 242k → 160–190k. One or two requests of about 24–30k are removed, and LEAN takes about 3.6k off each request.
  - **Total: about 508k → 280–350k, a 30–45% reduction.**
- **Initial prompt** (bytes per first request, from the probes): Claude −15.6 KB (−20%); Codex −14.6 KB (−17%).
- **Agent time.** Fewer requests should shorten the 21 s developer turn roughly in proportion. The 82.5 s reviewer turn is model-bound; it shortens only where the resolved instruction conflict removes checks. No number is claimed.

Limitations carried from AEP-09: a single docs-only run with no variance data, and the T1–T4 telemetry gaps (#149).

## 4. Decisions

- **NATIVE stays the default and is byte-for-byte unchanged.** Golden tests pin its Claude per-turn and persistent arguments, its MCP config and its Codex `exec` and `app-server` arguments, all proven against the previous HEAD.
- **No database migration.** The session's launch profile is derived from the existing `execution_runs.launch` JSON.
- **The runtime does not judge work.** `AssignTask`, `UnreadMessages` and `MarkFetched` carry the same checks and leave the same records as the agent tools. Review verdicts, evidence and acceptance are untouched.
- **`claim_task` keeps its single-winner concurrency contract.** Idempotency lives in the trusted `AssignTask`, not in the agent tool.
- **Claude plugins and project skills are kept.** LEAN overrides only personal and synced user skills, by name. Codex `features.plugins=false` disables plugins but keeps configured MCP servers.

## 5. Remaining limitations

- Native behaviour is unverified. In particular, it is unverified whether Claude honours every `skillOverrides` entry, and whether either CLI changes its config precedence in another version. The goldens pin argv only.
- G5 is guidance. A model can still reread instruction files.
- A session started before this change has no recorded profile and counts as NATIVE, so a LEAN execution starts one new session after the upgrade.
- MCP clients that relied on echoed bodies or summaries must read them with `read_messages` or `get_objective`.
- T1–T4 (#149) still limit Codex tool attribution and MCP result-size telemetry.

## 6. Manual acceptance (owner, one lightweight task)

1. Restart the app on this branch's HEAD, then in **Settings → Native harness profile** choose **Lean** and save.
2. In a Mock/Test project, start a docs-only issue, for example "Fix one typo in README.md", with Claude as Developer and Codex as Reviewer.
3. In the Tracer, for the first developer turn, check these:
   - no `ToolSearch`, `get_objective`, `read_messages` or `claim_task` calls;
   - the prompt parts include `objective_context` and, if any messages are pending, `unread_messages`;
   - `update_task` and `send_message` happen in the same step;
   - the first request's cache write is well below 31.8k.
4. For the reviewer turn, check that there are no `get_objective` or `read_messages` calls, and that no developer-only checks run when the issue forbids them.
5. Request changes once. Check that the revise turn resumes the session, has no `objective_context`, and shows the review notice as one line.
6. Compare requests, processed tokens and turn time with AEP-09 attempt 1 (Developer 7 requests and 266k tokens; Reviewer 8 requests and 242k tokens).
