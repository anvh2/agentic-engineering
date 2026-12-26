# Project documents, planning and Lead orchestration: Owner acceptance

Mission: "Implement Project-level Planning, Documents & Lead Orchestration". Decision: [ADR-022](decisions.md#adr-022--project-documents-hold-plans-an-approved-revision-lets-antra-run-its-issues). Branch `feat/project-documents`, for PR #220 (`hardening/m1-alpha3`).

## Kinds of evidence

| Mark | Meaning |
|---|---|
| AUTOMATED | An automated test in this branch exercises the behaviour: Go store, service or CLI tests with real SQLite, the integration test with the real issue workflow and AgentMock, or frontend tests in jsdom with a fake binding. |
| DESIGN | No dedicated test exists. The code path makes the behaviour hold, as described. |
| NOT VERIFIED | Needs native Claude or Codex inference, or a look at the running desktop app. Neither was done: no paid inference was started, and the Owner's running Antra was not restarted. |

## Mandatory acceptance tests

| # | Scenario | Evidence | Status |
|---|---|---|---|
| 1 | Lead creates a Markdown plan from an Owner conversation | The CLI test `TestAChatAgentWritesAndReadsProjectDocuments` checks that `documents create` from a chat grant stores revision 1, links the conversation and records the agent as author. `TestOnlyALeadIsToldToPlanBeforeItCodes` checks that only a Lead's prompt asks for a plan first. No test runs a real Lead model writing a plan. | AUTOMATED for the path; NOT VERIFIED for the native Lead's behaviour |
| 2 | Plan appears in Context › Documents of the right project | `TestDocumentsGetPerProjectAndTypeKeysAndStayInTheirProject` and `documents-view.test.mjs` cover this (list for the shown project). | AUTOMATED; visual check NOT VERIFIED |
| 3 | Chat and Documents view reference the same document | `TestAConversationKeepsEveryRevisionItWasShown`: the card data is the stored revision. `plan-card.test.mjs` checks that the card renders that revision and that Open goes to the same id and revision. | AUTOMATED |
| 4 | Owner edits Markdown from the Documents view | `documents-view.test.mjs` checks that a save sends the shown base and the note, and that a stale base shows the conflict and keeps the draft. `TestDocumentEditsAddRevisionsAndAStaleEditIsAConflict` covers the service side. `internal/handler/desktop/documents_test.go` covers the binding. | AUTOMATED |
| 5 | A new revision is reflected in Chat | `plan-card.test.mjs` checks that an older card says "Revision N is the latest" and cannot be approved. On the `project-documents` event, the cards of open conversations are read again (`services/documents.ts`). | AUTOMATED for rendering; the live refresh is DESIGN |
| 6 | Earlier approved revisions are never overwritten | `TestDocumentRevisionsAreAppendOnlyAndAnApprovedOneNeverChanges` covers this. SQLite triggers refuse updating content and deleting revisions, and an approval stays once given. | AUTOMATED |
| 7 | No issue execution before approval | In `tests/cli/plan_cli_test.go`, `issue create --plan` is refused before approval and nothing starts. The orchestration tests in `internal/service/document` cover this too. | AUTOMATED |
| 8 | Approval triggers Lead task breakdown and assignment | `plan-card.test.mjs` checks that approving from a card sends the Lead the kickoff message in that conversation. `plan_cli_test.go` checks that the Lead's `issue create --plan --depends-on` and `issue assign` work, and that Antra starts the issues. The native Lead deciding the breakdown is not tested. | AUTOMATED for the path; NOT VERIFIED natively |
| 9 | Independent issues run in parallel | `plan_cli_test.go`: both independent issues' turns are running at the same time before either finishes. | AUTOMATED |
| 10 | Dependencies are respected | `plan_cli_test.go`: the dependent issue does not start while its dependencies are in review, or after a restart. It starts only after both are accepted (DONE). Orchestration unit tests cover this too. | AUTOMATED |
| 11 | Owner can chat with the Lead while issues run | Orchestration runs in its own worker and never uses the Lead's chat session. The composer is never blocked by orchestration and accepts messages during a running turn (commit 0ad31b8d, `chat-steering.test.mjs`). No test combines both. | DESIGN + AUTOMATED (steering) |
| 12 | Minor changes cause no extra approval | Changes that do not revise the plan need no approval. New issues from the approved revision are accepted (store and CLI tests). Whether a change is minor is the Lead's judgement, per its guidance. | AUTOMATED for the rule; NOT VERIFIED natively |
| 13 | Material changes need approval of a new revision | `TestANewRevisionHoldsNewPlanIssuesUntilItIsApproved` (store) and `TestOnlyALeadCreatesIssuesFromAnApprovedPlan` (CLI): while a newer revision awaits approval, new issues are refused and existing ones keep running. | AUTOMATED |
| 14 | Completed work is preserved when the plan changes | Each issue keeps the revision it was created from (store test). A new revision does not touch existing issues or their executions. Stop uses the workflow's Stop, which keeps worktrees and sessions. | AUTOMATED (links); DESIGN (worktrees) |
| 15 | Agents retrieve earlier project documents through the CLI | The CLI tests cover `list`, `search`, `get` and `history` (`internal/handler/cli/document_test.go`); search scans title and content (store test). | AUTOMATED |
| 16 | Documents are reachable across repositories of a project | Documents belong to the project, not a repository, and hold no path. The integration fixture's project has two repositories. | DESIGN |
| 17 | No document leaks between projects | `TestDocumentsGetPerProjectAndTypeKeysAndStayInTheirProject` and `TestDocumentsStayInsideTheGrantsProject` cover this: another project's document is "not found". | AUTOMATED |
| 18 | Restart keeps plan, approval and orchestration state | `plan_cli_test.go`: after a full fixture restart (store, workflow and document service), the plan, approval, RUNNING state and issue links are kept. | AUTOMATED |
| 19 | Resume does not duplicate issues or executions | `plan_cli_test.go`: each issue still has exactly one execution after a restart, and after Stop plus a restart. The start key is UUID v5 of plan and issue. | AUTOMATED |
| 20 | No regression in Chat, Workspace, Working Board, Session Monitor or delivery | See the full-suite results in the final report. | AUTOMATED (see report); visual check NOT VERIFIED |
| 21 | An idle Lead consumes no inference | The orchestration worker only calls `workflow.Service.Start` for ready issues and never calls a model. The kickoff message is sent only on the Owner's click. | DESIGN |
| 22 | Owner Stop stops orchestration and its executions | `plan_cli_test.go`: Stop moves the running execution to STOPPED, and nothing restarts, even after the orchestration restarts. Approving a later revision does not resume a stopped plan (store test). | AUTOMATED |
| 23 | The list and the open document stay in step | `documents-view.test.mjs` covers three cases. A document opened while the list predates it makes the list read again, once. Any document change marks the list stale. Switching project shows only that project's documents. | AUTOMATED |
| 24 | Conversations, issues and progress are named, not shown as IDs | `TestAnUntitledConversationIsNamedByItsFirstMessage` and the conversation assertions in `documents_test.go` check titles, agent names and harness. `documents-view.test.mjs` checks the Activity tab: titles, avatars, origin first, progress derived from issue states, dependencies, and navigation to chat and issue. | AUTOMATED |
| 25 | Issues link to the plan and the revision they came from | `TestIssuePlansNameThePlanOfEachIssueInTheProject` (store). `issue-plans.test.mjs` checks the board card key, Issue Details `KEY · rN`, that opening the plan does not also open the card, and a reload after a document change. | AUTOMATED |

## Checklist for the Owner in the app

These need the running desktop app, and a Lead on a real harness for items 1, 8 and 12. Use a test project.

- [ ] Context › Documents lists the selected project's documents. "All projects" shows a project picker.
- [ ] New document → Plan → Plan template: the title fills the first heading. Creating it shows revision 1, "Awaiting your approval", and sync status "Local · not synced".
- [ ] Edit Markdown → change → Save revision: revision 2 appears in the history, and revision 1 opens read-only.
- [ ] Edit in two windows: the second save says a newer revision was stored and keeps the draft.
- [ ] Ask the Lead in Chat to plan a small change: it searches documents, writes a plan with `antra documents create`, and a card appears after its reply.
- [ ] The card shows key, revision and status. It expands, opens and edits. "Approve plan" sends the Lead the kickoff message.
- [ ] The Lead creates issues with `--plan` and `--depends-on` and assigns them. Independent issues start without clicks. A dependent issue starts after you accept its dependencies.
- [ ] While issues run, the chat composer accepts messages.
- [ ] Ask for a scope change: the Lead writes revision N+1, new issues are refused until you approve, and running issues continue.
- [ ] Pause on the plan holds new starts. Stop stops running executions, and nothing restarts after quitting and reopening Antra. Resume continues.
- [ ] Documents: the navigator resizes by dragging its edge and collapses. Properties open from the header button. Document, Activity and History are tabs, and the title is shown once.
- [ ] A plan the Lead just created appears in the navigator when opened from its chat card, without a reload.
- [ ] Activity shows conversation titles with agent avatars, the issues with a progress bar, and opens the chat or the issue.
- [ ] Working Board cards of plan issues show the plan key; Issue Details shows "Plan KEY · rN". Both open the plan.
- [ ] Neutral gray, using the existing design tokens (the app defines only the dark theme today): no red buttons or hovers. The view matches the existing Knowledge pages.
