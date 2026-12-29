# M1 Owner acceptance checklist (native macOS)

Purpose: the smallest set of native checks that deterministic tests cannot give. Do not repeat anything listed under "Already verified" below.

- **Candidate:** the head recorded in `m1-release-readiness-2026-12-23.md` section 16 (overnight update of 2026-12-25). Build from that exact SHA.
- **Machine:** the Mac you accept on (macOS arm64). Native inference: Parts F2 to F4 and D only.
- **60-minute path (recommended):** Part F (upgrade your Antra with the supervisor and let Alex dispatch through the new Lead commands, 30 min), Part A (10 min), Part B steps B1, B8, B10, B11 (10 min), Part E (decisions, 10 min). Parts C and D are optional when time remains.
- **Stop conditions (any part):** a white screen; an `ACP request failed` or `peer connection closed` that repeats on retry; a process from this run still alive after you quit; a cost above $1.00 on a turn of this checklist; anything that asks for a password or a credential. Stop, keep the evidence, tell the developer. Do not retry more than once.

## Part F: upgrade with the supervisor and dogfood the Lead commands (30 min)

Why: overnight, the Lead could create and assign issues but not start them (the CLI had no start; the Lead may not use your desktop bridge), so Andrew and Matthew could not be dispatched. The candidate adds `antra issue start|stop|execution|conversation` for an active Lead (ADR-021, pending your ratification) and a tested upgrade supervisor. Both were verified with tests and on an isolated copy of your database, never on your running app.

| Step | Action | Expected | Failure indicator |
|---|---|---|---|
| F0 | Read ADR-021 in `docs/v2/decisions.md` | You accept that an active Lead may start and stop executions (budget, attempt and review caps unchanged; acceptance stays yours) | If not, skip F2 to F4 and tell Alex; the supervisor part F1 still applies |
| F1 | In Terminal.app (not inside Antra, not in the integrated terminal): build the candidate (`git worktree add --detach /tmp/antra-rc <sha> && cd /tmp/antra-rc/app/frontend && npm ci && cd .. && wails build -skipbindings -ldflags "$(tools/ldflags.sh)"`), keep a known-good bundle (the overnight build of `ee98873d` is at `.worktrees/kg-ee98873d/app/build/bin/Antra.app`), then run `app/tools/antra-supervisor.sh upgrade --candidate /tmp/antra-rc/app/build/bin/Antra.app --known-good <known-good bundle>` | The supervisor stops your running app (a `wails dev` session ends with it), backs up the database and starts the candidate. Exit 0, "upgrade complete"; `antra-supervisor.sh status` shows the new pid, schema 59, 0 active executions; the window paints | Exit 1 (it rolled back by itself; keep `<data dir>.supervisor/failed-*`) or 3 (refused, nothing changed) |
| F2 | In Chat, send Alex (same conversation as last night): "Continue the overnight mission from the checkpoint." | Alex answers in the same native session (Session Monitor shows the session resumed, not new) and reads `.worktrees/mission-m1-alpha4/.mission/checkpoint.json` | A new session with no memory of the night: the native session was not reused; report it |
| F3 | Alex runs `antra issue start AEP-38` (Matthew's QA of the new commands) | One execution starts; the issue shows the comment "Started by lead alex through the antra CLI (execution N)"; Today shows one running issue | Two executions; a comment that names nobody; a start refused for Alex |
| F4 | Alex follows with `antra issue execution AEP-38` and `antra issue conversation AEP-38` until review, then reports | Phase, turns with native session ids, worktree and usage match the desktop; the handoff and review are readable; you accept or reject in the desktop | Values differ from the desktop; the Lead could accept (it must not) |

Evidence: the supervisor's `events.log` and `state.json`, the AEP-38 comments, the Session Monitor entry for F2.

## Already verified, do not repeat

Execution state machine, single launch per trigger, retry and review caps, HARD budget refusal, stop and shutdown paths, crash recovery, delivery and unlink guards, DuckDB telemetry (`launch.effective` once per turn), file browser confinement, bindings allowlist, frontend tests, `go vet` for every tag set, the macOS arm64 process-table packages, govulncheck. Evidence: `m1-release-readiness-2026-12-23.md`.

## Preconditions

1. Back up your data first (no inference):
   `sqlite3 ~/Library/Application\ Support/agentic-engineering/v2/collaboration.sqlite ".backup $HOME/antra-backup-$(date +%Y%m%d).sqlite"`
2. Build the candidate into its own folder so your running app is not replaced:
   `git clone --no-hardlinks <repo> /tmp/antra-rc && cd /tmp/antra-rc && git checkout <candidate-sha> && cd app && wails build -skipbindings -ldflags "$(tools/ldflags.sh)"`
   (or take the `package` job's artifact when that job has a macOS runner). Expect `build/bin/Antra.app`, arm64, name Antra, id `io.github.anvh2.antra`. It is not signed (D-2).
3. A scratch Git repository with one commit (for Parts B to D): `mkdir ~/antra-scratch && cd ~/antra-scratch && git init -q && echo hi > README.md && git add . && git commit -qm init`.

## Part A: launch on a clean profile (10 min, no inference)

Commands:
```
T=$(mktemp -d); echo $T
HOME=$T AE_DATA_DIR=$T/data /tmp/antra-rc/app/build/bin/Antra.app/Contents/MacOS/Antra &
echo $!
```
Actions: wait for the window; complete the first-run guide as far as it goes; open Settings, Team, Workspace; quit with Cmd+Q.

Expected: the window paints (no white screen); `$T/data` holds the database and `antra.log`; no harness is required to see the UI; after quit, `pgrep -fl "$T"` prints nothing.

Failure indicators: blank WebView; "not ready" that never clears; `antra.log` with `start issue runtime` errors; leftover processes.

Evidence: screenshot of Overview, `ls $T/data`, `tail $T/data/antra.log`.

## Part B: integrated terminal (15 min, no inference)

Preconditions: link `~/antra-scratch` to a project (Projects, Link repository). Open Workspace, choose that repository.

| Step | Action | Expected | Failure indicator |
|---|---|---|---|
| B1 | Press Cmd+J | Terminal opens, prompt shown, `pwd` prints the repository path | no prompt; wrong directory |
| B2 | Run `echo $$`; Cmd+J (hide); Cmd+J (show); `echo $$` | Same number: hiding did not start or end a shell | different number |
| B3 | Run `sleep 120`, press Ctrl+C | Returns to the prompt | does not interrupt |
| B4 | Type `echo one`, Enter, then Ctrl+P | The previous command appears in the prompt (shell history); file search does NOT open | file search opens |
| B5 | Paste three lines | They run in order | lines lost or reordered |
| B6 | Run `printf '\033[31mred\033[0m\n'` | "red" shown in red | raw escape codes |
| B7 | Drag the window narrower and shorter; run `stty size` | Rows and columns match the visible area | stale size |
| B8 | Run `sleep 300 &`, note the number, then close the terminal (X) | `pgrep -fl "sleep 300"` in another Terminal.app prints nothing | the `sleep` is still alive (this is the bug fixed in this PR; it must be gone) |
| B9 | Cmd+J (opens a new shell); run `exit` | Message "Shell exited: 0" and a restart button | hangs |
| B10 | Open a terminal, then switch to another repository or leave Workspace | The shell ends (`pgrep -fl "zsh -f -i"` shows none from this app) | shell stays |
| B11 | Open a terminal; quit the app with Cmd+Q | `pgrep -fl "zsh -f -i"` shows none from this app | orphan shell |

Evidence: the `pgrep` outputs for B8, B10, B11. Note: the shell runs `zsh -f -i`, so it does not read your `.zshrc` (no aliases, no nvm). If you want your own rc files, that is a decision for you.

## Part C: file search and preview (5 min, no inference)

| Step | Action | Expected |
|---|---|---|
| C1 | In the scratch repository add `.env` (text `SECRET=1`), a symlink `ln -s /etc/hosts hosts-link`, a 1 MB text file and a binary file. In Workspace press Cmd+P | The list shows `README.md`, the text file, the binary file name; not `.env`, not `hosts-link`, nothing under `.git` |
| C2 | Choose the 1 MB file; choose the binary file | "exceeds the 256 KiB preview limit" and "binary files cannot be previewed" |
| C3 | Press Cmd+K, then Escape, then Cmd+P | Quick actions open and close; Cmd+P still opens search; none starts an agent (Today shows no new activity) |

## Part D: native runtime, minimal inference (about 25 min, about 6 short turns)

Requires Claude and Codex signed in. Use the scratch repository. Set Settings, Budget to $1.00 WARN before starting. Authorization for this inference is yours; the developer session did not run any.

| Step | Action | Expected | Failure indicator |
|---|---|---|---|
| D1 | Direct Chat with a Claude agent: "Reply with the word ok." | One reply; Session monitor shows reported tokens; no `ACP request failed` | error card; no usage |
| D2 | Send "Create a file notes.txt containing hi" | A Permission card appears; Allow once creates the file; Reject does not | no card, or file created without approval |
| D3 | Create issue "Add one line to README.md" assigned to a Claude Developer and a Reviewer, scratch repository, Start | One attempt: Developer turn, handoff, Reviewer turn; in review you can Accept; open the trace: each `agent.turn` shows `launch.effective` once | two executions; Done without delivery choice |
| D4 | Press Stop during a turn of a second similar issue | Turn stops, state Stopped with a cause; no further turn begins by itself for 2 minutes | resumes alone |
| D5 | Repeat D1 for a Codex agent | Reply; usage may show no cost (Codex reports none) | error |
| D6 | Set budget enforcement to HARD and start the same kind of issue with a Codex developer | Refused before the turn with the message that Codex reports no cost | turn runs |
| D7 | Quit Antra during a running turn, reopen | The attempt shows Interrupted; nothing runs until you press Retry; `pgrep -fl "claude|codex"` shows none from this app | auto-resume; orphan |

Evidence: the trace page, Session monitor screenshot, `pgrep` output after quit. Record the cost shown for each turn. Stop if any turn exceeds $1.00.

## Part E: decisions that only you can make

New on 2026-12-25: ADR-021 (an active Lead may start, stop and read executions from the CLI); whether AEP-39 (labelled Lead messages into an execution, ADR-022 draft) should proceed.

D-1 network and private dependencies; D-2 signing secrets; D-3 chat "Always allow"; D-4 release name, chat knowledge on demand versus inline, accepting C-02 and C-05; D-5 isolation from your own Claude setup; D-6 worktree location; QA-018 option 2; per-role MCP and plugin exclusions on Codex; the historical token and cost benchmarks (the manifest-first saving does not reproduce on the current packs, see the capability audit section 6); budget scope in Direct Chat (CX-1); names of the Playbooks and Context Handoff pages. Details: `m1-release-readiness-2026-12-23.md` section 14.

## Rollback

After Part F: `app/tools/antra-supervisor.sh upgrade --candidate <known-good bundle> --known-good <candidate bundle>` returns to the earlier build the same checked way (the schema is unchanged at 59, so no database restore is needed). Manual path:

Quit Antra, then restore the backup from Preconditions:
`cp $HOME/antra-backup-YYYYMMDD.sqlite ~/Library/Application\ Support/agentic-engineering/v2/collaboration.sqlite`
The upgrade path keeps a backup and a report beside the database and refuses a database from a newer schema, so a newer database does not open in an older build. Do not downgrade a database that the candidate has migrated; restore the backup instead.
