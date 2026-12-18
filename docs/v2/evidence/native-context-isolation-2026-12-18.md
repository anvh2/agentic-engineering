# Native context isolation for Claude (2026-12-18)

- **Branch:** `hardening/m1-alpha3` (PR #220), from `701cd092`.
- **Question:** a Claude Opus Direct Chat that only said "Hi" used 24,981 context tokens and cost $0.1177 (Messages 8.7k, Skills 6.2k). Where do they come from, and what can Antra remove without bypassing security or lowering engineering quality?
- **Decision:** ADR-008 amendment of 2026-12-18 ([decisions.md](../decisions.md)), owner choice "Strict".
- **Evidence class:** every token, cost and latency figure below is **real API usage** reported by Claude (`usage`, `total_cost_usd`, ACP `usage_update`), on this Mac, model `claude-opus-5-5`, Claude Code 2.1.332, `claude-agent-acp` 0.115.0, workspace = this repository's main checkout. "Input" is uncached input + cache read + cache write of the first model request. Composition comes from the request Claude Code records in its transcript (`api-request-shape`, `api-request-blob`), measured in bytes. `claude -p /context` was **not** used: in print mode it reported a constant 13.7k total while its categories changed between runs.

## 1. Root cause

The plain native harness is already at 24k; ACP and Antra add almost nothing.

| Run | Input tokens | Cost | Wall time |
|---|---:|---:|---:|
| `claude -p "Hi"` (CLI defaults) | 24,195 | $0.1220 | 2.5 s |
| `claude-agent-acp` standalone, defaults | 24,279 | $0.1237 | 2.3 s |
| Antra Direct Chat (Developer agent), base `701cd092` | 26,000 / 26,040 | $0.1102 / $0.1115 | 3.2 s / 8.9 s |
| Owner's report (Antra, Opus) | 24,981 | $0.1177 | — |

Composition of the default request (bytes, ACP session in this repository):

| Part | Bytes | Source |
|---|---:|---|
| Always-loaded tools | 29,340 | `ScheduleWakeup` 4,730, `AskUserQuestion` 4,664, `Agent` 4,264, `Bash` 3,666, `ReportFindings` 2,558, `ListAgents` 2,036, `Read` 2,000, `Skill` 1,865, `ToolSearch` 1,491, `Edit` 1,034, `Write` 694 |
| Skill listing | 18,824 | 38 skills: 9 user (`comfy*`, `ui-ux-pro-max`, `find-skills`), 13 bundled, 16 synced from claude.ai (`docx`, `pptx`, widget builders, …) |
| System prompt | 8,581 | includes the auto-memory section |
| Project instructions + auto-memory | 6,847 | `AGENTS.md` and `MEMORY.md` |
| Agent-type listing | 3,585 | for the `Agent` tool |
| Session context, attribution, environment, deferred-tool names, auto mode | ≈5,000 | native |

Inferred, not measured on the Owner's session: "Skills 6.2k" is the skill listing and "Messages 8.7k" the other reminders (project instructions, memory, agent listing, session context). After the first turn the claude.ai connectors (Gmail, Calendar, Docs) also add their deferred tools and server instructions.

## 2. What the native harness supports

Per-session, without touching the Owner's `~/.claude` files: flag settings (`--settings`, or `options.settings` through `claude-agent-acp`, a locked source that wins over user and project settings) and denied tools. Tested one lever at a time through `claude-agent-acp` (this client advertised no elicitation, so the adapter also removed `AskUserQuestion` in these rows):

| Variant | Input tokens |
|---|---:|
| Defaults | 24,279 |
| V1: `disableClaudeAiConnectors`, `skillListingMaxDescChars: 120` | 18,616 |
| V2: V1 + deny `ScheduleWakeup`, `ListAgents`, `ReportFindings` | 15,368 |
| V3: V2 + `skillListingBudgetFraction: 0.0001` (names only for user and synced skills) | 14,303 |
| V5: V3 + `autoMemoryEnabled: false` | 12,297 |
| V4: V3 + deny `Agent` | 11,743 |
| V6: V3 + auto-memory off + deny `Agent` (= STRICT/1) | 9,737 |

Rejected levers: `--disable-slash-commands` (also removes `/context` and every command), `disableBundledSkills` (removes `/code-review` and `/security-review` entirely), `--setting-sources project,local` (drops the Owner's permission rules), `--bare` (no OAuth login), `syncClaudeAiSkills: false` (changes and moves the Owner's files). There is no setting that defers a built-in tool.

## 3. After the change (Antra's own code path)

`TestNativeChatContext` (`app/tests/native/context_test.go`, tag `nativeacceptance`, `ANTRA_NATIVE_CONTEXT=1`) drives Antra's chat service and ACP pool against the real adapter and Claude. The same file ran on `701cd092` (before) and on this change (after): a new session with "Hi", then a follow-up in the same live session.

| Turn | Before input | After input | Before cost | After cost | Before time | After time |
|---|---:|---:|---:|---:|---:|---:|
| "Hi", run 1 | 26,040 | 11,498 | $0.1115 | $0.0957 (cold cache) | 8.9 s | 3.3 s |
| "Hi", run 2 | 26,000 | 11,458 | $0.1102 | $0.0471 | 3.2 s | 3.2 s |
| Follow-up, run 1 (all requests of the turn) | 60,556 | 25,931 | $0.1724 | $0.1301 | 5.3 s | 4.9 s |
| Follow-up, run 2 | 61,168 | 11,667 | $0.1769 | $0.0550 | 5.5 s | 2.5 s |

Execution path (`claude -p` with the arguments `ClaudeArgs` now builds): 24,195 → **9,653** input tokens, $0.1220 → $0.0790 with a cold cache, 2.5 s → 2.1 s.

The isolated prefix is identical across sessions in the same workspace, so later sessions read it from the prompt cache (run 2).

## 4. Target

- **Execution (`claude -p`): 9,653, under 10,000.**
- **Direct Chat: 11,458, not under 10,000.** The remaining request is 6.2 KB system prompt, 15.7 KB tools (`AskUserQuestion` 4.7 KB, `Bash` 3.7 KB, `Read`, `Skill`, `ToolSearch`, `Edit`, `Write`), 4.0 KB of this repository's `AGENTS.md`, 2.4 KB skill names, and the native session context. `AskUserQuestion` is what turns an agent's question into a Decision card, so it stays. Removing it was not measured through Antra. A repository with a shorter `AGENTS.md` lands lower.

## 5. Quality and security

- Kept: permissions and permission mode, sandbox, setting sources, `CLAUDE.md`/`AGENTS.md`, project MCP servers, hooks, every skill (listed and invocable), `AskUserQuestion`. With `Agent` denied the harness exposes `WebFetch` directly (verified in the recorded deferred-tool list), so fetching a page still works.
- Lost by decision: native subagents and auto-memory in Antra sessions. The Owner's own Claude Code keeps both.
- Independent QA: section 6.

## 6. Independent QA

**Not done yet.** The independent QA run (an agent that re-derives the numbers from the transcripts, runs a graded engineering task before and after through `TestNativeChatContext`, and checks permissions and the Owner's files) stopped at its start on 2026-12-18 at 23:34 when the account reached its 5-hour usage limit. It only recorded the state of the Owner's `~/.claude` files before its run. Until it runs, the quality of execution under STRICT/1 is **unverified**; the context, cost and latency figures above come from real API usage.

## 7. Reproduce

```
export GOTOOLCHAIN=go1.26.12 ANTRA_NATIVE_CONTEXT=1 \
  ANTRA_ACP_ADAPTER="$HOME/Library/Application Support/agentic-engineering/v2/adapters/claude/claude-agent-acp-0.115.0/claude-agent-acp" \
  ANTRA_CLAUDE=$(command -v claude) ANTRA_CONTEXT_PACK=<engineering-knowledge checkout> \
  ANTRA_CONTEXT_WORKSPACE=<repository> ANTRA_CONTEXT_OUT=/tmp/context.jsonl
cd app && go test -count=1 -tags nativeacceptance -run TestNativeChatContext ./tests/native/
```

Each run costs about $0.10 to $0.30. Composition: read the session's transcript under `~/.claude/projects/<workspace>/<session>.jsonl`.

## 8. Not verified

- The Antra desktop app itself after the change: the app is reloaded by `wails dev` when this change lands; measure one Direct Chat "Hi" there with the context meter.
- Issue execution end to end (Developer and Reviewer turns with the collaboration MCP tools) under STRICT/1.
- Codex: unchanged and not measured.
