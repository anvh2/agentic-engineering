# Telemetry and usage accounting: root causes and evidence (2026-12-18)

Scope: Direct Chat (ACP) Session Monitor, `/usage`, stored reply usage and the
Insights Director Chat table. The figures' definitions are in
`docs/operations/telemetry-contract.md`. Adapter behaviour was read from the
published packages of the pinned versions (claude-agent-acp 0.115.0,
codex-acp 2.13.0). No native run was made in this round (no paid inference):
everything below is unit, build and adapter-source evidence.

## Root causes

| ID | Defect | Root cause | Fix |
|---|---|---|---|
| T1 | Session cost disappeared mid-turn, and a failed or quota-stopped turn could be recorded as a "reported" $0 share. | The ACP client replaced the whole `usage_update` on every notification. Claude sends `cost` only at a turn's result, so later updates erased it; and the cost left from the previous turn was taken as this turn's cumulative. | `mergeUsage` keeps the last cost when an update has none; `costFresh`/`CostCurrent` marks whether a cost arrived during this prompt; only a current cost is stored as this turn's cumulative. |
| T2 | A reply on a reused or resumed native session could be charged the session's whole cumulative cost, or have another session's total subtracted. | `LastSessionCost` looked up the conversation's last cumulative cost regardless of native session. | Store the native `session_id` with each reply's usage and look up the same session's last total. With no earlier total on a reused or resumed session the share is unknown. |
| T3 | Insights, Usage & Cost, Director Chat threw on render as soon as any chat usage existed. | The page read camelCase fields (`provider`, `inputTokens`, `costUsd`) but the binding returns Go's snake_case `ChatUsageRow` (`harness`, `input`, `cost_micro_usd`). The test fixture used the page's own shape, so it never caught it. | Map the binding's rows in `loadChatUsage`; the test now uses the Go shape. |
| T4 | Insights token sums looked complete when some replies reported no tokens. | `ChatUsage` used `coalesce(sum(...),0)` with no count of replies that reported tokens. | Add `token_replies`; the table shows "n reported tokens" and "Not reported" when none did. Header "Input" is now "Uncached input"; "Estimated cost" is now "Reported cost" (the values were never estimates). |
| T5 | Session Monitor showed "Input / output 2 / 218" for a cached "hi" and the cost as `0.046859700000000004 USD`. | The monitor showed `inputTokens`, which ACP defines as uncached input only, and printed the raw float. | Show total input (uncached + cache read + cache write) for the last turn, with cache read / write on their own line, and the cost as `$0.0469`. Storage keeps micro-USD. |
| T6 | A usage update for another ACP session would overwrite the chat's context figures. | Updates were not checked against the session id. | Ignore updates whose session id is not the prompt's session. No such update is sent today (Codex sends child-session usage only when the client advertises a capability Antra does not), so this is defensive. |
| T7 | A turn's tokens were dropped when the prompt ended with an error after the adapter had answered. | `Run` copied `response.Usage` only on success. | Copy it before the error return. Narrow: see the cancellation gap below. |

## Owner's PR #224 evidence, reconciled

Direct Chat "hi": context 11,570 / 1,000,000, input/output 2/218, cost
0.046859700000000004 USD.

- 2 is uncached input. Claude's adapter reports `inputTokens` without cache;
  the system prompt was served from or written to the prompt cache. Total
  input ≈ 11,570 − 218 = 11,352 = 2 + cache read + cache write. Context 11,570
  is the request's input plus output: occupancy, not a sum.
- 1,000,000 is what the adapter reported. Claude's adapter uses 1,000,000 as
  its default until Claude Code reports the model's window, so this may be the
  default rather than the model's window. UNVERIFIED: needs a native run that
  records the `size` of the last update of a turn.
- The cost is now shown as `$0.0469`; stored as 46,860 micro-USD.
- The model is shown as "Reported model" from the adapter's `_claude/model`
  key; Codex reports none (Unavailable).

## Before and after

- Insights with one stored Claude reply, using the old `chat-usage.ts` and
  the row shape Go returns: `renderChatUsage threw: Cannot read properties of
  undefined (reading 'toUpperCase')`. After: renders `6,000`, `$0.0450`,
  "Uncached input" (`tests/chat-usage.test.mjs`).
- Monitor, cached request (2 uncached, 9,000 read, 2,350 write, 218 out):
  before "2 / 218"; after "11,352 / 218" and cache "9,000 / 2,350"
  (`tests/acp-usage.test.mjs`).
- Cost 0.046859700000000004 USD: before `0.046859700000000004 USD`; after
  `$0.0469`; a cost under $0.0001 shows `<$0.0001`, not `$0.0000`.
- Second prompt that fails before Claude's result: before, the first turn's
  cost was kept as this turn's total and stored as a REPORTED share of $0;
  after, the share is unknown (`TestUsageUpdatesKeepTheLastReportedCost`,
  `TestReplyUsageKeepsWhatTheHarnessReportedAndNothingElse`).
- Two native sessions in one conversation: before, s2's total was subtracted
  from s1's; after, each is attributed against its own session
  (`TestReplyUsageAttributesCostPerNativeSession`,
  `TestLastSessionCostIsTheSameNativeSessionsLatestTotal`).

## Tests run

See the PR for the exact head SHA and CI. Locally on this branch:
`gofmt` clean, `go vet ./...` clean, `go test -race` on acpclient,
collaboration, sqlite, observability and api packages (results in the PR),
frontend `npm run typecheck`, `npm test` (40/40), `npm run build`.

## Known gaps and UNVERIFIED

- Cancellation: when a turn is cancelled, Antra cancels the prompt request and
  stops waiting, so the adapter's `cancelled` response and its usage never
  arrive. The reply has no usage row. Fixing this means waiting a short grace
  for the adapter's answer, which changes the cancel flow shared with the chat
  watchdog; left for a decision.
- Issue Session Monitor "Context window" is always Unavailable although both
  harnesses report a window. Not changed (process-path normalization).
- Resume: whether Claude's adapter restores the cumulative cost on resume
  (its source says the SDK continues from transcript totals) is UNVERIFIED.
  Either way, a resumed session with no recorded total is now unknown, not
  charged in full.
- 1,000,000 default window (above) is UNVERIFIED.
- Compaction: `used` drops to the post-compaction size per adapter source;
  cumulative cost is unaffected. Not run natively.
- No native Claude or Codex run, no macOS run.

## Round 2 (2026-12-19): QA round 1 findings

Mock, unit and build evidence only; no real Claude Code or Codex run (Owner's
constraint). Cancelled-turn tokens (TEL-QA-005) stay open by the Owner's
default: not in this change.

| QA ID | Root cause | Fix | Test |
|---|---|---|---|
| TEL-QA-007 | `reportedUsage` never set `Model`, so chat usage rows had an empty model. | Store `_meta["_claude/model"]` from the last context report; Codex reports none and stays empty. | `TestReplyUsageKeepsWhatTheHarnessReportedAndNothingElse` (model subtest) |
| TEL-QA-010 | Chat stored Claude Code's `total_cost_usd` as REPORTED while the issue path stored the same figure as ESTIMATED; labels differed ("Reported cost", "API estimate", "Estimated"). | One policy: it is Claude Code's API-price estimate, stored ESTIMATED on both paths and labelled "Estimated cost" / "API estimate" everywhere. | `TestReplyUsageAttributesCostPerNativeSession`, `tests/issue-commands.test.mjs`, `tests/direct-chat-results.test.mjs` |
| TEL-QA-009 | Go parsed neither Claude's `modelUsage[].contextWindow` nor Codex's `model_context_window`; the issue monitor hardcoded "Unavailable". | Parse both into `agent.Usage.ContextWindow`, store in `usage.metadata.context_window`, show the latest reported window. A turn that reports none stays Unavailable. | `TestClaudeModelUsageIsInvocationScoped`, `TestScanRolloutKeepsTheReportedContextWindowOfTheLatestTurn`, `tests/usage-totals.test.mjs` |

UNVERIFIED: that real Claude Code results carry `contextWindow` in
`modelUsage` and real Codex rollouts carry `model_context_window` for the
installed versions (shapes taken from the pinned adapters' sources and QA's
contract); needs one real run per harness on the Owner's Mac.
