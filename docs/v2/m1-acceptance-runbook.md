# M1 collaboration acceptance runbook (Issue #78)

Status: **implementation candidate; owner E2E and Director acceptance pending**. Record the CI result at the exact commit. Scripted or socket tests are not proof of authenticated native model turns.

## Baseline and invariants

- Candidate: PR #82 `feat/v2-m1-runtime-hardening`. Engineering knowledge pack **1.0.0**; draft documents stay provisional.
- Desktop: Wails v2, Go 1.26.11, Node 22. MCP binds a random IPv4 loopback port and requires per-turn bearer tokens.
- **Execution** runs from **Work > Working**. SQLite stores execution checkpoints, attempts, native runs, messages, tasks, reviews and usage. Startup reconciles interrupted executions. Retry keeps the original workspace bindings.
- Migration 003 adds participant duty, reviews and session-cumulative usage. A pre-migration `.bak` snapshot is written next to the database; older builds refuse the migrated database.
- **Native permissions:** no bypass flag is used. Unattended turns run inside each harness's own sandbox: Codex `--sandbox workspace-write`; Claude `--settings` sandbox with `allowUnsandboxedCommands: false`, plus `--permission-mode acceptEdits` for the assignee only. User hooks and deny rules still apply. This permission posture needs Director approval (decision D1).
- Agent submission and reviewer approval are not acceptance. Only **Accept** in the desktop UI moves an issue to Done.

## Flow

1. Team: create two agents (any names, roles and harnesses). Connect an Engineering Knowledge source.
2. Projects: link one or more local Git repository roots. Every linked repository is inherited by its issues; the default repository is the primary working directory.
3. Working: create an issue, select Assignee and Reviewer, move it to In Progress.
4. Choose isolated worktrees or clean current checkouts. Reviewers use isolated worktrees under the canonical repository’s `.worktrees/`. The no-commits policy checks the selected checkout’s branch and HEAD.
5. Assignee implements, runs tests, submits the task and messages the reviewer through MCP. The runtime captures the change (including new files and any agent commit) as a snapshot commit.
6. Reviewer gets exactly that snapshot in its own worktrees and records `submit_review`. Requested changes return to the assignee, for at most three review rounds.
7. The issue moves to In Review. A Director comment with an `@handle` starts that agent; a code change withdraws the approval and requires a new review.
8. **Accept** verifies the assignee worktrees still match the approved snapshot, then marks the task accepted. Current checkout mode delivers the change directly. In isolated mode, Changes & evidence shows the command to apply the retained snapshot.

## Verification

```bash
cd app/frontend && npm ci && npm run typecheck && npm run build
cd .. && gofmt -l cmd config internal frontend/assets.go && go vet ./... && go test -race ./... && go build ./...
cd cmd/desktop
wails dev
```

To keep a test run away from your real collaboration data, run `AE_DATA_DIR=/absolute/empty/directory wails dev` from `app/cmd/desktop`.

## Evidence report template

- Commit SHA / CI run URL / Go and frontend results:
- macOS version / Wails build result:
- Native Claude and Codex versions and login status:
- Per issue: assignee and reviewer harness, snapshot commits, observed test commands, review verdict, usage, Director decision:
- Stop, retry and restart observations:
- Known gaps and unverified claims:

The opt-in `nativeacceptance` Go test exercises the runtime service on a disposable checkout. It requires an explicit launch budget and limits itself to one turn per provider.

Keep raw logs and evidence outside Git, mode 0600, and review them for private data before sharing.
