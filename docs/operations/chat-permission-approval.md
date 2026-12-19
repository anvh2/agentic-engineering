# Chat permission approval

Native agents in Chat (Claude through `claude-agent-acp`, Codex through
`codex-acp`) ask for permission before some tool calls. Antra now holds that
request open and asks the Owner in the conversation, instead of refusing it.

## What the Owner sees

When the agent asks, its message in Chat shows a card titled **Waiting for
your approval** with:

- the tool call title the adapter reported, and its kind (for example `edit`);
- **Requested action**: the tool input the adapter sent, clipped to 2 KiB;
- one button for each option the adapter offered, with the adapter's own
  labels (usually *Allow once*, *Always allow*, *Reject*). Antra never adds,
  renames or removes options.

The activity line reads "Waiting for your approval" until a decision. After a
decision the buttons disappear and the card shows the outcome: *Approved*,
*Declined*, *No decision in time*, *Stopped · nothing was approved*, or *The
agent disconnected before a decision*.

## Rules the runtime enforces

| Case | Behaviour |
| --- | --- |
| Owner picks an option | The option id is sent to the adapter as ACP `selected`; the turn continues. |
| Option id not offered for that request | Refused ("the agent did not offer this choice"). |
| Duplicate or stale decision (already answered, expired, turn ended) | Refused ("no longer waiting"). |
| Decision from another conversation | Refused: each request is bound to the conversation scope that raised it (`chat:<agent>:<harness>:<project>:<conversation>`). |
| Owner presses Stop while a request waits | The request is answered ACP `cancelled`; the turn ends "Stopped while waiting for your approval. Nothing was approved." |
| No decision within 10 minutes | Answered `cancelled`; the turn ends with "No decision was made on the approval request in time". |
| Adapter disconnects while waiting | Request released; the turn reports the disconnect. |
| A turn with no one able to answer (no conversation scope) | Answered `cancelled` at once, never approved; the turn explains that this conversation cannot answer approval requests. |
| Two conversations waiting at once | Each is answered independently. |

Implementation: `app/internal/external/acpclient/permission.go` (registry of
pending requests), `client.go` (`RequestPermission` waits without holding the
client lock; `endPrompt` waits until every released request has recorded its
outcome), `pool.go` (`RespondPermission`), the chat service
(`RespondPermission`, `turnError`), the Wails binding
`HarnessConsole.RespondPermission(key, requestID, optionID)`, and the
frontend (`services/chat-permission.ts`, `components/chat-view.ts`).

The adapter's own sandbox and permission mode are unchanged, and approving a
request only answers that request. Antra sets `INITIAL_AGENT_MODE=read-only`
for both adapters; codex-acp reads it, but claude-agent-acp 0.115.0 does not,
so a Claude chat runs in the Owner's own Claude Code permission mode (for
example `acceptEdits` from `~/.claude/settings.json`). Each approved,
declined or unanswered card is stored in the conversation as an approval
record; the values typed into a Decision form are not stored.

## Why a turn stopped

Chat now keeps the first cause instead of one generic message:

| Cause | Message (start) |
| --- | --- |
| Owner pressed Stop | "Stopped. The turn was cancelled at your request." |
| Chat time limit (`AE_CHAT_TIMEOUT`, 60 min) | "The turn reached the chat time limit (…) and was stopped." |
| Chat time limit while a request waits for the Owner | "The turn reached the chat time limit (…) while waiting for your approval and was stopped. Nothing was approved." |
| No update from the agent (`AE_CHAT_SILENCE`, 10 min; paused while a request waits for the Owner) | "<agent> sent nothing for … , so the turn was stopped." |
| No answer to a request (approval timeout, 10 min) | "No decision was made on the request in time, so <agent> stopped this turn." |
| Antra closed during the turn | "Antra closed while this turn was running." |
| Owner declined | "You declined the request, so <agent> stopped this turn." |
| Adapter needs sign-in (ACP error -32000) | "<agent> needs you to sign in again." |
| Other adapter error | "<agent> reported an error (code N): <adapter message>" |
| Adapter process exited | "The <agent> adapter exited unexpectedly during the turn." |
| Adapter cancelled with no approval involved | "ACP stopped: cancelled. The adapter did not report why." |

When the turn already had a native session, a stopped turn ends with "Send a
message to continue in the same session." The session ID is kept with the
conversation, so the next message resumes it. An idle session that
`AE_ACP_IDLE_TIMEOUT` (10 min) closed between turns is resumed the same way
and is not an error. Stopping cancels the prompt first and gives the adapter
two seconds to finish before its process is closed.

Adapters may send notifications Antra does not implement, such as
`auth/status_update`. Ignoring them is correct per JSON-RPC; they are now
logged at debug level instead of as errors.

## Tests

- `go test -race ./internal/external/acpclient -run 'Approval|Rejection|Duplicate|StopWhile|Unanswered|Disconnect|Concurrent|WithoutApproval|Clip|PermissionDenial|Unknown'`
  runs an in-memory ACP adapter that asks for permission the way the real
  adapters do: approve and continue, reject, duplicate/invalid/stale/foreign
  decisions, stop while waiting, timeout, disconnect, concurrent
  conversations, turns without a scope.
- `go test -race ./internal/service/collaboration/chat` covers decision
  routing and every stop message.
- `npm test` in `app/frontend` (`tests/chat-permission.test.mjs`) covers the
  card, its outcomes, escaping, and that a chat with no request carries no
  dispatchable choice.

Not covered by automated tests: a real Claude or Codex adapter on macOS.
See the manual check in the M1 hardening report.
