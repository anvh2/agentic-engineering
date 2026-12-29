# M1 final audit, hardening and demo readiness (2026-12-18)

Branch `hardening/m1-alpha3`, Draft PR #220. Baseline: master `c2590820`
(PR #216 and PR #219). Nothing here is merged, tagged or released.

Evidence classes used throughout:

- **VERIFIED-test**: a test on this branch shows it, and fails without the fix where a fix was made.
- **VERIFIED-CI**: a GitHub Actions job on this branch shows it (macOS runner where stated).
- **VERIFIED-code-read**: read in the code, no test runs it.
- **UNVERIFIED-needs-mac**: needs the app on a Mac, signed-in Claude/Codex, or paid inference. None of those were available, and no paid inference budget was granted, so none of these were simulated.

## 1. Feature audit matrix (14 modules)

Five auditors read the code and ran the tests per module; an independent QA
pass then re-checked every fix. Full per-feature tables and findings are in
the lab workspace (`aerl/m1-final/audit/*.md`, `aerl/m1-final/qa/QA-REPORT.md`).

| # | Module | Works? | Open after this pass |
|---|---|---|---|
| 1 | Project & repository management | VERIFIED-test (create, link Git root, dedupe, worktrees, git checks, snapshots). Fixed: `~/` paths stored unexpanded (P-03). | P-05 unlink not guarded against running executions; QA-04 rows linked with `~/` before this build are not rewritten. |
| 2 | Team, agents, roles & harness configuration | VERIFIED-test (agent CRUD, busy agent guard, roles, model catalog, doctor, preflight). Fixed: harness and `gh` not found when the app starts from Finder (A-02/P-04/W-02). | Agent isolation from the user's MCP/hooks (A-10) still open; skill exclusions on Codex UNVERIFIED-needs-mac. |
| 3 | Engineering Knowledge & context injection | VERIFIED-test (GitHub/JSON/local sources, selection, manifest-first, 24 KB budget). Fixed: declared sha256 now checked at import/sync (P-06). Chat now reads knowledge on demand (`antra knowledge`). | P-07..P-10 context items (on-demand discovery weak for developers, library/role text outside the budget). Owner decision on on-demand vs inline. |
| 4 | Backlog & Working lifecycle | VERIFIED-test (validation, assignee ≠ reviewer, guarded status changes, manual completion, comments). Fixed: drag to In Progress now asks through a native dialog (U-10/QA-01). | `window.prompt` fields (issue prefix, tool notes, environments) do nothing on macOS. |
| 5 | Direct Chat & conversation management | VERIFIED-test (new, auto-title, rename, archive, restore, isolation, persistence, drafts). Fixed: lost refused prompt (U-05), stale draft (U-07), slash commands/usage "Unavailable" (U-02). | C-02 one chat turn per harness at a time across all agents; C-08 archive/send race (P2). |
| 6 | Native Claude/Codex execution | VERIFIED-test with AgentMock (phases, retries, limits, leases, crash recovery, escalation, review rounds, budget gate). | Real `claude -p` / `codex exec` runs UNVERIFIED-needs-mac. |
| 7 | Session continuity & context isolation | VERIFIED-test (one process per turn, resume by native session id, session-identity change, per-turn MCP token, one worktree per issue). | Real resume behaviour UNVERIFIED-needs-mac. |
| 8 | Permission card & Decision card | VERIFIED-test (approve, reject, stop, timeout, disconnect, stale/foreign answers refused). Fixed: Stop sometimes recorded as "disconnected" (C-01); approvals now stored in history (C-04/U-03) and shown as what the Owner chose (QA-03); "Needs your approval" shown on the Chat rail from any page (U-04/QA-02). | Codex Decision card parity (C-07) and real cards UNVERIFIED-needs-mac. |
| 9 | Code review & delivery | VERIFIED-test (independent review gate, plan preview, keep isolated, patches, local commits, push + draft PR against a fake remote, retry/redrive). Fixed: `gh` from Finder launch. | Real draft PR via `gh` UNVERIFIED-needs-mac. |
| 10 | Antra CLI & agent capabilities | VERIFIED-test (socket 0600, hashed tokens, project scope, limits, real services). Fixed: an agent can no longer reopen a Done issue (C-03); `antra issue assign --reviewer` so a Lead can make an issue startable (new). | C-05 the CLI is available in Direct Chat only, not inside issue executions. Codex chat runs read-only, so Codex is not a good Lead (see §6). |
| 11 | Usage, cost, budget & observability | VERIFIED-test (usage table, Claude per-turn normalisation, WARN/HARD, DuckDB store, tracer). Fixed: Settings now says Stop-before-next-turn refuses Codex turns (D-04). | Native token counts UNVERIFIED-needs-mac. |
| 12 | Search, settings & application lifecycle | VERIFIED-test (start without holding locks, ordered shutdown, CLI server after runtime). Fixed: newer database and second instance now named (D-03); `antra.log` (0600, rotated at 5 MiB); every alert and confirm now reaches the Owner on macOS (QA-05). | Process watcher after a crash UNVERIFIED-needs-mac. |
| 13 | Database, migration, backup & recovery | VERIFIED-test (forward-only checksummed migrations 001-058, real alpha.1 fixture opened by HEAD with every row kept, backup before migrate, all-or-nothing upgrade, newer-schema refusal). | D-10 full in-memory schema rebuild on each launch (P2). |
| 14 | macOS packaging & installation | VERIFIED-CI: internal DMG built, ad-hoc signed and verified on the macOS runner for this PR. Fixed: version stamped (`antra version`, bundle strings), bundle id `io.github.anvh2.antra`, window title "Antra", tag builds also produce the internal DMG. | D-01 signing secrets missing, so no signed/notarised build; D-02 hardened-runtime entitlements (fix on unmerged branch `claude/macos-notarize-app`); install from DMG UNVERIFIED-needs-mac. |

## 2. Findings and fixes by priority

Audit severities: P0 correctness, data loss, security, reliability; P1 product
experience, performance, efficiency; P2 engineering quality.

### P0 (all fixed)

| ID | Finding | Fix |
|---|---|---|
| P-01/W-01 | `agentmock` build broken on master, so the mock CI checks and the UI mock app did not compile | `24e0b7a7`; CI now vets and builds with `-tags agentmock` |
| P-02 | 8 MiB git evidence limit and stderr cap never applied (`io.Copy` bypassed `Write`) | `582e5024` |
| W-02 | Draft PR delivery could not find `gh` when Antra starts from Finder | `80b0ba1a` |
| D-01 (part) | Tag builds produced no installable build | `b98c5e97` internal DMG on tags too. Signing secrets remain an Owner action. |

### P1 (fixed)

| ID | Finding | Fix |
|---|---|---|
| C-01 | Stop while a card waits sometimes recorded as "disconnected" (2.5-6 % of runs) | `6ece11b4`; 300 race runs clean, 9 failures with the fix reverted |
| C-03 | Any chat agent could reopen a Director-closed issue | `a29e8ac3` |
| C-04/U-03 | Owner approvals and answers were not stored | `73f067c4`, `a7909cab` |
| U-01 | Executions page reset search and filters on every runtime event | `eb908d1d` |
| U-02, U-05, U-07 | Chat: commands and usage "Unavailable", refused prompt lost, stale draft | `eb908d1d` |
| U-04/QA-02 | No "waiting for you" sign outside the open conversation | `eb908d1d`, `a7909cab` |
| U-10/QA-01 | Drag to In Progress started a paid run with no confirmation; then the confirmation never showed on macOS | `eb908d1d`, `a7909cab` (native dialog) |
| P-03 | `~/` repository path stored unexpanded | `bada21d4` |
| P-06 | Knowledge sha256 checked only at launch | `701597f5` |
| D-03 | Start failures invisible; logs only on stderr | `79f5a01b` |
| D-04 | Budget guidance wrong for Codex | `c0af6721` |
| D-05 | Version never stamped | `b98c5e97` |
| D-06 | Master not tested after merge | `24e0b7a7` (push trigger on master) |
| Context | First-turn Antra overhead about 2,541 tokens, follow-ups about 166 | `b35af6f2`, `70091886`, `282092f9` (see §3) |
| Lead flow | CLI could not set a reviewer, so a Lead-filed issue could not start | `983990bc` |

### P2 (fixed)

| ID | Finding | Fix |
|---|---|---|
| C-06 | Docs claimed Claude chat is read-only | `9b1e00bb` |
| D-08/U-12 | Product name mixed ("Agentic Engineering") | `a8823a49` |
| QA-03 | Stored approvals read "Failed"/"Running" | `a7909cab` |
| QA-05 | Every `window.alert`/`window.confirm` silent on macOS | `a7909cab` |

### Open (not fixed in this pass)

| ID | Sev | Finding | Why open / workaround |
|---|---|---|---|
| C-02 | P1 | One chat turn per harness at a time, across all agents | Design limit of the ACP pool; needs M2 pool work. Demo: chat with one agent at a time. |
| C-05 | P1 | CLI not available inside issue executions | Needs per-execution grants; M2 (Lead delegation). Demo: the Lead works from Direct Chat. |
| P-05 | P1 | Unlinking a repository is not guarded against executions that use it | **Fixed later in `cf1404c1`** (unfinished executions and incomplete deliveries refuse the unlink); verified 2026-12-19, see [round 5](m1-final-hardening-2026-12-19.md). |
| D-02 | P1 | Hardened runtime without entitlements in signed builds | Fix exists on `claude/macos-notarize-app` (`bab5857a`), not landed here. Owner decision. |
| QA-04 | P2 | Repositories linked with `~/` before this build keep the old path | Unlink and link again with the folder picker. |
| C-07..C-12, D-07, D-09, D-10, P-07..P-16, U-06, U-08, U-09, U-11, U-13..U-15 | P2/context | See the audit files | Not demo-breaking. |
| — | P2 | `window.prompt` (issue prefix, project tool notes, environments) does nothing on macOS | Needs an in-app input; not in the demo flow. |

## 3. Native performance and context (before/after)

Measured on the exact prompt bytes Antra adds (bytes/4 as the token estimate);
full method in `context-efficiency-audit.md`.

| Turn | Before | After |
|---|---|---|
| First message, new native session | 10,164 B (about 2,541 tokens) | 404 B (about 101 tokens) |
| Follow-up, live session | 664 B (about 166 tokens) | 0 |
| After restart, new session | 10,543 B (about 2,636 tokens) | 783 B (about 196 tokens) |

About 32,500 of the reported 35,126 initial tokens come from the native harness
itself (Claude Code system prompt, tools, skills, MCP, memory files), which
Antra does not change. Real token, cache, cost and latency numbers need a run on
a Mac with Claude signed in: UNVERIFIED-needs-mac (steps in
`context-efficiency-audit.md` §5).

## 4. Test evidence

See the PR description for the exact commit tested and the results of the
final run. Every fix in §2 has a test that fails without it, except `6ece11b4`,
which the existing permission and decision Stop tests catch under repetition.
No test assertion was removed or weakened; the only edit to an existing
assertion list adds the `knowledge` command.

Known environment-only failures on Linux, identical at the baseline and at
HEAD: 8 tests in `internal/external/acpclient` and 12 in
`internal/external/agent` ("list processes: unsupported operation"; the
process table is macOS-only). They run on the macOS CI job.

## 5. Release candidate packaging

- Version: `v0.1.0-alpha.3` already points at `c2590820`, so this RC needs a new name (suggested `v0.1.0-alpha.4`). The Owner tags; nothing was tagged here.
- PR builds: the macOS job builds `Antra.app` with the version stamped (`dev-<sha>`), ad-hoc signs it, verifies it and uploads `antra-macos-arm64` (DMG). VERIFIED-CI.
- Tag builds: produce the same internal DMG with `<tag>-internal`; the signed and notarised path still needs the `macos-signing` secrets (D-01) and the entitlements fix (D-02).
- Install on a Mac: UNVERIFIED-needs-mac. Steps in §7.

## 6. Customer demo script

Scenario: the Owner talks to the Lead, the Lead analyses and files an issue
through the Antra CLI, an agent executes it, the Owner handles a permission or
decision, then review, delivery and a look at usage and execution evidence.

Team for the demo: Lead on **Claude** (Codex chat runs read-only and cannot
reach the CLI socket without escalation), Developer and Reviewer as two
different agents. Budget on **Warn**.

1. **Chat with the Lead.** Chat → the Lead → New conversation. Ask for a short analysis of a known small problem in the demo repository and to file it: "File it as an issue with `antra issue create`, then `antra issue assign <key> --assignee <dev> --reviewer <reviewer>`." Each `antra` command may raise a Permission card: allow it.
2. **Show the issue.** Work → Working: the new issue shows with assignee and reviewer.
3. **Start it.** Drag the card to In Progress (a native "Start execution" dialog asks first), or open the issue and press **Start execution**.
4. **Owner in the loop.** While it runs, open Overview: if a chat agent waits on a card, the Chat rail shows "Needs your approval". Answer it in Chat.
5. **Review.** The reviewer runs after implementation; the issue moves to In Review. Open the review result.
6. **Delivery.** Accept with the delivery plan preview. For the demo, "Keep isolated" or local commits avoid pushing to a real remote; a draft PR needs `gh auth status` to pass first.
7. **Evidence.** Insights → Executions: the attempt, turns, tools and usage. Chat → `/usage` for the chat cost.

## 7. Pre-demo checklist (on the demo Mac)

1. Back up `~/Library/Application Support/agentic-engineering/v2` (Antra also backs up before a migration).
2. Download `antra-macos-arm64` from the newest "macOS alpha release" run of PR #220, open the DMG, drag Antra to Applications, then open it once with Control-click → Open, or on macOS 15 and later System Settings → Privacy & Security → Open Anyway (ad-hoc signed, not notarised).
3. Quit any other Antra; start Antra from Finder, not from a terminal.
4. Settings / environment: Claude, Codex and `gh` all found. In a terminal: `claude --version`, `codex --version`, `gh auth status`.
5. The first lines of `~/Library/Application Support/agentic-engineering/v2/antra.log` show the version.
6. Projects: the demo repository shows an absolute path (not `~/…`); if not, unlink and link it again with the folder picker.
7. Team: Lead (Claude), Developer, Reviewer active; Settings budget on Warn.
8. Rehearse once end to end on a small issue, including one allowed and one declined Permission card, and the Start execution dialog.
9. If the drag dialog does not show, use the **Start execution** button.

## 8. Known limitations

- Not verified on a Mac in this pass: install from the DMG, Gatekeeper, native Claude/Codex turns, real Permission/Decision cards, process cleanup after a crash, real draft PRs, native token counts.
- No signed or notarised build until the Owner adds the signing secrets (D-01) and lands the entitlements fix (D-02).
- C-02, C-05, P-05, QA-04 and `window.prompt` fields, as in §2.
- Chat relies on the agent reading `antra knowledge show --required`; whether agents do so reliably needs real runs (Owner decision: on-demand, recommended, or inline security and autonomy standards, about +1,250 tokens).

## 9. Owner acceptance checklist

- [ ] Pre-demo checklist (§7) passes on the demo Mac.
- [ ] Demo script (§6) runs end to end once.
- [ ] Upgrade: an alpha.2 data directory opens with every project, issue and conversation kept.
- [ ] Decide the RC name and tag it (suggested `v0.1.0-alpha.4`).
- [ ] Decide on-demand knowledge in chat vs inline standards.
- [ ] Add `macos-signing` secrets; decide whether to land `bab5857a` (entitlements).
- [ ] Accept C-02, C-05 and P-05 as known M1 limits, or ask for them before release.
- [ ] Review and merge PR #220.

## 10. M2 readiness

| M2 capability | Foundation today | Gap / prerequisite |
|---|---|---|
| Lead classification, delegation, escalation | Lead can file and assign issues from Direct Chat through the CLI; escalation is a first-class outcome (ADR-016) | CLI grants inside executions (C-05); role-based CLI authorization; Lead autonomy rules |
| Autonomous engineering team | Assignee/reviewer workflow with retries, review rounds, budget gate | Owner start stays manual by design; needs policy for auto-start and spend limits |
| Developer/Reviewer shared worktree | One worktree per issue and repository, shared by assignee and reviewer, leases | Ready; needs real-run evidence |
| Agent-to-agent collaboration | MCP `send_message`/`read_messages`, issue conversation | No chat-to-chat; one chat turn per harness (C-02) |
| Human-in-the-loop governance | Permission/Decision cards, stored approvals, Director-only Done/reopen | Codex Decision parity (C-07); approval audit beyond chat history |
| Efficient native execution | Antra chat overhead about 101 tokens first turn, 0 on follow-ups | Native benchmark on a Mac; P-08/P-09 execution context |
| Reliable execution, review, delivery | AgentMock suites, crash recovery, idempotent delivery ledger | Real-run evidence; signed builds; unlink guard (P-05) |

Suggested M2 order:

1. Evidence first: run the native benchmark and 4-5 real scenarios on a Mac (prerequisite for every claim below).
2. CLI grants inside executions with role-based authorization (C-05), so a Lead can delegate from an execution.
3. ACP pool per conversation instead of per harness (C-02), so several agents can chat at once.
4. Guard repository unlink and migrate stored paths (P-05, QA-04).
5. Codex Decision parity and approval audit (C-07).
6. Execution context budget for library, role and project text (P-08, P-09).
