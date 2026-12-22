# Daily engineering UI

This UI-first increment adds six views and a global quick-action overlay to the existing shell without changing the
working board, chat, execution tracer, backend schemas or native provider setup.

| View | Existing data and actions | Backend integration still required |
| --- | --- | --- |
| Today | Issue review, failed/interrupted execution, live chat decisions and permissions, last manually checked CI failures, project filter and deep links | Durable inbox, read/unread, provider and retry alerts |
| Runtime Control | Current issue attempts and active direct chats, reported usage, configured app budget, owner-confirmed individual stop | Authoritative process registry, orphan/heartbeat/retry monitoring, actual subscription quota, atomic attempt-targeted and global emergency stop |
| Pull Requests | Project delivery records, manual read-only GitHub status, PR and issue links | External PR discovery, CI logs, review threads and authorized remediation |
| Playbooks | Eight versioned templates, project/repository scope, description preview/copy, owner-confirmed unassigned backlog issue creation | Custom template storage and automated orchestration |
| Global quick actions | Cmd/Ctrl+K or title-bar search; keyboard navigation of local pages, projects, issues and agents | Native global hotkey outside the app, full-text/repository search |
| Quick issue capture | Cmd/Ctrl+K → Create issue opens the existing manual issue composer, scoped to the active project or an explicitly selected project in All projects. No separate creation form or persistence path. | None for manual creation |
| Workspace | Compact repository activity table with active/changes/worktree filters, diff and trace links, checkout copy, and a separate full-width file browser with on-demand read-only preview/search | Native macOS acceptance, editor writes, live Git status and terminal integration |
| Context Handoff | Existing project profile/knowledge, issue and observed attempt metadata, owner-edited notes and preview/copy; drafts scoped to project/issue during the app session | Durable memory store, session transfer, reviewed context injection |

Status unavailable means unavailable, not zero. The UI does not infer provider
quota from token usage or start agents on page entry. PR status is a session-local,
explicitly refreshed snapshot, not an acceptance verdict. No permissions or
delivery gates have changed. The palette is in-app only; handoffs exclude raw
logs, chat transcripts, local absolute paths and project instructions from
automatic summaries. The Owner reviews and explicitly copies the handoff; draft
notes are session-local and are never injected into a model automatically.

The owner-confirmed stop controls reuse existing stop contracts and check the
currently observed target after confirmation; the backend still needs an
authoritative attempt/session-targeted stop API for stronger concurrency guarantees.

## Verification (2026-12-22)

- `npm run typecheck`: PASS.
- `npm run build`: PASS (non-blocking Radix directive and bundle-size warnings).
- `npm test`: 48/48 PASS, including `tests/daily-ui.test.mjs`, `tests/productivity-ui.test.mjs` against mocked Wails, and shared typography contract tests.
- Workspace: activity-first layout, scoped list/read mock, file preview/search/copy, cross-project/repository isolation, delayed preview discard, and recorded diff/checkout navigation exercised by the productivity test. Native Go workspace tests were added but not run here (Go/Wails toolchain unavailable).
- Native macOS/Wails visual acceptance, real provider quota and process lifecycle
  are not verified here. Browser screenshot attempt was blocked by a missing
  Chromium executable in the test environment.
- No paid inference or agent execution was performed.

## Workspace browsing contract

The new desktop methods `ListWorkspaceFiles` and `ReadWorkspaceFile` resolve a project-linked repository ID on every call. The frontend cannot pass an arbitrary filesystem root. Reads are bounded, root-confined, and exclude symlinks, Git internals, common credential names and generated directories. This is not a secret scanner. Source previews read the linked checkout, not the recorded agent worktree. Changes and Worktrees are captured execution evidence, not live Git or process state. No writes, shell commands, model calls or automatic context injection are performed. Older desktop builds retain captured evidence but need recompilation for file browsing.

## Integration handoff

Keep the UI modules under `src/daily/` and shell wiring limited to
`components/layout.ts` and `controller.ts`. Connect the pending capabilities to
authoritative APIs; preserve explicit authorization and unavailable states until
the corresponding backend contract is tested. Do not edit generated bindings
manually. Coordinate shared-checkout changes before editing the same files, and
do not force-push or reset another session's work.
