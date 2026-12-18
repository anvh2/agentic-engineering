# Chat Decision Card

Status: **Current** as merged with the feature it describes (on `master` by 2026-12-18); not re-checked line by line by the documentation pass.

Native agents can ask the Owner a question in the middle of a turn: Claude's
`AskUserQuestion` tool and Codex's `request_user_input` both reach Antra as an
ACP **form elicitation** (`elicitation/create`, `mode: "form"`). Antra declares
the `elicitation.form` client capability when it starts an adapter, shows the
form inline in Chat as a **Decision Card**, and sends the Owner's answer back
so the agent continues. Without the capability the Claude adapter disables
`AskUserQuestion`, so Antra's declaration is what turns the feature on.

URL-mode elicitation is not supported and is not declared.

## What the Owner sees

A card in the agent's message, in the same frame as the permission card:

- the agent's message and one block per question, in schema order
  (`question_2` before `question_10`);
- a **single choice** shows radio buttons, a **multi choice** checkboxes, with
  the adapter's labels and descriptions unchanged;
- every choice question has an **Other** box when the adapter sent a
  `<key>_custom` text field (Claude does): a custom answer, or a note on the
  chosen option;
- text, yes/no and number fields are shown as the schema describes them
  (length, range and "whole number" limits are enforced by the runtime);
- **Send answer** (disabled until a required question, or at least one
  question, is answered) and **Skip**.

After the outcome the controls disappear and the card shows *Answered* with a
read-only summary, *Skipped*, *No answer in time*, *Stopped · no answer was
sent* or *The agent disconnected before an answer*. A refused answer (for
example too many choices) keeps the card open with the reason.

## Rules the runtime enforces

The Decision Card shares the permission card's lifecycle
(`acpclient.exchange` in `client.go`), so the rules are the same code:

| Case | Behaviour |
| --- | --- |
| Owner sends an answer that fits the form | Sent to the adapter as `accept` with the schema's shape (string, list, boolean, number); the turn continues. |
| Owner presses Skip | Sent as `decline`; Claude continues with no answer. |
| Value not offered, unknown field, wrong type, bound violated, required field empty | Refused (`the answer does not fit the question`); the form stays pending. |
| Duplicate or stale answer, other conversation, a permission option sent to a form | Refused; each request is bound to its conversation scope. |
| Stop, 10 minutes without an answer, adapter disconnect | Answered `cancel`; the turn reports the cause. |
| No one able to answer (no conversation scope), URL mode, or a schema Antra cannot show (nested objects, non-text constants) | Answered `cancel` at once; nothing is invented. |

The ACP SDK in use (`coder/acp-go-sdk` v0.13.5) already carries the elicitation
types as `Unstable…`; it does not decode the request's `sessionId`, so a form
belongs to the turn that is running on that adapter connection. Upgrading to
v0.20 is a separate change: it renames those types and changes `rawInput`,
update patches and integer widths used elsewhere.

Properties arrive as an unordered JSON object, so fields are ordered by key
with numbers compared as numbers.

## Where it lives

`app/internal/external/acpclient/decision.go` (schema parsing, validation,
`UnstableCreateElicitation`), `client.go` (shared `open`/`await`/`settle`),
`pool.go` (`RespondDecision`, capability), the chat service
(`RespondDecision`), the Wails binding
`HarnessConsole.RespondDecision(key, requestID, answer)`, and the frontend
(`services/chat-decision.ts`, `components/decision-card.ts`).

## Tests and how the Owner checks it

- `go test -race ./internal/external/acpclient -run 'Decision|Form'` drives an
  in-memory adapter that raises the form Claude builds: answer, decline,
  refused answers, stop, timeout, disconnect, concurrent conversations, an
  unshowable schema and a turn with no scope.
- `npm test` in `app/frontend` (`tests/chat-decision.test.mjs`) drives events,
  draft edits and the answer through the real console service.

Not covered by automated tests: a real model turn. To check by hand, open a
Claude agent chat and send: "Use the AskUserQuestion tool to ask me which of
two approaches to take, with options and a multi-select question, then tell me
what I chose." Expect a Decision Card; answer it and the agent repeats your
choice. Press Skip once, and Stop once while a card is open.
