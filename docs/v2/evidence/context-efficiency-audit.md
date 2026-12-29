# Context efficiency audit of agent chat (2026-12-17)

> **Follow-up 2026-12-18:** the native share was measured with real API usage and reduced by an isolated launch; see [native context isolation](native-context-isolation-2026-12-18.md). Section 5 below is answered there.

- **Branch:** `hardening/m1-alpha3`, from master `9e753657` (PR #216 merged).
- **Scope:** what Antra adds to a native Claude session in agent chat, against the reported ~35,126-token initial context of a Claude Opus chat. The native harness policy (system prompt, tools, skills, MCP, `CLAUDE.md`) is not changed.
- **Evidence classes:** **static** (the exact text Antra sends, captured by a Go test with the real `engineering-knowledge` pack, main `4a278a7`, role Developer, this repository as workspace) and **native** (authenticated Claude runs). **No native inference was run for this audit**, so every native token, cache, cost, latency and correctness figure below is **UNVERIFIED** until the Mac steps in section 5 are run.
- **Token method:** `ceil(bytes / 4)`, the estimate Antra itself shows. It is not the Claude tokenizer; English text usually lands within about 20% of it.

## 1. Where the initial context comes from

| Source | Owner | Before | After | Class |
|---|---|---|---|---|
| Claude Code system prompt, tools, skills, MCP, memory files, `CLAUDE.md` | native harness | about 32,500 tokens (35,126 reported minus Antra's share) | unchanged | UNVERIFIED breakdown; read with `/context` (section 5) |
| Antra opening (role, CLI pointer) | Antra | 165 B | 383 B | static |
| Knowledge pack header and role line | Antra | 249 B | 0 | static |
| Bootstrap documents (DNA, role, general, autonomy, security standards) | Antra | 9,014 B | 0 (read on demand) | static |
| Knowledge index | Antra | 715 B | 0 (read on demand) | static |
| Recap of earlier turns | Antra | only when the native session is new | unchanged rule, capped at 3,000 B (was 4,000 B) | static |
| `--- User request ---` header | Antra | 21 B | 21 B | static |

## 2. Antra overhead per turn (static)

Five turns: three in one live native session, one after a restart that resumes the native session, one after a restart that cannot resume it.

| Turn | Native session | Before | After |
|---|---|---|---|
| T1 first message | new | 10,164 B (about 2,541 tokens) | 404 B (about 101 tokens) |
| T2 follow-up | live | 664 B (about 166 tokens) | 0 |
| T3 follow-up | live | 664 B (about 166 tokens) | 0 |
| T4 after restart | resumed | 664 B (about 166 tokens) | 0 |
| T5 after restart | new | 10,543 B (about 2,636 tokens) | 783 B (about 196 tokens), of which recap 379 B |

The recap was already sent only to a new native session; that rule is kept and now asserted. Before this change every follow-up re-sent the knowledge index because each turn wrote the documents to a new temporary directory.

`TestAgentChatPromptBudget` (`app/tests/chat/prompt_budget_test.go`) keeps these properties: the first prompt adds at most 1,000 bytes, carries no knowledge document and names `antra knowledge show --required`; a live or resumed follow-up is exactly the Owner's words; the recap goes only to a new session. `TestAgentChatContextCapture` writes the captured prompts when `ANTRA_CONTEXT_PACK` and `ANTRA_CONTEXT_OUT` are set.

## 3. What changed

1. **Knowledge on demand in agent chat.** `BuildKnowledgeContext` gains `OnDemand`: no document body is injected; every selected document is written to a per-conversation directory (`<cache>/acp-knowledge/<digest>`) with `index.json`, bootstrap documents marked `required`. The directory is stable across turns, so follow-ups need no pointer.
2. **`antra knowledge list | show <id>... | show --required`.** A read-only CLI command that reads `ANTRA_KNOWLEDGE_DIR` (set for every agent chat process). It needs no socket and stays inside that directory.
3. **One short opening.** It names the role, points to `antra --help` for projects, team and issues, and requires `antra knowledge show --required` before design, code, review or tests. Without the Antra CLI it names the directory and its `index.json` instead.
4. **Follow-ups carry only the Owner's words.**
5. **Recap cap 3,000 B**, so a new session after a restart stays near the 1,000-token target in the worst case.

Not changed: the issue execution path (`runtime/instructions.go`), which already defaults to manifest-first loading; the session fingerprint (a pack revision change still starts a new native session); permissions and sandbox.

## 4. Trade-off and open decision

The bootstrap is no longer in the prompt. For engineering work the agent reads it with one CLI call, so those ~2,300 tokens move into a tool result instead of disappearing; the saving is real for every chat that is not engineering work and for every follow-up. The risk is an agent that skips the required read. This departs, for agent chat only, from the `AGENTS.md` rule that mandatory bootstrap is injected. The rule is left as is for the founder to decide:

- keep on-demand (this branch), after the native A/B in section 5 shows no loss of correctness; or
- inject only the security and autonomy standards (about 5 KB, about 1,250 tokens), which misses the 1,000-token target.

Known follow-up: per-conversation knowledge directories are not removed when a conversation is archived (a few kilobytes each).

## 5. Native benchmark to run on a Mac (UNVERIFIED until run)

Same Claude Opus model as the 35,126-token report, same workspace (a clean clone of this repository), same native configuration (no extra MCP servers, same `CLAUDE.md`), Antra built from this branch and from `9e753657`.

1. **Claude CLI.** In the workspace: `claude -p "Review how the chat asks for permission before a tool runs." --output-format json --model <model>`. Record `usage.input_tokens`, `cache_creation_input_tokens`, `cache_read_input_tokens`, `output_tokens`, `total_cost_usd`, `duration_ms`. Then run `claude` interactively, type `/context`, and record the breakdown (system prompt, tools, MCP tools, memory files, messages).
2. **Claude ACP standalone.** In Antra's console chat (which sends the text alone), send the same message; record the same fields from the session transcript under `~/.claude/projects/<workspace>/` (the `usage` of the first assistant message) and the wall time.
3. **Antra agent chat, before and after.** Send T1 to T3 to a Developer agent, then quit Antra and send T4. Record the same fields per turn, plus whether the agent ran `antra knowledge show --required` before engineering work.
4. **Correctness.** For T1, check that the answer cites the permission broker accurately and that, for a small code change request, the agent follows the security and autonomy standards. Compare before and after.

Expected if the static result holds: Antra's initial share drops by about 2,400 tokens; follow-ups add 0; the native ~32,500 stays the same in all three runs.
