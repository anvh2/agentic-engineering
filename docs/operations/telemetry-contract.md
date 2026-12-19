# Telemetry and usage contract

What each usage figure in Antra means, where it comes from and what the UI
shows when it is missing. Every figure is one of:

- **Reported**: sent by the harness or its ACP adapter and stored as sent.
- **Derived**: computed by Antra from reported figures, by the rule given here.
- **Unavailable**: not reported. It is stored as NULL and shown as
  "Unavailable" or "Not reported", never as 0.

Sources were checked against the adapter versions pinned in
`app/internal/external/acpadapter/manifest.go`: `@agentclientprotocol/claude-agent-acp`
0.115.0 and `@agentclientprotocol/codex-acp` 2.13.0, and the Go SDK
`github.com/coder/acp-go-sdk` v0.13.5.

## Direct Chat (ACP)

### Context window: `session/update` `usage_update`

| Field | Kind | Meaning |
|---|---|---|
| `used` | Reported | Tokens in the context window **now**, as of the adapter's latest model request. Claude: input + output + cache read + cache write of the latest main-agent request; after compaction it drops to the post-compaction size. Codex: `last_token_usage.total_tokens`. It is occupancy, not a sum over turns. |
| `size` | Reported | The window the adapter reports. Codex: the model's `model_context_window`. Claude: the window Claude Code reports for the model; **the adapter sends 1,000,000 as a default until Claude Code has reported it**, so a 1,000,000 seen on the first update of a session may be that default (UNVERIFIED natively). Antra never hardcodes or guesses a window. |
| `cost` | Reported, optional | The native session's **cumulative** cost. Claude sends it only on the update at a turn's result (`total_cost_usd`); updates during streaming, at compaction or for rate limits carry none. Codex never sends a cost. |
| `_meta["_claude/model"]` | Reported, optional | The model that produced the last assistant message (Claude only). Shown as "Reported model". |

Antra's ACP client merges updates: a newer update replaces `used`/`size`, and an
update without `cost` keeps the last cost. `CostCurrent` tells whether a cost
arrived during the current prompt. Updates for another session id are ignored.

### Turn tokens: `session/prompt` response `usage`

| Field | Kind | Meaning |
|---|---|---|
| `inputTokens` | Reported | **Uncached** input for the turn (all model requests of the turn). |
| `cachedReadTokens` | Reported | Cache reads for the turn. |
| `cachedWriteTokens` | Reported | Cache writes (cache creation) for the turn. |
| `outputTokens` | Reported | Output for the turn. |
| `totalTokens` | Reported | The adapter's sum of the four above. |
| Total input | Derived | `inputTokens + cachedReadTokens + cachedWriteTokens`; Unavailable if either cache count is missing. |

Example (Owner, Direct Chat "hi"): input/output 2/218 with context 11,570.
The 2 is uncached input only; the rest of the prompt was served from or
written to the cache, so total input is about 11,350 and context 11,570 is
that request's input plus its output. The figures agree; the old label
"Input" was wrong.

### Stored per reply (`usage` row with `message_id`)

| Column | Kind | Rule |
|---|---|---|
| `uncached_input`, `cache_read`, `cache_write`, `output` | Reported | From the prompt response; NULL when not sent. |
| `metadata.session_id` | Reported | The native ACP session id. |
| `metadata.cumulative.cost_micro_usd` | Reported | The session's cumulative cost, rounded to micro-USD, only if it was reported during this prompt and is in USD. |
| `model` | Reported | `_meta["_claude/model"]` of the last context report; empty for Codex, which reports none. |
| `cost_micro_usd` | Derived | This reply's share: cumulative less the last cumulative recorded **for the same native session**. `cost_kind` ESTIMATED, as on the issue path (see Cost policy). Unknown (NULL, `cost_kind` UNKNOWN) when: no cost arrived this prompt; the session was reused or resumed and no earlier total is recorded for it; the total went down. A fresh session's first reply takes the whole cumulative. |

A cancelled or stopped turn: Antra stops waiting for the prompt response when
the turn is cancelled, so its token counts are usually not received and the
reply has no usage row (counted as "no usage record"). The context update
received before the stop is kept.

## Issue executions (process path)

`internal/service/observability/usage.go` normalizes
Claude stream-json and Codex rollouts per turn into the same `usage` columns
(with `turn_id`), using the turn's own count or the delta of session
cumulative counters, and `peak_context` as the largest single-request input.
The context window the harness reports (Claude result `modelUsage[model].contextWindow`,
Codex rollout `token_count.info.model_context_window`) is stored per turn in
`usage.metadata.context_window`; the Issue Session Monitor shows the latest
one, or Unavailable when no turn reported it.

## Where each surface reads it

| Surface | Figure | Source |
|---|---|---|
| Direct Chat Session Monitor | Context | latest `usage_update` used / size |
| | Last turn input / output | prompt response: total input (derived) / output |
| | Last turn cache read / write | prompt response |
| | Session cost (API estimate) | latest reported cumulative cost, shown as `$0.0469` (display rounding only) |
| | Reported model | `_meta["_claude/model"]`, else Unavailable |
| `/usage` command | same as the monitor | same |
| Insights, Usage & Cost, Director Chat | Uncached input, cache read, cache write, output | sums of stored reply rows; replies that reported no tokens are counted apart ("n reported tokens"), and a harness with none shows "Not reported" |
| | Estimated cost | sum of known reply shares; "n of m replies reported a cost" when some are unknown |
| Tracer (issue executions) | uncached / cache read / cache creation | harness OTLP spans stored in DuckDB, kept as separate fields; the Direct Chat tracer is M1's work and not in this branch |

## Cost policy

Claude Code's `total_cost_usd` (and its per-model `costUSD`) is Claude Code's
own estimate at API prices, not a bill. Antra stores it as `cost_kind`
ESTIMATED on every path (chat and issues) and labels it "Estimated cost" or
"API estimate" everywhere. It is reported by the harness, so a missing figure
is "Not reported", never 0. Codex reports no cost.

Display rounding never changes stored values: cost is stored in micro-USD.
