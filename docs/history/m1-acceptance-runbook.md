# M1 collaboration acceptance runbook (Issue #78)

> **Historical.** M1 runbook for PR #82 (early December 2026). Parts are stale (schema 23, five-second checkpoints, tasks, a default repository, global npm installs of the adapters). Current instructions: [testing](../engineering/testing.md) for native and scripted runs, [runtime](../architecture/runtime.md) for harness compatibility.

Status: **implementation complete with automated evidence; native E2E and Director acceptance pending**. Scripted and socket tests are not proof of authenticated native model turns. Native runs use paid inference and need the owner's authorization.

## Baseline and invariants

- Candidate: PR #82 `feat/v2-m1-runtime-hardening`. Engineering knowledge pack **1.0.0** from `anvh2/engineering-knowledge/main`.
- Desktop: Wails v2.10.2, Go 1.26.11, Node 22. MCP binds a random IPv4 loopback port and requires per-turn bearer tokens.
- **Execution** runs from **Work > Working**. SQLite stores execution checkpoints, attempts, native runs, events, messages, tasks, reviews and usage. A running turn checkpoints every five seconds. Startup marks interrupted executions and never launches a turn on its own.
- The database upgrades to schema 23 on first start and writes a `.bak` snapshot beside it first. Older builds refuse the upgraded database. Migration 020 removes only unedited sample records that earlier builds imported.
- **Native permissions:** no bypass flag is used. Unattended turns run inside each harness's own sandbox: Codex `--sandbox workspace-write`; Claude `--settings` sandbox with `allowUnsandboxedCommands: false`, plus `--permission-mode acceptEdits` for the assignee only. User hooks and deny rules still apply. This permission posture needs Director approval (decision D1).
- Agent submission and reviewer approval are not acceptance. Only **Accept** in the desktop UI moves an issue to Done.

## Native provider configuration

Preflight runs before any native turn and costs no inference:

| Check | Behaviour |
| --- | --- |
| Login | `claude auth status` and `codex login status` must report a signed-in account. |
| Codex model override | Must be listed by `codex app-server` `model/list` for the signed-in account. |
| Codex `Default` | The model named in `~/.codex/config.toml` must be listed, unless a non-OpenAI `model_provider` is configured. |
| Claude model | Cannot be verified without inference. A provider rejection during a turn is reported as an unavailable model. |

`model_not_in_accessible_catalog` (the earlier M1-21 failure with `gpt-6.2-sol`) means the signed-in ChatGPT account does not list that model. On 2026-12-01 this account listed `gpt-6.1-terra`, `gpt-6.1-sol`, `gpt-6-astra`, `gpt-6-sol`, `gpt-6-luna`, `gpt-5.6-sol`, `gpt-5.6-terra` and `gpt-5.6-luna`; `gpt-6.2-sol` was not listed, and the configured default was `gpt-6-astra`. Check the current list before a run:

```bash
codex debug models   # catalog listing, no inference
```

Fix it by selecting a listed model or `Default` on the agent in **Team**, then **Retry** on the issue. A retry may change the model; it keeps the worktrees and native sessions.

The app launches the first `claude` and `codex` found on its search path. Set an executable override under **Team > Harnesses** if another installation should be used. The override is stored in SQLite.

## Harness compatibility

The pinned manifest ([manifest.go](../../app/internal/external/acpadapter/manifest.go)) is the source of truth. **Team > Harnesses** shows a harness older than the minimum as "Incompatible".

| Harness | Minimum CLI | Tested CLI | Chat adapter (installed by the app) |
| --- | --- | --- | --- |
| Claude Code | 2.1.328 | 2.1.332 | `claude-agent-acp` 0.115.0, pointed at the user's own `claude` |
| Codex | 0.172.0 | 0.174.0 | `codex-acp` 2.13.0 with Node 22.23.5 |

The app downloads the pinned adapters into its own data directory (`<data dir>/adapters`) after you consent under **Team > Harnesses**; a separate `AE_DATA_DIR` needs its own install. Global npm installs are not used. Desktop development needs Node 22 or later (CI uses Node 22).

## Automated verification

```bash
cd app/frontend && npm ci && npm run typecheck && npm run build
cd .. && gofmt -l cmd config db internal tests tools frontend/assets.go main.go
go vet ./... && go vet -tags nativeacceptance ./tests/...
go test -race -timeout 45m ./...
go test -race -timeout 60m -tags integration ./tests/...
go build ./...
wails build -ldflags "$(tools/ldflags.sh)"
```

`tools/ldflags.sh` stamps the commit into the build (Wails disables Go's own VCS stamping), so the start-up log shows `revision=<commit> vcsStamped=true`. In browser mode the dev server logs `Unknown message from front end: runtime:ready`; it is the Wails runtime's own start-up message, harmless, and needs no action.

If a local `vendor/` directory is out of date, prefix the Go commands with `GOFLAGS=-mod=readonly`.

## Opt-in native scenarios (paid)

Each scenario uses a disposable repository, the current checkout with the no-commits policy, and at most one native turn per provider. Each needs its own new, absolute evidence directory. Without `AE_M1_LIVE=1` it is skipped.

```bash
cd app
export AE_M1_LIVE=1
export AE_M1_KNOWLEDGE=/absolute/path/to/engineering-knowledge   # checkout of main
# Optional: AE_M1_CODEX_MODEL, AE_M1_CLAUDE_MODEL (default "Default")

AE_M1_EVIDENCE=/absolute/new/dir-a go test -tags nativeacceptance -count=1 -v \
  -run TestNativeM1ClaudeImplementationCodexReview ./tests/execution/
AE_M1_EVIDENCE=/absolute/new/dir-b go test -tags nativeacceptance -count=1 -v \
  -run TestNativeM1CodexImplementationClaudeReview ./tests/execution/
```

To check the setup for free first, set `AE_M1_CODEX_MODEL=ae-nonexistent-model`: both scenarios must fail in preflight with the list of available models and zero native turns.

A pass reaches **In Review** with two runs. It does not accept the work.

## Desktop acceptance without inference (scripted agents)

`app/tests/ui` runs the real desktop application with scripted agents in place of the native CLIs. Build tag `agentmock` replaces only the native agent processes; SQLite, the MCP endpoint, Git worktrees, the runner and the UI are the production ones, and the release binary contains none of it. The Developer writes real code and runs the real `go test` and `node --test`; the Reviewer inspects the snapshot in its own worktrees and decides from what it finds.

```bash
export AE_KNOWLEDGE_ROOT=/absolute/path/to/engineering-knowledge   # a checkout of main
app/tests/ui/run.sh /absolute/new/empty/work-dir
```

It needs `wails`, Node 22, Google Chrome, Git and Go. It copies the app into the work directory, builds it there with its own data directory and its own dev-server port (`AE_UI_PORT`, default 34120), seeds a team and two disposable repositories, drives the UI in headless Chrome (`ui-e2e.mjs`, then `walk.mjs`), writes screenshots and `*-results.json` to `work-dir/shots`, and stops only the processes it started. It never touches `app/build` or another running instance. Set `AE_MOCK_STEPS` and `AE_MOCK_PACE_MS` to change the length of each scripted turn's live stream.

## Native acceptance prerequisites (checked on 2026-12-02)

Historical record of the M1 setup on that date. The versions it names are below today's minimums, and the adapters are now installed by the app; use [Harness compatibility](#harness-compatibility) instead.

- Claude Code 2.1.59 and Codex 0.161.0 were installed and signed in. The Codex model catalog listed `gpt-5.6-luna`, `gpt-5.6-sol`, `gpt-5.6-terra`, `gpt-6-astra`, `gpt-6-luna`, `gpt-6-sol`, `gpt-6.1-sol` and `gpt-6.1-terra`. Claude models cannot be listed without inference; use `Default`.
- The zero-inference preflight passed: `AE_M1_CODEX_MODEL=ae-nonexistent-model` failed in preflight with the model list and **zero native turns**.
- `go vet -tags nativeacceptance ./...` compiles both scenarios.
- Chat uses ACP adapters that were **not installed**. Install them yourself, because they are global npm packages: `npm install -g @agentclientprotocol/claude-agent-acp @agentclientprotocol/codex-acp` (current npm versions 0.114.0 and 2.13.0).
- Each scenario needs its own new, absolute evidence directory and `AE_M1_KNOWLEDGE` set to a checkout of `main` (4a278a7 or later).

## Desktop acceptance scenario (M1-20 to M1-23)

Use a separate data directory so acceptance does not touch daily data:

```bash
cd app && AE_DATA_DIR=/absolute/empty/directory wails dev -ldflags "$(tools/ldflags.sh)"
```

Prepare two disposable repositories with one commit each and `.worktrees/` in `.gitignore`.

1. **Team:** connect the knowledge source. Create a Claude agent and a Codex agent with different usernames. Open each profile and check **Execution Context Preview**.
2. **Projects:** link both repositories and pick a default.
3. **Working:** create an issue that needs a change in both repositories, with the requirements and a test command in its description. Assign Claude as assignee and Codex as reviewer (M1-20). Move it to In Progress.
4. **Realtime (M1-22):** while the assignee runs, watch the Activity and Collaboration tabs update without reloading. Post `@<username> ...` and confirm the delivery notice and the reply.
5. **Rework:** ask the reviewer by comment to require one more change. Confirm a new handoff, a new verdict and, in Changes & evidence, the observed test command.
6. **Stop and retry:** repeat on a second issue, press **Stop** during the assignee turn, then **Retry**. The run log must show the same native session and the same worktree, with the partial edit preserved.
7. **Fresh start:** on a stopped or failed issue press **Start fresh…** and confirm. A new worktree and native session must appear, the earlier worktree must keep its changes, and the earlier runs and usage must stay listed.
8. **Budget and global documents:** set a budget below the cost of a finished Claude run in **Settings** and reopen that issue; it must warn without stopping anything. Under **Engineering DNA > Global documents**, edit or delete a document and confirm the change in the agent's Execution Context Preview.
9. **Restart and crash (M1-23):** quit the app during a turn and start it again; then repeat with `kill -9` on the app process. The issue must show Interrupted or Stopped, keep its history and usage, and start nothing by itself. If the native CLI is still running, the app must refuse a second writer until it exits.
10. **Chat history:** send a message on the Chat page, quit and reopen. The transcript and the selected project must still be there. Then ask about something said before the restart. The activity line should say the previous native session was resumed (or report the restored messages if it could not be), and the agent should answer from it. Agent chat needs the ACP adapters: `npm install -g @agentclientprotocol/claude-agent-acp @agentclientprotocol/codex-acp`.
11. **Acceptance:** read the diff, the reviewer’s verification text, the observed commands, the usage and the delivery status, then **Accept**. The issue moves to Done. In isolated mode apply the shown `git cherry-pick`.
12. Repeat steps 3 and 11 with Codex as assignee and Claude as reviewer (M1-21).

Expected failure messages are specific: unavailable model, unverified login, dirty current checkout, changed or busy workspace, incomplete handoff, missing verdict, exhausted review rounds or retries.

## Evidence report template

- Commit SHA / CI run URL / Go and frontend results:
- macOS version / Wails build result:
- Native Claude and Codex versions, models and login status:
- Per issue: assignee and reviewer harness, snapshot commits, observed test commands, review verdict, usage per run, delivery status, Director decision:
- Stop, retry, restart and crash observations:
- Known gaps and unverified claims:

Keep raw logs and evidence outside Git, mode 0600, and review them for private data before sharing.
