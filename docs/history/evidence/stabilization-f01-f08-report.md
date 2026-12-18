# V2 stabilization report: audit findings F01–F08

> **Historical** (dated 2026-12-07). Kept as evidence; may not match `master`. Current docs: [map](../../README.md).

Date: 2026-12-07. Branch `fix/v2-stabilization-f01-f08`, [PR #137](https://github.com/anvh2/agentic-engineering/pull/137), not merged.
Scope: findings from the PR #83 acceptance audit, under a feature freeze.

## Verdict

**Deterministic acceptance: GO**, subject to CI passing at the PR head (status is on PR #137). Every local deterministic check below passed on the code merged with `master` `3348a02`.

This is **not** native functional acceptance. No Claude or Codex inference and no live GitHub delivery were run. All agent behaviour below is scripted (`agentmock`, test fixtures).

## Resolution matrix

| ID | Finding | Resolution | Evidence |
| --- | --- | --- | --- |
| F01 | Telemetry lost after a Director message | Every turn's fragments stay in the attempt's trace; a loss is logged | DuckDB regression test; UI check: coverage complete, no `telemetry.loss` |
| F02 | AgentMock did not isolate direct Chat | A mock build refuses native launches from every entry point | `tests/mockisolation` (now in CI); UI tripwire executables never started |
| F03 | Team "Last active" and "Runs" showed `—` | Read from persisted run snapshots | Go test; UI check |
| F04 | `/status` gave the wrong Transport reason | Separates no turn, running turn and "adapter reported none" | Frontend test; UI check |
| F05 | Nonexistent repository paths were saved | Newly added repository links must resolve to a Git root | Go test; UI check through the app bridge |
| F06 | Review verification shown as raw JSON in Chat | Rendered as a table | Frontend test; UI check |
| F07 | Different failures showed one validation message | Specific messages for Director-facing inputs | Go tests; UI check |
| F08 | The Director could not complete a failed issue | Confirmed manual completion with a required reason | Go regression tests; UI checks; screenshots below |

## F08: authorization and lifecycle

| Situation | Manual completion |
| --- | --- |
| Never executed | Allowed |
| Failed, Stopped | Allowed when no process holds the workspace lease |
| Interrupted | Allowed when no process holds the workspace lease |
| Active execution | Refused ("stop the execution first") |
| In Review, Accepting, Accepted | Refused; Accept remains the only route |
| Accepted issue that was reopened | Refused |

- Needs explicit confirmation and a reason of at most 2000 bytes; the backend enforces the reason and the eligibility, not only the dialog.
- Recorded as a `COMPLETED_MANUALLY` activity. The execution keeps its phase; review, usage, telemetry and delivery records are not modified; nothing is delivered; the issue can be reopened.
- Agent-facing MCP exposes exactly six collaboration tools. `TestAgentsCannotCompleteAnIssueOverMCP` asserts the list, that unknown tool calls are refused and that `update_task` cannot reach Done.
- The lease test fails when the idle check is disabled.

### Evidence on the merged code

Captured by `tests/ui/stabilization.mjs` on `master` `3348a02` merged into this branch. The drag is performed with HTML5 drag events in headless Chrome, not with a physical pointer in the macOS webview.

1. A failed issue in In Progress (HLTH-03): ![failed in progress](stabilization-evidence/f08-1-failed-in-progress.png)
2. Dragging it to Done opens a confirmation; a reason is required: ![confirmation](stabilization-evidence/f08-2-confirmation-with-reason.png)
3. The issue is Done, marked "Completed manually", execution Failed: ![done](stabilization-evidence/f08-3-done.png)
4. The execution history still reports Failed: ![still failed](stabilization-evidence/f08-4-execution-still-failed.png)

### Reproduce it yourself

This runs an isolated mock application with its own data directory and port. It does not touch your running application or its data.

```sh
cd <repository>/.worktrees/stabilization-f01-f08/app
AE_KNOWLEDGE_ROOT=<an engineering-knowledge 1.0.0 checkout> tests/ui/run.sh "$(mktemp -d)" hold.mjs
```

The knowledge copy the application already cached under `~/Library/Caches/agentic-engineering/knowledge/` is a 1.0.0 checkout and is only read. Needs `wails`, Node 22, Google Chrome, and installed `app/frontend/node_modules`.

1. Wait for the `READY:` line. A second application window opens.
2. In that window, open **Work → Working**.
3. Drag **Drag me to Done [fail]** from **In Progress** to **Done**. Expect the dialog "Complete HLTH-… manually?".
4. Check that **Move to Done** is disabled until you type a reason. Type one and confirm.
5. Expect the card in **Done** with "Failed" and "Completed manually".
6. Open the card, then **Execution**. Expect **Failed**, your reason, and **Reopen issue**.
7. Press Ctrl+C in the terminal to stop the isolated application.

## Test results

Local, macOS arm64, Go 1.26.11, on the branch with `master` `3348a02` merged. No Go file changed after the full Go run.

| Check | Result |
| --- | --- |
| `go vet ./...` | Pass |
| `go test -race ./...` | Pass |
| `go test -race -tags integration ./tests/...` | Pass |
| `go vet` with `nativeacceptance`, `agentmock`, `duckdbintegration` tags (compile only for native) | Pass |
| AgentMock isolation (`tests/mockisolation`, `cmd -run Mock`) | Pass |
| DuckDB store, integration and execution suites | Pass |
| `go build ./...` | Pass |
| golangci-lint v2.15.0 | 0 issues |
| Frontend typecheck, 5 test files, production build | Pass |
| Efficiency tool tests | Pass |
| Wails production build | Pass |
| govulncheck v1.1.4 (`-tags desktop`) | 0 vulnerabilities affect the code; 3 in imported packages and 1 in a required module are not called |
| gitleaks v8.30.1 on `app/` | No leaks |
| UI `stabilization.mjs` | 50/50 |
| UI `stabilization-restart.mjs` after killing the application | 8/8 |
| UI `ui-e2e.mjs` | 30/30 |
| UI `walk.mjs` | 22/22 |
| UI `adapter-consent.mjs` | 12/12 |

Not run: authenticated Claude or Codex execution, live GitHub delivery, and manual interaction in the macOS webview.

### Test changes that affect earlier checks

- `adapter-consent` CONSENT-06 and CONSENT-10: **stale test expectation**. Both read `.harness-detail`, removed from the Team page by `d0ae5b9`; the read threw on a missing element. With only the selectors retargeted all 12 pass. The assertions are unchanged, plus a guard that the detail exists. Both failed identically on the base commit `ccedaf6`.
- `ui-e2e` and `walk` were already failing on the base commit and were updated to the current controls: the Evidence tab, "Accept & Deliver", and the roles list. The diff assertion now reads only the Diff blocks. The ready-for-review wait accepts "Ready for review" as well as "Ready for your review"; the run-purpose assertion next to it is unchanged.
- #134 made the navigation rail icon-only, which broke text-based navigation in both scenarios. The test driver now names a control without text by its `aria-label`. No assertion changed.
- `tests/ui/run.sh` stopped a wrapper shell instead of `wails dev`, leaving the test server running.
- `run.sh` exits 0 when checks fail; read the `SUMMARY` lines.

## Change scope

Against the merge base with `master`, before this report and its images:

| Category | Files | Added | Removed |
| --- | --- | --- | --- |
| Production Go | 34 | +494 | −42 |
| Production frontend | 12 | +153 | −19 |
| Tests and fixtures | 26 | +1494 | −26 |
| Documentation | 1 | +1 | −1 |
| CI and configuration | 1 | +5 | −1 |
| Generated Wails bindings | 3 | +46 | −1 |
| Total | 77 | +2193 | −90 |

Each production change maps to a finding. No unrelated refactoring was found. Review-tone logic is shared between the Execution panel and Chat rather than duplicated. The SQLite and memory stores both implement manual completion, as the existing store interface requires.

## Overlap with PR #133 and `master`

- #133 (`feat/v2-design-system-revamp`) was closed unmerged on 2026-12-07 and was not modified. If it is reopened, `app/frontend/src/work/work.css` is the one file both change.
- `master` advanced with #134–#136 while this branch was open. It was merged into the branch without conflicts; both changed `app/frontend/src/controller.ts`.

## AEP-07: why HEAD changed

Read from a copy of the owner database and the existing worktree; nothing was rerun or modified.

**The agent caused it. The runtime detection was correct. There is no sign of an external modification.**

- The issue and the frozen execution request use `NO_COMMITS`. The agent's session instructions said "Do not push, merge, rebase or switch branches. The commit policy is NO_COMMITS".
- In attempt 17 the assignee ran `git switch -c delivery/aep-07-acp-model-selection` and `git commit`. The worktree reflog shows the branch switch at 16:49:47Z and commit `06740d5` at 16:49:54Z, matching the recorded commands. The turn ended at 16:52:09Z and the execution failed at 16:52:19Z.
- The agent also ran `git push`. The remote branch still points at `8f16892`, the head of merged PR #131, so that push did not change it.

Contributing factors, none of which excuse the commit:

- The prompt of that turn contained the Director's publish request of 2026-12-05 ("I authorize commit, push, and pull request creation"). Its first run had failed on a workspace lease, so it was delivered a day later on retry, after PR #131 had already delivered the change.
- The Director's newer comment "Just review this issue one time…" does not appear in that turn's prompt.
- The bootstrap knowledge contains AUT-02 (create branches and local commits without asking), which a `NO_COMMITS` execution overrides only through the instruction above.
- The policy is verified between turns; it does not prevent the command.

The no-commits policy was not changed. The AEP-07 worktree is still on the delivery branch, so a retry will fail the same check until the owner decides what to do with it. After this branch is merged, F08 allows closing the issue manually.

Possible follow-ups, not implemented: drop or re-confirm undelivered Director messages when retrying; state in the prompt that a message cannot lift the commit policy.

## Follow-up: engineering-knowledge version policy

Owner decision (2026-12-07): keep 1.0.0; no policy change in this PR.

### Findings

- The pin is a constant, `pinnedKnowledgeVersion = "1.0.0"` in `internal/service/issues/knowledge.go`, introduced with the M1 runtime (`187951fe`) as the release verified for execution. It is a deliberate gate implemented as a code constant, not an owner setting.
- The application's configured source is its cached clone of GitHub `main`, at `4a278a7` (1.0.0), which equals the remote `main`. Version 1.1.0 exists on the unmerged branch of engineering-knowledge PR #7, which the local checkout has checked out.
- **The mismatch did not cause the AEP-07 failure.** All 119 recorded runs in 30 executions used 1.0.0 at `4a278a7`.
- Pointing agents at a 1.1.0 source fails every new execution with the generic "unable to complete the requested knowledge operation"; the version appears only in the log.
- The current loader reads 1.1.0 without error for Developer, Reviewer, Architect and QA with Go and TypeScript and no assigned documents. Bootstrap grows from 8.1–9.0 KB to 10.2–11.0 KB, within the 24 KB budget. This is a loading check, not approval of the content.

| Mechanism | Current behaviour |
| --- | --- |
| Version | Compared with the constant during preparation only |
| Revision | `git rev-parse HEAD` of the source; empty without `.git`; uncommitted edits are not detected |
| Checksum | Per-document SHA-256 recorded in traces; no pack checksum and nothing verified against one |
| Synchronization | Fetch and `reset --hard` in place in the cached clone |
| Execution snapshot | Per-turn copies of selected documents; version and revision recorded on each run |
| Retry and resume | Session resume ignores the knowledge revision |

### Execution consistency gap

Found by reading the code, not reproduced in a run. The version is checked in `prepare`, which a prepared execution skips. Later turns build knowledge through the context builder, which has no version check. If the source changes after preparation, for example by Sync, a retry or later turn would use the new content silently. The context preview does not check the version either, so it can look healthy before a launch that fails.

### Proposed resolution, for approval

1. Replace the constant with an owner-approved `{version, revision}` stored in SQLite, initialised to `1.0.0` / `4a278a7`.
2. Freeze that pair in the execution checkpoint at preparation and read documents from that revision for every later turn and retry, independent of Sync.
3. Check the pair in preflight and preview, with an error naming both versions and the action to take.
4. On retry, keep the frozen pair. Moving to a newer one is an explicit Director choice that starts new native sessions.
5. Treat a dirty or non-Git source as unapprovable.

Items 1 and 3 are small. Item 2 needs a retained copy per revision and a migration, and should be designed first.

## Known limitations

- An accepted issue that was reopened cannot be completed manually.
- The manual-completion guarantee covers the application's MCP and desktop interfaces. `wails dev` serves desktop bindings on localhost, as it does for every Director action, and native agents have filesystem access.
- F03 counts Working turns only.
- F05 does not check imported projects, and there is no UI control for typing a repository path.
- F07 leaves some internal inputs with the generic message.
