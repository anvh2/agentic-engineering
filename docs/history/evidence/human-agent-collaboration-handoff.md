# Human–Agent Collaboration: handoff

> **Historical** (dated 2026-12-06). Kept as evidence; may not match `master`. Current docs: [map](../../README.md).

Branch `feat/v2-runtime-efficiency-observability`, PR #83. Issues #119, #120, #121 and #126 (V1 monitoring part).
Written 2026-12-06. Head at the time of writing: `b431e43`.

This records what was built, how it fits together, what was verified and what was not, and what the owner must still
accept on the desktop. Repository evidence wins over this document: check the commits named here before relying on a
claim.

## 1. Status

| # | Task | Commit | Implemented | Automated evidence |
| --- | --- | --- | --- | --- |
| 1 | Conversation persistence and execution integration | `bbefbed` | Yes | AgentMock execution tests, SQLite store and migration tests, one mutation check |
| 2 | Conversation query service | `45d72ce` | Yes | AgentMock execution test, bindings test, frontend typecheck and build |
| 3 | Agent steering and session continuity | `04dfbd2` | Yes, plus one pre-existing defect fixed | Three AgentMock execution tests, one regression test |
| 4 | Message delivery and interaction UI | `59dde22` | Yes | One AgentMock execution test, one SQLite store test |
| 5 | Monitoring commands | `a62bfd5` | Yes | Deterministic node test, run in CI |
| 6 | UI completion | `b431e43` | Yes, except owner UX approval | Deterministic node test, run in CI |

`4a043fd` (Delivery Management schema, migration 032) sits between 4 and 5. It belongs to the other agent.

Implemented and unit or integration tested is not the same as accepted. Section 7 lists what only the owner can confirm
on the desktop. Nothing here was run against a real Claude or Codex session.

## 2. Approved decisions and how each is met

| Decision | Where it lives |
| --- | --- |
| One persistent conversation per issue | `issue_conversations` and `issue_conversation_objectives` (migration 030). A fresh start adds an objective to the same conversation. |
| Done moves to Archived, history kept | The chat sidebar groups `DONE` issues as archived. Nothing is deleted. |
| Archived is read-only; reopening does not start execution | `comment` refuses a Done issue. The composer shows "Archived · Read-only" and a Reopen action that only changes the board status. |
| Retry and Start fresh keep history, attempts distinguished | Every message carries its attempt. A fresh start moves to a new objective but the same conversation. |
| Session Monitor shows independent participants | Unchanged from the earlier work in `renderIssueSessionMonitor`. |
| Comments and Conversation share one delivery path | Both call `issues.Service.comment`. A comment written in Working appears in Chat after the next refresh. |
| Conversation shows communication only | The query reads `messages`. No run events, tool calls or terminal output are involved. |
| Monitoring-only slash commands | `/status`, `/usage`, `/context`. Anything else starting with `/` is refused. |
| `/compact` and state-changing commands deferred | Refused with an explanation; never sent as a prompt. |

## 3. Data model

### 3.1 `messages` is the single source of truth (migration 031)

The first design added a table `issue_conversation_messages`. The owner rejected it as a duplicate of `messages` and of
`idempotency_key`, so it was removed before it reached `origin`. The pushed design adds two nullable columns:

- `messages.issue_id` references `issue_conversations(issue_id)`. It is NULL for standalone coordination messages.
- `messages.execution_attempt_id` references `execution_attempts(id)`. It is NULL when the attempt is unknown.

Both are written once, in the same `INSERT` that creates the message (`sqlite.Coordination.InsertMessage`):

- A Director message takes the issue and attempt named by `coordination.MessageBinding{IssueUID, Attempt}`.
- An agent message takes both from the run that wrote it (`execution_runs.turn_id`).

Idempotency reuses `idempotency_key`. The unique index `uq_messages_issue_id_idempotency_key_human` makes one Director
request create one message across every objective of an issue, so retry, Start fresh and an objective change cannot
duplicate it. `core.PostIssueMessage` looks the request up first and returns the original; the same ID with a different
body is a conflict. The replayed request still reaches the new native sessions through the pending queue.

Agents are not covered by the issue-wide index. Each agent session chooses its own keys, so the same key can legitimately
repeat across objectives. Their keys stay unique per objective, as before.

**Backfill, and what it does not do.** Existing messages get `issue_id` from the recorded objective-to-conversation link.
The first Director message of a request keeps it; replayed copies stay as plain coordination history with no owner.
`execution_attempt_id` is filled only for agent messages with run evidence. Director messages written before this change
keep an unknown attempt. Nothing is inferred from timestamps. An unknown attempt is reported as attempt `0` and shown as
"Unattributed messages".

**Boundary note.** Before this change no coordination table referenced issue or execution tables. The link is optional
and nullable, and follows the existing `RunBinding` precedent, so standalone MCP coordination is unaffected. If a
standalone-coordination boundary is ever enforced at schema level, this is the first thing to revisit.

### 3.2 Delivery state (migration 033)

`message_deliveries` has one row per Director message and recipient, with status `QUEUED`, `DELIVERED` or `FAILED`, the
carrying `turn_id` and a failure reason. Messages written before it have no rows, so their delivery is unknown and the UI
shows nothing for them.

| State | Meaning |
| --- | --- |
| `QUEUED` | Written, waiting for the recipient's next native turn. |
| `DELIVERED` | A turn that carried the message succeeded. |
| `FAILED` | The turn that carried it failed. The message stays queued in the checkpoint. |

A turn the Director or a shutdown interrupted does not fail the delivery. Delivery is at least once: the checkpoint is
written after the turn, so a crash in between can carry a message twice. The status is still truthful.

### 3.3 Checkpoint additions

Both are additive and old checkpoints still load.

- `pending` entries are now `{seq, body}`. A bare string from an older checkpoint is read as a body with no sequence.
- `receipts` maps a request ID to its digest, delivery and recipients. A repeat returns the original answer. The same ID
  for a different body, attempt or participant set returns `erp.Conflict`. Receipts survive retry, fresh start and
  restart.

## 4. Runtime and API

| Piece | Location |
| --- | --- |
| Conversation query | `issues.Service.Conversation`, `IssueRuntime.IssueConversation(projectID, issueID, attempt, beforeSeq, limit)` |
| Page bounds | Default 50, at most 200, oldest first within a page, `hasMore` and per-attempt counts included |
| Project scope | An issue of another project is `ErrNotFound`. An issue that never ran returns an empty page. |
| Steering | `SendConversationMessage(issueID, requestID, body, attempt, agentIDs)`. A stale attempt, an unknown or repeated participant and a Done issue are `ErrInvalidRequest`. |
| Delivery tracking | `internal/service/issues/delivery_state.go` |
| Store contract | `store.Executions` (`ConversationMessages`, `ConversationAttempts`, `SaveMessageDeliveries`) and `store.Messages.FindIssueMessageReplay` |
| Stores | SQLite in `store/sqlite/conversations.go`; the in-memory store mirrors it for the mock end-to-end test |

`Get` and `List` no longer embed conversation history (`Execution.ConversationMessages` was removed). `List` also stopped
loading messages it discarded. The chat page reads the newest page when a conversation is shown, re-reads only that page on
execution updates, and loads older messages on demand.

### Defect fixed on the way (pre-existing)

After any assignee turn the runtime captured a new snapshot commit even when the tree was unchanged. `Accept` then failed
as stale after a plain question to the Developer, because the Reviewer had approved a different commit. Reproduced on
`3e8534f` before any of this work. `capture` now keeps the approved snapshot when the tree is unchanged.
Regression test: `TestAnswerWithoutCodeChangeKeepsTheReviewedSnapshot`.

## 5. Frontend

| File | Role |
| --- | --- |
| `services/issue-conversation.ts` | Paged conversation state per issue and attempt; merges the newest page; loads earlier messages |
| `services/issue-commands.ts` | Pure monitoring commands with per-row provenance |
| `services/markdown.ts` | Safe Markdown subset |
| `services/message-time.ts` | Message time labels |
| `pages/chat.ts` | Renders states, messages, delivery status and command results |
| `components/chat-view.ts` | `renderMessage`: opt-in Markdown, time and avatar; unchanged otherwise |
| `controller.ts` | Loads conversations, retry, load-earlier, command dismiss, external links |

Design points worth knowing:

- **Monitoring commands** read recorded turns of the current attempt, or the latest when none is active. Every figure is
  marked Recorded or Unavailable with the reason. The result states that the provider's own command was not run. Results
  are local: never stored as messages, never sent to an agent. A harness alias such as `@claude` resolves only when one
  participant runs that harness; otherwise the Director is asked to pick a username.
- **Markdown** escapes all text first and then adds a fixed set of tags with no author-controlled attributes. Only `http`
  and `https` links survive, and they open in the system browser through `BrowserOpenURL`. No library was added.
  Direct Chat does not opt in and renders as before.
- **Retry delivery** reuses the existing execution Retry. A failed message stays queued, so the retry carries it once and
  never sends it again.
- **Avatars** use the participant's recorded harness, so a participant keeps its identity after the Team changes.

## 6. Verification

### Run, and passed

| What | Result |
| --- | --- |
| `gofmt`, `go build ./...`, `go vet ./...` and `go vet -tags integration ./tests/...` | Clean at Tasks 1–4 |
| `npm run typecheck` and `npm run build` in `app/frontend` | Pass at the final head |
| `node tests/issue-commands.test.mjs`, `node tests/issue-message-format.test.mjs` | Pass; both now run in the CI Frontend step |
| `go test -race -tags integration ./tests/execution ./tests/recovery ./internal/service/issues` | Pass at Task 3 (the execution suite took about 8.5 minutes) |
| Targeted `tests/execution` (`Conversation`, `Steering`, `Delivery`, `FreshStart`, `DirectorComments`, `AgentMockFullHappyPath`, `ReworkAcceptance`, `AnswerWithout`) | Pass at Task 4 |
| `go test -race` for `internal/store/memory`, `internal/store/sqlite`, `internal/service/issues`, `tests/recovery`, `cmd`, `tests/core` | Pass at Tasks 1–4 |
| Mutation check | Forcing every Director message to attempt 1 made `TestConversationAttributesMessagesToAttemptsAndSurvivesRestart` fail, then the change was restored |
| `wails generate module` | Run with the pinned Wails 2.10.2; file modes normalised to the index |

Deterministic tests added: `tests/execution/issue_conversation_test.go`, `issue_steering_test.go`,
`internal/store/sqlite/conversations_test.go` (including an upgrade from version 030 that checks the backfill), and the two
node tests. All use AgentMock or in-memory data. No paid inference ran.

### Not run

- The full `go test -race ./...` on the final head. A full run was stopped part-way at the owner's request in favour of
  targeted integration tests.
- `golangci-lint`, `govulncheck`, `gitleaks`, `wails build`, and the DuckDB integration tests locally.
- The UI end-to-end script `app/tests/ui/run.sh` and any authenticated native session.
- Frontend rendering in a real window. Markdown, delivery chips, command cards and the paging scroll position were checked
  only through string output and typecheck.

### CI

CI was not awaited, at the owner's request. At `b431e43` the DuckDB integration job was still running and the main `CI`
workflow had not reported. Earlier commits show `CI` as cancelled because later pushes superseded them
(`cancel-in-progress`); that is not a failure. Check `gh pr checks 83` on the exact head before merging. Do not merge
before human review.

## 7. Manual desktop acceptance

Use the AgentMock build, never a real quota, as `app/tests/ui/run.sh` does. These steps have not been run.

1. Open Chat with a project that has an issue assigned to a Developer and a Reviewer. Start the issue. Confirm one entry
   appears under Working conversations.
2. Open it. Confirm the loading state, then the empty state, then messages when the Developer hands off.
3. Send `@dev` a message while the turn runs. Confirm "Queued for Dev", then "Delivered to Dev" after the turn.
4. Make the next turn fail (AgentMock native error). Confirm "Not delivered to Dev" with the reason, and that Retry
   delivery resumes the execution and ends in Delivered with the message shown once.
5. Quit the app while a message is queued, reopen, and confirm it is still queued and then delivered once.
6. Retry the execution and also Start fresh. Confirm earlier messages stay, are grouped under their original attempt, and
   no Director message appears twice.
7. Use the attempt filter. Confirm a past attempt is read-only and the composer says so.
8. Type `/`. Confirm the three commands are suggested. Run `/status @dev`, `/usage @dev` and `/context @dev`. Confirm
   Recorded and Unavailable labels, the "provider command was not run" note, and Dismiss. Try `/compact`; confirm it is
   refused and nothing reaches the agent.
9. Send a message with `**bold**`, a code block, a list, a `https://` link and `<script>`. Confirm formatting, that the
   script is shown as text, and that the link opens in the system browser.
10. Confirm each message shows a time and that avatars differ by harness. Confirm Direct Chat looks and behaves as before.
11. Accept the issue. Confirm it moves to Archived, is read-only, and Reopen does not start execution.
12. Send a Director question in review, wait for the answer, then Accept. This is the case the snapshot defect broke.

Owner UX approval is still open for the command result card, delivery chips, and the empty and error wording. The sidebar
and layout styles were not changed.

## 8. Limitations and open items

- **Retry delivery is execution retry.** There is no per-message retry that starts a turn on its own. A failed delivery
  needs the execution to be retryable (failed, stopped or interrupted), which is the only state a failure produces.
- **Replay overwrites delivery state.** When a fresh start replays a request to new sessions, that recipient's single
  delivery row goes back to Queued and then Delivered. The earlier delivery is not kept as history.
- **A recipient who no longer exists.** A typed message for a participant that a reconfigured retry replaced is recorded but
  has no recipient, so it has no delivery row.
- **Counts per refresh.** `ConversationAttempts` counts in SQL on every re-read of an open conversation. It transfers no
  transcript, but the work grows with the conversation. Cache it or add an index if a conversation reaches many thousands
  of messages.
- **Working's own message list.** `Execution.Messages` still holds the current objective's messages for the Working
  collaboration log, capped by the core read limit. It is not paged, and it does not show delivery status.
- **No project-wide conversation list query.** The sidebar still derives its entries from executions. Only the
  conversation read is project-scoped.
- **Markdown is a subset.** No tables, images, nested lists or raw HTML. Bare URLs are not linked.
- **Commands are local and current-attempt only.** The provider's native `/status`, `/usage` and `/context` are never
  queried. Context window size is always unavailable because Working does not record it.
- **Historical data.** Messages written before 031 and 033 may have an unknown attempt or no delivery state. That is shown,
  not guessed.

## 9. Working with the Delivery Management agent

Both agents share this working tree and one local branch, so a push by either carries both commits.

- Migrations: `032` is Delivery's, `033` is this work's. SQLite requires contiguous versions, so a number cannot be pushed
  before the ones below it.
- Never `git add -A`, stash, reset or check out over files. Stage exact paths.
- `app/frontend/src/wailsjs` is generated. After merging, run `wails generate module` in `app` and keep file modes as in
  the index. `models.ts` in the working tree may contain the other agent's uncommitted generated hunks; commit only your
  own.
- Message the other agent before editing `store/sqlite/executions.go`, `store/memory/executions.go`, `issues.Service.Accept`,
  `cmd/wails_bindings*.go` or `desktop/issues.go`.
- Run any other check with `git fetch` first and never force-push.
