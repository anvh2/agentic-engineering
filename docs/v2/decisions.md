# V2 architecture decisions

Author: Codex; 2026-11-26 UTC. Initial review candidates. User-confirmed product directions are distinguished from implementation proposals. See codex-analysis.md for source evidence.

## ADR-001 — Extend the desktop prototype with an embedded Go core

Status: user-confirmed direction; detailed boundary pending joint review.

Use app/ with Wails, SQLite and embedded MCP. Direct calls between packages; native agent subprocesses are not replacement workers. Retain V1 in source and preserve all V1 state. Alternative: extend Mastra scheduler. Rejected for V2 because it carries worker restrictions and an orchestration framework the charter excludes. Cost: Go reimplementation of selected invariants and migration of demo UI to real bindings.

## ADR-002 — Separate identity, execution, responsibility and acceptance

Status: proposed.

Agent identifies a native harness; role is a versioned knowledge snapshot on a session. A task can have successive sessions. Process exit never establishes task acceptance. Agent mutation tools can submit work, report blockers and coordinate ownership; trusted verification/review decides acceptance on an exact revision. Alternative: one role per provider or completed process = done. Rejected because it conflates responsibility with capability and makes false success possible.

## ADR-003 — Session-scoped authenticated Streamable HTTP

Status: proposed, native compatibility gate required.

Use the official Go MCP SDK and loopback HTTP, one bearer principal per provisioned session, server-derived scope and identity. Native per-session configuration must preserve other native MCP servers and settings. Credentials never go in source, logs or argv. Reject foreign Origin and Host, enforce bounded requests and redact internal failures. Alternative: permanent stdio broker or unauthenticated localhost. Rejected because extra broker adds lifecycle burden and localhost alone is not authentication. Stateless transport is preferred for bounded collaboration calls if installed clients support it; domain sessions remain durable regardless of MCP transport session IDs.

## ADR-004 — SQLite is the durable coordination authority

Status: proposed.

Use transactions for ownership, revisions, messages, idempotency and event persistence. One database per V2 runtime; agent scope determines access, not caller-supplied project IDs. Reads do not consume messages. Use source ordering plus monotonic sequence; timestamps are presentation data. No broker, timer-driven inference or distributed scheduler. Alternative: keep bootstrap files. Rejected because multi-record changes, paging and crash consistency need a real transactional boundary. The bootstrap directory is retired only after native MCP exchange is verified.

## ADR-005 — Preserve native harnesses; verify outcomes independently

Status: confirmed principle; concrete lifecycle/security implementation pending experiments.

Preserve tools, skills, native memory/rules, hooks, planning and approvals. Do not reuse V1 fixed tool disabling or replace native prompts. Snapshot appended engineering fundamentals and scope. Invoke native start/resume only through version-validated interfaces; support provider-specific capabilities rather than pretend parity. Independent sandboxed verification remains required for generated code. Approval requests remain actionable or visibly blocked; never auto-approve unknown permissions. Existing user sessions are not app-owned.

## ADR-006 — Unknown telemetry remains unknown

Status: proposed.

Persist native raw event identity and normalization provenance. Null differs from zero. Cumulative and delta usage cannot both contribute to aggregates. Subscription charges, API-equivalent estimates and reported billed cost are separate fields. No exact spend guarantee where usage arrives late. Alternative: assume zero when missing or label token-rate estimates billed cost. Rejected because it misrepresents cost and defeats budget decisions.

## ADR-007 — Preserve data and make packaging claims separately

Status: proposed.

V2 starts with a new database and explicit schema migrations. No automatic V1 import, deletion or persisted identifier changes. Single DMG includes compiled Go/Wails frontend, MCP, SQLite and knowledge defaults; CLIs remain discovered external native installations. Build, launch, clean-machine install, signature, notarization and upgrade preservation are separate acceptance evidence. A local unsigned build proves none of the latter.

## Reconciliation checkpoint: native evidence changes the M1 design

2026-11-26 UTC. Claude independently reviewed the analysis and demonstrated native MCP with installed clients. Original review and Codex response are retained in reviews/. The initial architecture above is superseded for M1 where specified here:

- One process per native turn; native session ID provides continuity. App-server is a researched alternative for interactive approvals, not an M1 dependency.
- Per-turn tokens and participant-addressed messages replace per-session credential lifetime and session-addressed mail. Startup must explicitly revoke tokens for interrupted turns; a crash alone does not invalidate a TTL.
- Five collaboration tools only. Their approval may be scoped to this server so headless clients can call them. Preserve all other native MCP configuration and tool permissions; do not use Claude strict-mcp-config by default.
- Fetched cursor is sufficient for M1 if explicit replay remains possible. It is not evidence of action or acknowledgement.
- Wake coordination is deterministic, single-flight and coalesced, with explicit objective authorization/budget. No default authorization to spend 24 turns.
- Go 1.25 and official MCP SDK 1.8.0 are selected, verified from cached source and installed compiler. SQLite is Claude's package responsibility; dependency reconciliation occurs on integration.

Headless native editing permissions, compaction survival and live cancellation remain gates for M2. The source-level MCP contract is frozen; native launcher corrections await Claude acknowledgement. Neither agent agreement nor these ADRs approve a master merge or permanent DNA change.

## ADR-008 — Runtime-provided turn context and the effective launch configuration (M1)

Amended 2026-12-12 by ADR-013: `claim_task` is removed and the runtime also submits and hands off. Amended 2026-12-23 by ADR-019: an updated or moved harness binary no longer ends a session by itself.

Status: implemented on `fix/m0.2-native-telemetry` (PR #153, revised 2026-12-09 after review). Integrated with the Environment Doctor on `fix/m0.1-usage-reliability` (PR #147, 2026-12-09), where Working, preview and direct Chat share the resolver. Native benchmark pending. Evidence: [m1-runtime-efficiency.md](evidence/m1-runtime-efficiency.md).

The runtime gives each turn what it already holds, so the agent does not spend model round-trips fetching it:

- The task is assigned before the first turn, through the same CAS transition and owner as `claim_task`.
- A new session gets the objective, bounded to 12 KiB.
- Each turn gets its unread messages, bounded to 16 KiB. They are marked fetched only after the turn succeeds, and the cursor is monotonic.

`claim_task` keeps its single-winner contract; the trusted `AssignTask` is idempotent. Mutation tools return receipts instead of echoing content.

**Native first.** Neither runtime profile turns off a native capability. NATIVE is unchanged and pinned by golden tests. LEAN (`LEAN/2`) reduces only Agentic Engineering's own overhead: Claude loads the collaboration tools up front, and the prompt adds scoped reading guidance. A capability is turned off only by an explicit owner preference for a role and harness. The runtime enforces it where the harness can (Claude `skillOverrides`, verified offline) and refuses it where it cannot (Codex), never dropping it silently.

**One effective launch configuration.** `agent.ResolveLaunch` combines native defaults, explicit role preferences and the profile into one `LaunchConfig`:

- its `Native()` value is both what execution applies and what a preview shows;
- its `Fingerprint()` is the session compatibility key, so a session is resumed only when its binary, fingerprint and bootstrap all match.

The fingerprint lives in the existing `execution_runs.launch` JSON, so no migration is needed. The Environment Doctor (PR #152) owns discovery, role preferences and their storage, and plugs in through `issues.Config.RolePreferences`, which has the signature of its `Registry.RoleSkillPreferences`. Since ADR-018 the launch configuration belongs to `execution/runtime`, role preferences are passed to `runtime.NewLauncher`, and the fingerprint lives in `execution_turns.launch`.

Alternatives considered and rejected:

- **LEAN/1:** it disabled auto-memory, connectors, skill descriptions, Codex apps and plugins by default, which silently sacrificed native capabilities.
- **Idempotent `claim_task`:** it breaks the single-winner contract.
- **A session-configuration column:** it needs an unapproved migration.
- **A second discovery or preference store in the runtime:** these are #152's.
- **A separate preview resolver:** #152's `PreviewClaudeRoleSettings` could drift from execution, and it is removed on #147.
- **Leaving direct Chat on native defaults:** that would let a role's exclusion apply in Working but silently not in Chat. Chat resolves the same `LaunchConfig` (NATIVE profile, because Chat has no collaboration tools) and passes the overrides to `claude-agent-acp` as `_meta.claudeCode.options.settings`, or refuses them on Codex.

**Amendment 2026-12-18 (owner decision, PR #220): strict isolation for Claude.** This supersedes "Native first" for Claude sessions. A Claude Opus Direct Chat that only said "Hi" used 24,981 tokens; measured from the recorded native requests, the harness defaults, not Antra, made up nearly all of it (the plain `claude -p "Hi"` in the same repository is 24,195). The Owner chose the strict set over two milder ones that kept subagents or auto-memory. `agent.ResolveLaunch` gives every Claude launch `Isolation: STRICT/1`, applied to Working turns (`--settings`, `--disallowedTools`), agent chat and the console (`_meta.claudeCode.options.settings` and `.disallowedTools` to `claude-agent-acp`):

- **Settings (flag settings, one session):** `autoMemoryEnabled: false` (Antra's approved knowledge replaces an unapproved memory channel), `disableClaudeAiConnectors: true` (the account's mail, calendar and documents), `skillListingMaxDescChars: 120` and `skillListingBudgetFraction: 0.0001` (every skill stays listed and invocable; only descriptions are cut).
- **Denied tools:** `Agent` (Antra owns orchestration), `ScheduleWakeup`, `ListAgents`, `ReportFindings` (host features Antra does not provide). With `Agent` denied the harness exposes `WebFetch` directly, so fetching a page still works.
- **Kept:** setting sources, permissions and permission mode, the sandbox, `CLAUDE.md`/`AGENTS.md`, project MCP servers, hooks, `AskUserQuestion` (Decision cards), the Owner's files. No `--setting-sources`, `--strict-mcp-config`, `--bare`, `--tools` or `--disable-slash-commands`.
- **Not silent:** the set is versioned and part of the fingerprint (`NATIVE+isolation:STRICT/1`), so a session started under another set is not resumed, and the role launch preview and each run's recorded profile show it. Codex is unchanged.

Rejected: removing `AskUserQuestion` (about 1,300 tokens; it backs Decision cards), dropping user setting sources (loses the Owner's permission rules), `--bare` (no OAuth). Measurements: [native context isolation](evidence/native-context-isolation-2026-12-18.md).

**Amendment 2026-12-19 (PR #220, pending Owner acceptance): the isolation and two launch policies are the Owner's choices.** Three parts of the amendment above were not Owner-visible, or decided for the Owner:

- **Owner-selectable isolation.** `STRICT/1` is now the *Optimized* mode of three: *Native defaults* (no lever), *Optimized* (all five levers, byte-identical to `STRICT/1` and still its fingerprint, so live sessions and stored records keep their meaning) and *Custom* (a chosen subset, fingerprint `CUSTOM/1:<levers>`). The five levers are auto-memory, account connectors, short skill listing, native subagents and the three host-only tools. The choice lives in the existing settings JSON (`claude_isolation`, `claude_isolation_levers`; unset means Optimized), so there is no migration and an upgrade changes nothing. It is written only through `SaveClaudeIsolation`; saving the budget keeps it. Permissions, sandbox, sign-in and approvals are not levers. Codex has no levers: Antra adds only the fixed changes the Settings page lists. A change applies to sessions started afterwards; the pool key and the chat scope already contain the fingerprint, so a live session keeps its set and a conversation continues in a new native session with the existing recap.
- **Saved skill exclusions: preference by default, requirement by Owner choice.** A saved exclusion is the Owner's explicit choice, so running without it must never be silent, and M1 had no way to say "this one is required". `RequireSkillExclusions` (`require_skill_exclusions`, written through `SaveLaunchPolicy`) selects. *Off (default):* Claude enforces the exclusion; a harness that cannot (Codex) records the names in `LaunchConfig.UnenforcedSkills`, runs the turn, and says so in the issue's preflight notice before any turn, the chat, the role launch preview and the turn span (`launch.effective`). *On:* the previous ADR-008 behavior returns: the launch is refused with `PREFLIGHT_SKILL_EXCLUSION_UNSUPPORTED`, the preview and the chat refuse. New Codex saves were already rejected by the team service, so only legacy rows reach this path. `CodexArgs` and the ACP pool still refuse an `ExcludedSkills` that reaches them. Mandatory controls (permissions, sandbox, the mandatory knowledge) are not exclusions and are not affected.
- **Direct Chat's mandatory knowledge.** Working injects Engineering DNA, the role and the approved bootstrap standards; Direct Chat injected nothing and relied on the agent running `antra knowledge show --required`. `InlineChatKnowledge` (`inline_chat_knowledge`, via `SaveLaunchPolicy`; default off, the on-demand design of 2026-12-18) lets the Owner put that same tier in a chat session's first message, at a measured cost in input tokens. Either way, `antra knowledge show` now appends the document id to `reads.log` in the conversation's knowledge directory and the chat records `knowledge.read.observed` events, so a read is evidence and an available or listed document is not.
- **Launch settings are read once per turn and survive a failed read.** The launcher remembers the choices it last read and reuses them when the store cannot be read, so a run in progress keeps the Owner's choice instead of failing or reverting; with nothing ever read, the budget gate (which reads the same store) refuses to start the turn.

Alternatives rejected: a per-lever Codex equivalent (no verified native setting for skills; per-role MCP exclusion on Codex has a verified mechanism, `-c mcp_servers.<name>.enabled=false`, and is deferred, see the 2026-12-19 evidence), storing the choice per project (the harness defaults are a machine-level decision), and a new table (JSON metadata is enough).

## ADR-009 — Native command telemetry is reconciled against Codex's own session record

Date: 2026-12-09. Status: accepted (implementation evidence only; not yet native-authenticated).

AEP-12 showed that `codex exec --json` reports a batched code-mode `exec` call as one `command_execution` carrying only the first command. The Developer's `git add` and `git commit` (both exit 128) existed only in the thread's rollout under `~/.codex/sessions`, so Evidence, Activity and the gates never saw them.

Decision:

- After a Codex turn completes, both the per-turn stream and the persistent app-server path read the thread's rollout, restricted to the latest top-level turn, bounded in bytes, with the thread ID validated before it enters a path pattern.
- Commands already reported by the stream are subtracted as a multiset. A repeated command is neither lost nor doubled.
- The rest become `ae.command.reconciled` events through the normal emit path. They carry `source: codex-rollout` and their batch position, so a recovered command is never presented as a stream event.
- A batch whose commands cannot be matched to results is reported without command text (`PARTIAL`), never invented.
- Each turn records `STREAM_COMPLETE`, `RECONCILED`, `PARTIAL` or `UNAVAILABLE`. A missing rollout is `UNAVAILABLE`, never "complete". A lost turn (no completion and no interruption) is not assessed.
- Amendment 2026-12-10 (found by the BM-3 Stop and Retry exercise on AEP-15): a **stopped** turn is assessed too. Codex had run `git add` and `git commit` (both exit 128) before the owner pressed Stop; the turn was not reconciled, and the Retry resumed the same thread and read only its own turn, so the two refusals never reached Evidence while the Developer's report cited them. An interrupted run is now reconciled from the turn Codex recorded **starting after the run began** (two seconds of clock skew allowed). Without such a turn (the stop came before Codex wrote the new one, or the latest turn is an earlier Stop's) the state is `UNAVAILABLE` and nothing is attributed. A turn whose record shows no stop is `PARTIAL`, and a call still in flight at the stop has no recorded result and is never reported or given an exit code.
- Amendment 2026-12-10 (found by the BPDT-02 crash exercise): a turn the **application lost** (killed, crashed, power cut) is assessed on the next start, once, by the same rules. The Codex child outlives its parent by seconds and may run more calls after the last event the app stored, so the restart reads the thread's record for the turn that began after the lost turn did, adds the commands the stored stream lacks (source `codex-rollout`), and sets the run's command telemetry (`RECONCILED`, `PARTIAL` when the record shows no stop, `UNAVAILABLE` when no record or no owned turn exists). It reads the default Codex homes only: a turn that ran under a private CODEX_HOME reads as `UNAVAILABLE`. A lost turn's **tokens** are taken the same way: the record's running total for the turn becomes a `PARTIAL` usage row (a lower bound, because a request in flight is not counted), and, being a thread total, the baseline the next turn is measured against, so a Retry no longer carries the lost turn's tokens. A stopped turn gets the same row from the record. The turn's `ended_at` and the crashed trace's end are the last activity the application recorded, not the restart time, so downtime is never turn time.
- Amendment 2026-12-12 (#189): the **tokens of a lost Claude turn** are read on the next start from Claude Code's own transcript (`projects/*/<session>.jsonl` under `CLAUDE_CONFIG_DIR` or `~/.claude`). Each main-thread request recorded between the turn's start and the session's next turn counts once, with its last counters. The result is a `PARTIAL` row per model without a cost: a request in flight and subagents are not in it. It is never a baseline, and a turn that has usage is not read again. A missing, ambiguous or unreadable transcript, or one in an unknown shape, leaves the usage unknown, not zero. A `PARTIAL` row no longer prevents the next turn from confirming its session totals, because the confirmation is an exact match that fails when the totals hold the lost turn. The processes a crash leaves behind are ended without a restart by a watcher process ([option B](evidence/proposals/crash-process-containment.md), approved by the owner on 2026-12-12).

Alternatives rejected: trusting the stream (the AEP-12 defect), parsing the rollout for every item (duplicates the stream and doubles risk), and failing the turn when the rollout is unreadable (telemetry is observability, not a gate on the work).

## ADR-010 — Acceptance criteria declare how they are established (superseded)

Date: 2026-12-09. Status: superseded by the owner scope change in #188 on 2026-12-11; the criteria feature is removed. See [current contract](evidence/acceptance-criteria-removal.md). The following records the previous decision.

The reviewer gate treated any criterion whose text contained `test`, `build`, `typecheck`, `lint`, `vet` or `race` as needing a passing test run. A docs-only criterion that mentioned those checks conditionally was downgraded in AEP-12, and a criterion without such a word could be passed with a test run that never happened.

A criterion's kind is read from what the Director wrote, never from keywords:

| Kind | Declared by | A review establishes it with |
| --- | --- | --- |
| `AUTOMATED` | `[automated]`, or a verification command named in inline code | a cited command the runtime observed succeed |
| `EVIDENCE_REVIEW` | default | inspected evidence; a command is optional |
| `MANUAL` | `[manual]` | nothing: it becomes `BLOCKED` / `OWNER_VERIFICATION` for the Director |
| `CONDITIONAL` | `[conditional]` | `NOT_APPLICABLE` with a reason when the condition does not hold, otherwise like the kind it names |

Whatever the criterion says, a cited test, build, vet, lint or typecheck command must have been observed: a claimed run has to be real. The reviewer's own judgement still decides which checks a criterion asks for; the runtime enforces only what the Director declared and what the reviewer claimed. The cost is that an untagged "tests pass" criterion is inspected rather than gated; Directors who want the gate write `[automated]` or name the command.

## ADR-011 — Instruction authority and Git ownership

Date: 2026-12-09. Status: accepted (implementation evidence only).

Sources of instruction, highest first: runtime safety (sandbox, permissions, credentials, workspace isolation), runtime Git and delivery ownership, project policy, role guidance, the task, a Director message. The first two are binding: enforced by the native harness or the runtime, never lifted by a task or message. Project and role guidance may be narrowed by the task and refined by a later Director message.

Amendment, 2026-12-13: the ranking was also written as a function, `issues.Overrides`, that only tests called. It is removed. The order above is unchanged; it is stated to agents in the bootstrap and enforced by the native harness and the runtime.

Git ownership: the runtime owns staging, snapshots, refs and delivery. An agent never needs to commit for its work to be captured and delivered, and `NO_COMMITS` is verified by the runtime after the turn.

For a Codex Developer the sandbox's refusal of `git add` and `git commit` is binding; "do not try them" is advice. A task or Director may ask for the attempt as a probe, because a refused attempt widens nothing, and the agent reports the refusal exactly. A request for anything the binding rules forbid is answered once, with the nearest allowed alternative. Every bootstrap states this so the outcome no longer depends on which message the agent weighed last (AEP-12: complied once, declined twice).

The sandbox is not weakened. Granting Git metadata would expose the canonical repository's refs and every other worktree.

## ADR-012 — One worktree per issue and repository

Date: 2026-12-12. Status: accepted (owner decision).

The Developer and the Reviewer of an issue share one worktree per linked repository, in every round and retry. Under the CURRENT policy that is the Director's own checkout. Turns stay sequential, and each participant keeps its own native session. Different issues never share a worktree.

- The runtime still captures each handoff as a snapshot commit with a patch and an evidence ref. The reviewer is given the diff of that snapshot.
- The content must equal the captured tree before a review starts, when it ends and at acceptance. HEAD and branch must not move during a review. Otherwise the verdict is discarded, and the Execution Log names the changed files and the snapshot that was under review.
- The runtime never resets or deletes changed files. On a retry the Developer is told which files differ from its last captured turn and decides about them; the result is a new snapshot with a new review.
- Migration 039 moves open executions to the former assignee worktree. The former reviewer worktree stays on disk, unused, until someone removes it. The reviewer starts a new native session, because the old one is bound to the old directory.

Limits: files Git ignores are visible to the reviewer but not part of the snapshot, so a change that works only because of one is caught by the reviewer or by CI, no longer by a clean checkout. With persistent sessions (opt-in), background work that a finished turn left running can still write; a write during a review is detected and discards the verdict, a write during a Developer turn is captured as part of that turn.

Alternative rejected: a second worktree for the reviewer, kept equal to the snapshot. It doubled disk use, dependency installs and caches, and added a synchronization step that the comparison with the captured tree already covers.

## ADR-013 — The Developer's final response is the handoff

Date: 2026-12-12. Status: accepted (owner decision). It follows the principle that agents own engineering judgment and the runtime owns orchestration, isolation, governance, observability and delivery.

- **Assignment.** The runtime assigns the task before a turn that implements, as it already did. The `claim_task` tool is removed. A session that still calls it gets an unknown tool error and changes nothing.
- **Handoff.** When a Developer turn succeeds and changed files, the runtime captures the snapshot, submits the task and sends the Reviewer the turn's final response, in one transaction, once per turn (`core.HandOff`). The message names the snapshot commit of every repository. The second "complete handoff" turn is gone.
- **What is not a handoff.** A failed or stopped turn, a turn that changed nothing (`IssueNoChange`), and a task the Developer set to `BLOCKED` with `update_task` (`IssueHandoffIncomplete`). A retry puts a blocked task back in progress.
- **An empty response** still hands the change over and says that nobody described it. The diff is the evidence, not the text.
- **The text stays data.** It is redacted like every native output, bounded to 8 KiB in the message and 4 KiB in the task summary, and quoted to the Reviewer as content from another participant. `DISPUTE:` lines beyond the bound are kept. The run keeps the full text.

Tools that stay: `get_objective` and `read_messages` return what the runtime had to cut from a prompt, `send_message` answers the Director and the teammate during a turn, `update_task` is the only way to report a blocker, and `submit_review` records the verdict. (ADR-014 later removed the task and `update_task`.)

The Execution Report page is removed as well. The Execution tab shows its unique content: the attempt's tokens and estimated cost with how many runs reported them, the budget comparison and the persisted summary.

Stored executions, messages, reviews and traces are unchanged and stay readable; runs recorded as "complete handoff" keep that purpose.

## ADR-014 — No Task entity: the issue holds the work, the execution its lifecycle

Date: 2026-12-12. Status: accepted (owner decision). It supersedes the task parts of ADR-013.

Each objective had exactly one task, and the task repeated what the issue and the execution already own: requirements and assignment (the issue), lifecycle (the execution and its attempts). The task, its owner, status, revision and summary are removed, with `update_task`, `AssignTask`, `SetTaskVerdict` and the `tasks` table. No replacement abstraction and no subtasks are introduced.

- **Blocker.** A Developer whose final response starts with a line `BLOCKED:` reports what is missing. Nothing is handed over and the execution fails with `IssueHandoffIncomplete` and the quoted reason (at most 1 KiB). A retry continues the session as before.
- **Handoff.** `core.HandOff` sends the Reviewer the final response once per turn, under the idempotency key `handoff-<turn>`. The `handoff-` prefix is reserved: an agent's `send_message` with that key is refused, so an agent cannot open the review gate itself. The review gate is "a handoff exists" (`HasHandoff`). The execution view keeps the bounded final response as `submission`.
- **Acceptance.** `core.AcceptObjective` checks, in one transaction, that the review the Director accepts is the latest and approved, then settles the objective `DONE` and closes its sessions; it is refused while a turn runs. Accepting twice is a no-op. Recovery in `ACCEPTING` reads the objective status. Snapshot integrity is the approved review ID plus the unchanged worktree trees, as before; the task revision is no longer compared.
- **Objective stays.** The objective remains the collaboration and authorization scope: principal tokens, participants, sessions, messages, reviews, wakes and the issue conversation are keyed by it. Moving those keys to the attempt would touch every MCP call and the session pool for no behavioural gain, so it is not done here.

Migration 040 copies each task summary into the execution view as `submission`, removes `submittedRevision` from checkpoints, settles an objective whose task was accepted but which was left open, and drops the `tasks` table. Executions, messages, reviews, sessions and traces are unchanged.

## ADR-015 — One native process per turn; no automatic wakes or verdict reminder

Date: 2026-12-12. Status: accepted (owner decision). It supersedes the persistent-session parts of earlier entries.

The runtime ran three mechanisms that added processes, turns and state without a behaviour the owner relied on. They are removed; no replacement abstraction is introduced.

- **Persistent native processes.** The opt-in that kept a Claude (stream-json) or Codex (app-server) process alive between turns is removed, with the session pool, the process credential (`aes_`), the execution's retained worktree leases and the `persistentSessions` setting. Every turn starts one native process, which resumes the native session by its ID, so the conversation, its bootstrap and its knowledge paths continue exactly as before. A run takes its worktree leases and closes them when it ends; a lease still held afterwards belongs to a surviving process and is refused (`verifyIdle`). Runs recorded as `PERSISTENT` or `FALLBACK` keep those fields for display. The `desktop_settings.persistent_sessions` column is no longer read.
- **Automatic agent wakes.** Messages no longer start turns on their own, and the objective's wake budget is gone. The execution's fixed order (Developer, handoff, Reviewer) already starts every turn the workflow needs; the Director starts the rest.
- **Verdict reminder turn.** A review turn that records no verdict fails the review with `IssueReviewMissing` instead of buying a second turn to ask for one. Retry continues the reviewer's session.

The offline verification executor and other code with no production caller were removed in the same series (dead-code pass, no ADR needed).

## ADR-016 — An escalation waits for the Director without using up an attempt

Date: 2026-12-12. Status: accepted (Director decision on the [M1 extensibility hardening proposal](m1-extensibility-hardening.md), H1).

Before this change, an agent's request for a decision ended the attempt as a failure, used one of the three attempts of a worktree, and was reported as a failure. Three escalations forced a fresh start, which loses the native sessions.

- **What escalates** (`CauseEscalation`):
  - a `BLOCKED:` handoff, which reports something outside the assignee's control;
  - a reviewer who keeps a finding the assignee disputed on unchanged content.
- **What stays a failure:**
  - an unchanged resubmission without a dispute (no progress);
  - exhausted review rounds;
  - runtime and native errors;
  - limits, budgets and checkpoint failures.
- **Persisted model unchanged.** The phase stays `FAILED` and the attempt row stays `FAILED`; no migration. The cause is part of the checkpoint view, and the escalated attempts are listed in `escalatedAttempts`. A `WAITING` phase is deferred to M2 #196.
- **Retry limit.** The retry limit counts the attempts of the current worktrees minus the escalated ones and, since [ADR-019](#adr-019--interrupted-work-continues-only-the-agents-own-failures-use-up-attempts), minus the interrupted ones.
- **Resuming.**
  - **Authorization.** Resuming an escalation needs the Director's decision: a comment addressed to an agent, waiting for delivery. Without one, `Start` returns `IssueEscalationNeedsDecision` and nothing runs. Nothing resumes an escalation automatically. A fresh start is the Director's other choice and needs no comment.
  - **What a resume keeps.** It continues the same worktree and native sessions. It keeps the review rounds already used, so it gets no new round budget, and it keeps the cumulative spend and the history. It drops the stale rejection, as every retry does, because the Director's decision is new input.
- **Reporting.** The cause and `escalatedAttempts` are on the issue view. The run span carries `cause=ESCALATION`. The Execution panel reads "Waiting for your decision" instead of "Execution failed".

Tests: `tests/execution/escalation_test.go` covers:

- an escalation loop past the attempt limit, with a restart;
- mixed failures and escalations;
- which outcomes escalate;
- a fresh start after an escalation.

`TestEscalationResumeKeepsItsRoundsAndDropsTheStaleRejection` covers the resume after a dispute.

## ADR-017 — Issue status is the Director's; Done is reachable from any status by override

Date: 2026-12-12. Status: accepted (Director request on PR #168).

The issue status is the Director's board status. Execution, review and delivery keep their own recorded results and no longer gate the move to Done.

- **Override.** The Director moves an issue to Done from any status (`CompleteManually`), whatever its execution reached: never run, failed, stopped, interrupted, a result in review, or accepted with a delivery that is blocked or whose pull request was closed. The reason is optional, at most 2000 bytes.
- **Nothing races a turn.** The override is refused while a turn or an acceptance runs (`IssueCompletionNotAllowed`). The desktop confirms, stops the execution, waits until it has stopped, then moves the issue. An acceptance in progress cannot be stopped; the dialog waits for it.
- **Results stay as recorded.** The override writes only the issue and its activity history. Nothing is marked accepted, completed or merged; nothing is committed, pushed or delivered. Unfinished review or delivery is shown as a warning, never as a refusal.
- **Done stays Done.** An execution checkpoint no longer moves a Done issue; before, it was refused as stale. A result in review can still be accepted after the override, or withdrawn with Stop so that the issue can be reopened. A delivery that completes later records its own completion and leaves the issue alone. Reopening (Done to Todo) keeps its existing rule.
- **History.** Every status change records the previous and the new status, the actor (`Director` or `Runtime`) and the time; an override also records its reason. The issue view carries it as `history`. Rows written before actors were recorded named the Director for every change. They are read as the runtime's when the change could only be the runtime's: into or out of In Review, or to Done without an override.
- **Automated workflow unchanged.** Start, review, acceptance and delivery move the issue as before.

Tests:

- `internal/store/sqlite/issues_test.go`: the AEP-28 case of an incomplete delivery, a result in review, refusals, and older history rows;
- `tests/execution/manual_completion_test.go`: stop first, accept or withdraw after the override, a reopened accepted issue, and an optional reason;
- `app/frontend/tests/done-override.test.mjs`: the warnings, the stop decision and the history lines.

## ADR-018 — One Go application, organised by owning module

Date: 2026-12-13. Status: implemented on PR #207. The Owner approved decisions D1 to D7 of the [consolidation audit](evidence/architecture-consolidation-audit-2026-12-12.md) on 2026-12-13. The same day the Owner's *Product & Architecture Simplification* brief replaced the typed-tables-only rule: single `settings`, `knowledge`, `conversations` and `messages`, `usage`, roles with a JSON skill exclusion, and two to four delivery tables. See the [simplification audit](evidence/simplification-audit.md) for what was kept and what awaits a decision.

**Modules.** Code under `app/internal/service` is grouped by the module that owns it: `project`, `team`, `knowledge`, `work`, `collaboration`, `execution`, `delivery`, `observability` and `configuration`. A domain may hold more than one module (`execution/workflow`, `execution/runtime`, `collaboration/chat`, `observability/tracer`, `team/doctor`).

- `execution/workflow` owns the lifecycle of an issue: attempts, state transitions, retry and fresh start, coordination of review and acceptance, delivery activation and recovery.
- `execution/runtime` owns one native turn: environment, context and launch preparation, participants, sessions, turns and turn credentials.
- `work` owns the board. The workflow only guards an edit against a running turn.
- `observability` reads a narrow state of an issue and never the workflow.
- `app/tools/dependencies.go` enforces the direction of imports in the normal test suite.

**Where a type lives.** Owner convention, 2026-12-13.

- `<module>/api` holds what modules and interfaces exchange: requests, responses, views and function contracts. It may use `model`, `api` and native harness types. The Go package name is the module name, because Wails derives the TypeScript namespace from it.
- `<module>/model` holds only what the database stores. It imports no `api` package and no service.
- Everything else is declared, preferably unexported, in the package that uses it; structs shared by several files sit in `types.go`.
- A service imports another domain only through its `api` and `model` packages. Behaviour that crosses a domain is passed in by `cmd`: the knowledge loader into `runtime` and `chat`, and the usage ledger into `runtime`, which still runs inside the turn's transaction. The two exceptions are `observability/tracing` (instrumentation) and `observability/budget` (pure policy).
- Inside the Execution domain, `workflow` may call `runtime` and `runtime/environment` directly.

The execution checkpoint document stays private to `workflow`, although it is persisted: it embeds `api` types, so `model` cannot hold it without depending on `api`. The store sees it as bytes.

**Query sets.** Owner decision, 2026-12-13, replacing the earlier "persistence technology unchanged" for this PR. Table rows are structs in `<module>/model/record.go` with query sets generated by `valencesec/go-queryset` (`go generate`, the generator pinned as a `go.mod` tool). Reads, inserts, updates and deletes the query set expresses clearly use it, and upserts use GORM's conflict clause. Joins, CTEs, aggregates, guarded inserts and updates that compute a value from other rows stay SQL; a JSON column or a polymorphic reference is not a reason for SQL. The conventions are in [the system baseline](../architecture/system-baseline.md#persistence-conventions); all nine persisting modules follow them. GORM runs on the store's own `modernc` connection and transaction (`store/sqlite/orm.go`) through `gorm.io/driver/sqlite`; that package also links `mattn/go-sqlite3`, which is never opened. A struct passed to `One` must be zero, because GORM adds its primary key to the condition. Migrations stay the source of truth: there is no `AutoMigrate`, and a test regenerates nothing by hand.

**Models.** Owner decision, 2026-12-13, recorded in [the PR #207 baseline](owner-baseline-pr207.md). `<module>/model` holds the persisted tables and persisted state types, each named by its entity with no `Row`, `Record` or `Entity` suffix, and the query sets are generated from them directly. Types that differ from a table in semantics or representation live in `<module>/api` (projections, requests, responses) or, when only the service and the store share them, next to the store interface (`store.MessageInsert`, `store.TurnStart`, `store.Change`). Mirror structs and the mappers that copied between them were removed: `ExecutionEvent` is the table model, `UsageRecord` is `Usage`, and the DuckDB-only `Usage` is `SpanUsage`. The duckdb compatibility aliases are gone. The mappers that remain decode JSON columns, parse stored RFC3339 text into `time.Time`, or resolve foreign keys to public IDs (`mailOf`, `reviewOf`, `participantDetail`, the board issue and the delivery group). Handwritten code carries no explanatory comments; generator annotations, build and `go:generate` directives, `nolint` and the SQL migration column comments (DB-23) stay.

**Target models (Owner decision, 2026-12-13).** Recorded in [the PR #207 Owner Decision Baseline](owner-baseline-pr207.md); it supersedes the per-module `<module>/model` layout and `record.go` above, the integer-key-plus-`uid` rule (DB-15), D3's message types, D4's generation and D7. The persisted models are one central package, `app/internal/models`, with one file per module, `enums.go` for shared enums and generated query sets beside them. Every table has a single `int64` sequence and no public `uid`; an issue has many executions and `ExecutionID` replaces the generation; SQLite `usage` is the source of truth for budget enforcement and DuckDB is a simplified analytical projection. The models are approved and frozen; nothing uses them yet, and migrations, services, frontend and DuckDB are implemented from the baseline.

**One SQLite package (D6).** Saving an execution writes the execution, its attempt, the delivery activation, the issue conversation, the issue status and its history in one transaction. Separate packages would need a shared transaction abstraction, and events cannot replace the transaction. Ownership is by file.

**Schema (migrations 043 to 056).** `master` has 37 business tables; this has 22. The count is a result, not a goal. A type discriminator, a polymorphic reference (`conversations.ref_source`/`ref_id`, guarded by triggers), a bounded JSON column or a key-value row is used where it removes a table without hiding a query the application needs; SQL migrations stay authoritative and there is no `AutoMigrate`. See [sqlite-architecture](sqlite-architecture.md) for the inventory.

| ID | Decision | State |
|---|---|---|
| D1 | Delivery | **Superseded** by the brief of 2026-12-13: `deliveries`, `delivery_repositories` (the operation ledger is a JSON column of the row, written in the transaction that changes it) and `delivery_events`. The single table with a `GROUP`/`REPOSITORY` discriminator stays rejected. **Simplified** by the Owner on 2026-12-13 (migration 056): delivery ends at the draft pull request. The application no longer gates on a package, a version or a registry, polls CI or approvals, or merges; GitHub owns review, checks and merge. Kept: local commits, authorized push, draft pull request, status and history, retry without rerunning agents, authorization, idempotency and crash recovery. Repositories are independent, with no dependency order. |
| D2 | Turn credentials are held in memory | Implemented |
| D3 | Chat, handoffs, reviews and usage | **Superseded** by the brief of 2026-12-13: one `conversations` table (`ref_source` `ISSUE`, `AGENT` or `HARNESS`) and one `messages` table (`type` `MAIL`, `HANDOFF`, `REVIEW`, `DIRECTOR`, `AGENT`, `SYSTEM`; a review's verdict is on its message, per-recipient delivery state is a JSON list), and one `usage` table for turns and chat replies. DuckDB keeps request-level telemetry; budget enforcement reads SQLite. |
| D4 | The `objectives` table is gone. An objective is a generation of an execution: `executions.generation` is the current one and `accepted_at` closes it. | **Superseded** by the target models (an issue has many executions, no generation). Was implemented. Acceptance is still two writes: the generation is settled, then the `ACCEPTED` checkpoint is saved, and recovery completes an interrupted acceptance. Earlier generations live in the checkpoint history, a document snapshot. |
| D5 | The one-time browser import is retired | Implemented. Browser state that was never imported is no longer read. |
| D6 | One store package | Implemented |
| D7 | DuckDB duplicates are unchanged | **Superseded**: DuckDB is simplified in the Owner Decision Baseline |

"Objective" stays the agent-facing name of a generation: the MCP tools, their fields and existing identifiers are unchanged.

**Owner decisions on the audit's decision list, 2026-12-13.** (1) *Keep go-queryset and GORM.* The goal is maintainability and type safety, not fewer lines: generated lines are not hand-written complexity. Query sets serve CRUD that suits them, raw SQL serves joins, CTEs and computed updates, and neither is forced. (2) *Simplify delivery* (D1, migration 056). (3) *Keep `issue_comments` independent*: no extra coupling between Work and Collaboration. After this PR the M1 architecture and feature scope are frozen; only defects that affect acceptance or have clear value are fixed.

**Keys (DB-15), 2026-12-13.** Each entity was judged on its own. Agents, issues, executions, deliveries, projects and repositories have an integer key and a public `uid`; migration 050 gave the last two theirs and kept the old text key as the uid, so no public identifier and no JSON document that names one changed. Business keys (`roles.name`, `settings.key`, `knowledge(type, name)`), the external identifier `repositories.canonical_id`, and the identifiers the runtime hands to native processes and MCP calls (participants, sessions, turns, reviews, messages) stay text.

**Enums (DB-20), 2026-12-13.** The harness is `CLAUDE` or `CODEX` in the database, the API, the logic and the frontend; only the UI writes Claude or Codex (`agent.Kind.Label()`, `agentLabel`). Connection states, adapter phases, failure kinds and actions cross the Wails boundary as UPPER_SNAKE_CASE, and the frontend turns them into labels at its edge. Kept as the harness's or the protocol's own vocabulary: model and effort identifiers, execution event and ACP tool kinds, the checkpoint's display journal. `issue_activities.actor` is a display label recorded with the event.

**Roles.** Names that differ only in case are one role. Migration 048 merges them without losing an agent, a configuration, a skill exclusion or an instruction, and a unique index ignoring case keeps it so. **Worktrees.** `.worktrees/` is hidden through the checkout's local `info/exclude`; no tracked file of the user's repository is edited.

**Upgrade safety.** The pending migrations run in one transaction, after an integrity and foreign key check and a verified backup. A failed or interrupted upgrade leaves the database at its old version. Migrations are forward-only and checksummed: once 043 to 056 are merged they are not edited, and a defect is fixed by a later migration.

**History from before executions** (Owner decision, 2026-12-13). Turns, messages, reviews and usage recorded before the database had executions have no owner in the schema. They are removed by migration 047 and kept in the pre-upgrade backup, and an upgrade report counts them with their token and cost totals. Only what can be identified exactly is removed: no execution names the generation, it predates migration 008, and no message of it belongs to an issue or an attempt. No legacy table and no optional execution link was added. Every other orphan stops the upgrade. See [sqlite-architecture](sqlite-architecture.md).

**Rollback.** A build from `master` refuses the upgraded database as newer than itself. Going back means restoring the backup taken before the upgrade, and losing what was recorded after it.

## ADR-019 — Interrupted work continues; only the agents' own failures use up attempts

Date: 2026-12-23. Status: implemented on the core stabilization branch, by Owner direction of 2026-12-23 (Execution Continuity). It amends ADR-008, ADR-012 and ADR-016.

Issue executions ended for reasons that had nothing to do with the work: the Owner pressed Stop, the application closed, a provider ran out of quota or was overloaded. Each of them was recorded as one of the three attempts of a worktree, so the third one refused a retry and offered a fresh start, which leaves the partial work and the native sessions behind.

- **Causes.** An attempt records why it ended. `PROVIDER_LIMIT` is a usage or rate limit of the provider and `PROVIDER_ERROR` an outage on its side (HTTP 5xx, overloaded, connection lost), next to the existing `OWNER_STOP`, `APPLICATION_SHUTDOWN`, `TURN_LIMIT`, `BUDGET`, `CHECKPOINT_FAILURE` and `ESCALATION`. The provider's text decides, through a short list of markers; a text that matches none is an ordinary failure, because a wrong "transient" would let a broken run retry forever.
- **Retry limit.** Three attempts of the current worktrees that the agents failed themselves. An attempt is not counted when the Owner stopped it, the application ended, the provider refused or was unavailable, or no agent turn ever started (a failed preflight). Those attempts are listed in `uncounted_attempt_numbers` of the execution metadata; escalations stay in `escalated_attempt_numbers` with the rules of ADR-016. Turn limits, budgets, exhausted review rounds, unchanged results and native errors still count.
- **An edited objective continues the work.** A retry used to refuse an issue whose title or description had changed since the execution began. It now takes the edited text as the objective of the same worktrees and sessions. Each agent whose session holds the earlier text is given the new one once, marked as a replacement; it is repeated until a turn of that agent succeeds. A submission made against the earlier text returns to the assignee before a review; an open request for changes stays open. The repositories, the workspace and commit policy and the base branch are still fixed by the worktrees and refuse a retry.
- **An open request for changes survives an interruption.** A restart or a Stop used to clear the review verdict, so the next turn was told to implement the issue and not to answer the findings, and the snapshot of the last review was only held in memory, so the next review could not say what had changed since. Only an approval is dropped now: it covers the content and the moment it was given for. The last reviewed commits are part of the execution metadata (`last_reviewed`).
- **A session is given up only for a reason.** Any difference in the harness's path or version string used to replace the native session, so every update of Claude Code or Codex, which they install by themselves, started the work again from an empty context. A session now goes on when the release is the same or a later one of the same major version. The worktree and the launch fingerprint (isolation, exclusions, profile) must still match exactly. Each turn records the release that ran it (`binary_version` in the turn's launch).
- **A lost session does not end the work.** When the harness says that it no longer holds the session, it refused before any model request. The runtime closes that session, says so in the Execution Log and runs the turn once more in a new session, which gets the objective and the checkpoint. A second refusal is an ordinary failure.
- **Continue gives the work to the agents the issue has now.** A retry keeps its agents and refuses three failed attempts, and the only other choice was a fresh start in new worktrees, which left the change behind. `Continue` (`StartRequest.continue`) starts a new execution in the worktrees of the stopped one, with a new count of attempts and review rounds. The old execution is cancelled and keeps its turns, evidence and spend; `continued_from` links the two. A participant belongs to one execution, which is why this is a new execution and not another attempt.
  - **What moves over:** the worktrees with everything in them, the snapshots, the last reviewed commits, an open request for changes, and a change that was handed over and not reviewed, which goes straight to the review. An edited title or description applies as it does on a retry. Repositories can be added to the scope and get a worktree.
  - **What is refused:** other policies or another base branch, a bound repository that left the scope, a worktree whose Git binding changed or that a process still holds, a reviewer who implemented part of the work, and an escalation that neither a decision nor another agent answers.
  - **Sessions.** An agent that stays goes on in its native session under the rules above, with the bootstrap that session holds; it is told once who its teammate is now. Its usage is counted against the totals of the same native session, in whichever execution they were recorded. An agent on another harness, or a new agent, gets a new session.
- **A checkpoint instead of a transcript.** A new session on a duty that another session already worked on gets a bounded checkpoint made from the runtime's records: why the session changed, the state of the work, the changed files against the base (at most 40), the last report of the earlier session (2 KiB, marked as unverified), the observed checks of ADR-020, the open findings, and the last five messages the Director sent to the earlier session. It never contains the earlier conversation. Unread Director messages follow the work to the agent who holds the duty.
- **Nothing resumes on its own.** A provider limit ends the run and waits. The Owner starts every continuation; the runtime neither retries after a reset nor switches the provider.

Limits: a session that Claude Code or Codex replaces with a summary of its own (compaction) is outside this decision. The checkpoint names what the runtime recorded; reasoning that only the earlier session held is lost with it.

Alternatives rejected: replacing the participants of a running execution (their turns, credentials, sessions and usage are keyed by participant and must stay readable), copying the change into a new worktree (it loses ignored files, installed dependencies and the Git binding), and passing the earlier transcript on (unbounded, provider-specific, and unverified).

Tests: `tests/execution/interruption_test.go`, `tests/execution/objective_change_test.go`, `tests/execution/review_findings_test.go`, `tests/execution/session_continuity_test.go`, `tests/execution/start_continue_test.go`, `internal/external/agent/agent_test.go`, `internal/external/agent/session_test.go`.

## ADR-020 — The runtime's evidence of a check stands beside every claim about it

Date: 2026-12-23. Status: implemented on the core stabilization branch, by Owner direction of 2026-12-23 (Review Integrity).

The runtime recorded every command and its result, and used it for the Evidence tab only. The reviewer's prompt carried the assignee's handoff, so a report of "tests pass" reached the reviewer without the failed run that the runtime had seen.

- **What is evidence.** The last run of every test, build, vet, lint and type-check command in the execution, read from the stored observations of both agents: command, result, exit code, who ran it, and whether files changed afterwards. A text an agent wrote is never a source.
- **States.** `PASSED`, `FAILED`, `STALE` (files changed after the last run), `MISSING` (no test run was observed) and `UNKNOWN` (a run whose own exit code was not observed: behind a pipe, before `;` or `||`, or in the background, unless its output shows a failure). A failed run decides until the same command, or a later broad run of the same runner in the same folder, passes. A command recovered from the Codex session record has no place among the turn's edits, so it counts as stale when that turn edited files.
- **Who gets it.** Every review turn, new session or not, receives the record with the state in words, the checks the handoff names in code spans that the runtime did not observe, and a note when the harness's record is incomplete. The Owner sees the same state before accepting, and the execution summary states it.
- **What it does not do.** It does not reject a change or skip a review. The reviewer still runs what it needs and the Owner still decides.
- **Findings are complete.** A revision quotes the whole findings and verification of the review; it used to cut both at 1200 bytes.

Limits: files changed by a script the runtime cannot recognise are not seen as a change after a test, and a claim outside a code span is not compared. Both are cases where the evidence says less, never that something passed.

Alternatives rejected: parsing the handoff for pass or fail statements (text is not evidence), and rejecting a handoff whose last test failed (a failure may predate the work or be the subject of the issue).

Tests: `workflow/verification_test.go`, `tests/execution/review_evidence_test.go`, `tests/execution/review_findings_test.go`.

## ADR-021 — A Lead agent may start, stop and read executions from the CLI

Date: 2026-12-25. Status: implemented on `mission/m1-alpha4-overnight`; Lead decision under the Owner's overnight mission authorization of 2026-12-25 ("start executions through Antra"), **pending Owner ratification**. It narrows ADR-019's "the Owner starts every continuation" to "the Owner or an active Lead agent".

Without it a Lead agent could create and assign issues but every Start and Stop waited for the Owner's click, so delegation stopped whenever the Owner was away and the Lead could not halt a run it saw misbehave (dogfooding DG-01, DG-12).

- **Who.** `antra issue start` and `antra issue stop` serve only an agent whose role is Lead and whose status is active, for an issue of its grant project. The check runs at the CLI server before the workflow is called; everyone else gets `forbidden` and nothing happens. `antra issue execution` is read-only and open to every agent of the grant project. `antra issue conversation` (handoffs, reviews with findings, the runtime's attempt summaries) is read-only and Lead-only: agents inside an execution already read their own messages through MCP.
- **What it is not.** Acceptance, delivery, manual completion and Director messages stay desktop-only. The budget, attempt and review caps of the workflow apply unchanged, because the CLI calls the same `workflow.Service.Start` and `Stop` as the desktop.
- **Attempts stay bounded for a Lead.** Every new execution, fresh or continued, opens a new attempt window. A Lead may not start fresh (it discards the change) and may continue only work that still has attempts left; stops and interruptions do not use attempts (ADR-019), so a Lead can continue those. Work that used its attempts goes back to the Director. With a WARN budget this is what keeps a misbehaving Lead from retrying without bound.
- **Attribution.** The request runs as the runtime actor and the server records an agent comment, "Started by lead <name> through the antra CLI (execution N)", keyed by the request key so a replay records it once.
- **Idempotency.** A start carries a lower-case UUID key; the workflow replays a repeated key without a second launch.

Limits: a Lead's own chat runs as a child of the application, so a Lead cannot restart Antra and continue; restart and upgrade stay Owner or external-supervisor actions.

Tests: `internal/handler/cli/execution_test.go`, `internal/handler/cli/conversation_test.go`, `tests/cli/execution_cli_test.go` (real store, workflow and AgentMock: Developer refused, replayed key launches once, Stop reaches the running turn, Continue reuses the worktree, the Lead reads both attempts' runtime summaries and a Developer may not).

## ADR-022 — Project documents hold plans; an approved revision lets Antra run its issues

Date: 2026-12-25. Status: implemented on `feat/project-documents`, for PR #220 (`hardening/m1-alpha3`); Owner mission "Project-level Planning, Documents & Lead Orchestration", **pending Owner acceptance**. Orchestration, issue membership and acceptance are superseded by ADR-027.

A Lead used to plan in chat text that nobody could approve, find again or tie to issues. The Owner had to start every issue of a multi-issue change by hand.

- **Storage.** Migration 060 adds `documents`, `document_revisions` and `document_links`. A document belongs to one project and has a type (Plan, Design, Decision, Specification, Guideline, Retrospective or General) and a project-scoped key such as `AEP-PLAN-1`. It also has a UUID. Each revision has a UUID, a number and the base it was edited from. It stores the Markdown with its SHA-256, the author and whether the author was an agent or the Owner. Triggers keep revision content immutable, make an approval permanent once given, and refuse deletes. Documents are not stored in the repository or in `.antra/`, so every repository of a project sees the same documents. `knowledge` is not reused because it is global engineering DNA, with no project and no revisions.
- **Revisions, not overwrites.** An edit names its base. A base that is no longer the latest is a conflict, so nothing is silently overwritten. Saving content identical to the latest revision stores nothing. Only the latest revision can be approved, and only by the Owner, through the desktop binding. Agents cannot approve.
- **Sync readiness.** There is no remote project sync to integrate with, so none is built. Stable UUIDs, base revisions, content hashes and author attribution are what a later sync needs. The sync status is `LOCAL`. Paths, sessions and credentials are not part of a document.
- **Templates.** There are built-in templates per type; the Plan template is the one the mission gave. A file `<data dir>/document-templates/<type>.md` replaces a built-in template, and any other `*.md` file there is an extra General template. Adding templates needs no migration. Templates are only a starting point: no section is required and the Markdown is never parsed.
- **Agents.** `antra documents list|search|get|history|create|update|templates` work for every agent of the grant project. Search scans titles and content in SQLite: there is no vector database and no MCP. `link` and `pause` are for the Lead, and so are `antra issue create --plan <key> --depends-on <issue>`. Documents are not injected into prompts. A Lead's first prompt says to search them, plan before coding and wait for approval.
- **Orchestration.** Approving a revision sets the plan to RUNNING, unless the Owner stopped it. One worker per process starts each TODO issue of a RUNNING plan when four conditions hold: the issue has an assignee and a different reviewer, it has no execution yet, every dependency is DONE, and the start goes through `workflow.Service.Start`. The start uses a UUID v5 idempotency key derived from the plan and the issue, so recovery never launches twice. A dependency counts as satisfied only when DONE, which requires the Owner's acceptance. Issue changes reach the worker through the workflow's notification. A reconcile pass on launch picks up anything missed. The worker never calls a model itself: nothing runs for an idle Lead.
- **Owner control.** Pause stops new starts, and running work finishes. Stop also stops the plan's running executions with the workflow's own Stop: worktrees and sessions are kept, and nothing resumes until the Owner resumes the plan. A Lead may pause; only the Owner resumes or stops. Chat with the Lead is not tied to orchestration, so the composer stays available.
- **Material changes.** A change within the approved scope needs no new revision. A change of scope, architecture or acceptance criteria is a new revision. While it awaits approval, Antra refuses new issues for the plan; existing issues go on, and the Lead can pause them. Each issue keeps the revision it was created from.
- **UI.** Documents is a page of its own under Context, next to Knowledge (the Owner moved it out of Knowledge on 2026-12-25). A direct conversation shows a card for every revision written or shown in it. The orchestration controls are only on the card in the plan's home; elsewhere the card links there (ADR-024, amended). A card reads the stored revision and keeps no copy. Approving a plan from its card sends the Lead a kickoff message in that conversation, an Owner-triggered turn. The Documents view asks first ("Ask the Lead to start").
- **Document workspace.** The page puts the document first. On the left is a compact navigator, which can be searched, resized and collapsed. The reader shows Document, Activity and History tabs. Properties stay closed until asked for. The header shows the title once: the reader drops a leading `# <title>` that repeats it. Markdown keeps its heading levels. Activity shows the plan's issues with their status and dependencies. It also shows a progress bar that `progressOf` derives from those statuses; nothing stores progress. Conversations show their title, agent name and avatar, with the originating one marked. A title comes from the conversation metadata, or else from its first Owner message. A document change marks the list stale even while another page is open. A document opened while it is missing from an unfiltered list makes the list read again, once.
- **Issue references.** The `IssuePlans` binding returns, for each project issue, the plan it came from and the revision it was created on. It reads the existing `document_links`. A Working Board card shows the plan's key. Issue Details shows `KEY · rN`. Both open the plan in Documents.

Limits:
- Executions read the plan reference in the issue description, because they reach Antra through MCP and not the CLI.
- An issue's dependencies are kept only for plan issues.
- The worker starts issues only in their plan's project.

Tests:
- `internal/store/sqlite/documents_test.go`
- `internal/service/document/*_test.go`
- `internal/handler/cli/document_test.go`
- `internal/handler/desktop/documents_test.go`
- `tests/cli/plan_cli_test.go`: real store, workflow, AgentMock and CLI. Covers approval gating, parallel starts, dependency order, restart without a second launch, and Stop.
- `frontend/tests/plan-card.test.mjs`
- `frontend/tests/documents-view.test.mjs`
- `frontend/tests/issue-plans.test.mjs`

## ADR-023 — A Lead may start a plan issue after its dependencies pass review; one call reads a plan's state

Date: 2026-12-26. Status: implemented on `proto/lead-orchestration` for plan AEP-PLAN-2 section A; **pending Owner approval of AEP-PLAN-2 and ratification**. Superseded in part by ADR-027: a reviewed and integrated dependency now releases its dependents without `--after-review`. It narrows ADR-022's "a dependency counts only when done" for explicit Lead starts.

Without it a plan stalls after its first wave whenever the Owner is away: a dependency is satisfied only when DONE, and DONE needs the Director's acceptance. And a Lead picking a plan up after a turn boundary needed one read of the plan, one of the issue list and one per issue execution.

- **`antra issue start <issue> --after-review`.** Active Lead only, through the same checks as `issue start` (ADR-021). The plan must be approved and not paused or stopped. Every dependency that is not DONE must have a current execution that is not running, in phase IN_REVIEW, with an APPROVED verdict: the state in which the Director can accept it. Anything else is a conflict naming the dependencies that block. The attribution comment says which dependencies the start relied on and that they are not yet accepted.
- **What does not change.** The orchestration worker still starts only issues whose dependencies are DONE. DONE, acceptance and delivery stay the Director's. Budget, attempt and review caps apply unchanged.
- **The Lead's duty.** Dependency order exists so later work builds on reviewed earlier work. Issue worktrees start from the base branch, so the Lead integrates the reviewed change into that branch before starting the dependent issue. If the Director later rejects the dependency, the dependent work may need rework; that is the trade-off of not waiting.
- **`antra documents status <plan>`.** Read-only, every agent of the grant project. One response: approval and orchestration, then per issue its status, assignee and reviewer, unmet dependencies, current execution phase, attempt, review round and verdict, whether it is reviewed, and a derived next step naming whose action it is. Nothing new is stored; `--json` returns the structure.

Alternatives rejected: counting an approved review as done for the worker (it would start dependents before anyone integrated the change, so they would build on a base without it); letting the Lead accept (acceptance is the Director's, ADR-002).

Tests: `internal/service/document/service_test.go` (`TestAStartAfterReviewPassesOnlyDependenciesWhoseReviewApprovedThem`), `internal/handler/cli/execution_test.go` (`TestALeadStartsAfterReviewOnlyWhenEveryUnfinishedDependencyPassedReview`), `internal/handler/cli/plan_status_test.go`.

## ADR-024 — Plan events reach the Lead; the Owner may let Antra give the Lead bounded follow-up turns

Date: 2026-12-26. Status: implemented on `proto/lead-orchestration` for plan AEP-PLAN-2 section C; **pending Owner approval of AEP-PLAN-2 and ratification**. Since ADR-027 the notes, the switch and the conversation belong to the objective, and the switch is on for a new one. It adds a Lead-only, plan-scoped, Owner-enabled exception to ADR-015's "no automatic wakes".

A Lead coordinated a plan only while one chat turn lasted. When an issue was reviewed, accepted, failed or was stopped by an application restart, nothing told the Lead; the Owner had to notice and prompt it. Dogfooding showed it: AEP-39 was started by the worker, stopped by a restart, and sat unnoticed with its plan still "running" (AEP-DESIGN-1, R-4).

- **Notes.** When a plan issue reaches a state its Lead must act on, Antra writes one system note in the plan's home conversation: reviewed and waiting for the Director, accepted, failed, stopped or interrupted for a reason other than a person's Stop (shutdown, turn limit, budget, provider limit or error, escalation), and once when every issue is done. Each note says the one next step and names `antra documents status`. A note has a key (plan, issue, execution, event); the check and the write are one transaction, so duplicated notifications and restarts write it once. Notes are written for running and paused plans, with follow-ups on or off.
- **Follow-up turns.** Off by default per plan; the Owner turns them on from the orchestration card (migration 061, `documents.follow_ups`). When on, the plan runs and notes wait that the Lead was not given, the desktop gives the Lead one turn with those notes through the same path as an Owner message (same knowledge, model and launch settings). A turn already running in that conversation receives them as a mid-turn message. The prompt is stored as Antra's automatic follow-up, never as the Owner's, and records the notes it carried.
- **Bounds.** At most 12 automatic turns per plan in a rolling day, counted from the stored prompts and shown on the card. None while the plan is paused or stopped. One in flight per plan; events that arrive meanwhile are carried by the next one. A follow-up that ends on a provider usage or rate limit sets the plan's follow-ups to HELD until the Owner turns them on again; a follow-up whose turn ended in an error (a limit, a stop) does not consume its notes, so they are given again with the next turn. A follow-up goes to the plan's home by conversation id, whatever the Owner has on screen; one that the running turn cannot take is tried again a minute later, and one over the chat cap goes when a turn ends (ADR-026). Chat Stop stops a follow-up turn like any other.
- **Follow-ups off.** Notes the Lead was not given go with the Owner's next message in that conversation, so the Lead still learns them on the next turn without a turn of its own.
- **Turn limit and mission are separate.** A mission is carried by the plan document, `antra documents status` and these notes, not by one long chat turn. `AE_CHAT_TIMEOUT` keeps the value the Owner chose; it bounds one inference turn only.

Why this is not ADR-015's removed wake: it is for the Lead of an approved plan only, the Owner turns it on per plan, it is capped and visible, every turn is an ordinary chat turn the Owner can read and stop, and the issue workflow's own caps (attempts, review rounds, budget) are unchanged.

**Amended 2026-12-27 (AEP-12): a plan has one home conversation.** Two plans written in one conversation used to share its notes, its follow-ups and its cap, and the frontend took the latest plan shown in a conversation as the plan it was about.

- The home is `documents.conversation_id`. Notes, follow-up turns, the orchestration card and the daily cap belong to the plan, in whichever conversation a prompt or note was stored; a conversation that only shows a plan gets none of them.
- A plan created in a conversation that is already another plan's home gets a new conversation with the same Lead. Plans that shared a home before this change keep it until the Owner moves one.
- Only the Owner, in the desktop, moves a home or gives one to a plan without it. The target is a direct conversation in the plan's project with an active Lead, not archived and not another plan's home, or a new one. Both conversations get a note; no history is copied and no note is given twice.
- The home of an unfinished plan cannot be archived or deleted.

Limits: the turn is launched by the desktop, so no follow-up runs while Antra is closed; notes written meanwhile are given on the next launch. The provider-limit detection reads the error text.

Tests: `internal/service/document/followup_test.go`, `internal/store/sqlite/documents_test.go` (`TestAPlanEventNoteIsWrittenOnceAndFollowUpsAreThePlansOwn`), `frontend/tests/follow-ups.test.mjs`, `frontend/tests/orchestration-card.test.mjs`.

## ADR-025 — A Lead agent may send labelled messages into a running or reviewed execution

Date: 2026-12-26. Status: implemented on `hardening/m1-alpha3`; Lead decision, **pending Owner ratification** like ADR-021 (dogfooding DG-10).

Only the Director's comments reached an execution's agents; a Lead's comment was recorded and never delivered, so a Lead could not unblock an agent or ask for a change without the Owner.

- **Command.** `antra issue message <id|key> --body <text> [--to <username>] [--key <uuid>]`, active Lead agents only (the `leadControl` check of ADR-021, before the workflow is called). `--to` names the execution's assignee or reviewer; the assignee when empty. `antra issue comment` is unchanged and stays record-only for every agent.
- **Storage.** The message is stored with SenderType AGENT, Sender = the Lead's username and metadata `lead: true`, never as "human". `collaboration.Service.PostLeadMessage` and `PostHumanMessage` share one store path.
- **Delivery.** One predicate, `deliverable`, replaces the places that accepted only SenderTypeHuman (undelivered messages, unread notes, the checkpoint's delivered messages). Delivery is the Director comment's: queued while a turn runs and given at the next turn; on IN_REVIEW exactly one revision turn starts. A repeated key replays the stored receipt; the same key with another body is a conflict.
- **Label.** The prompt shows "Message from the Lead (<username>), not the Director:" before the body and says a Lead message carries no acceptance, delivery choice or objective change. Agents reply with `send_message` as today.
- **Caps.** Only a Director comment sets `restartRounds`. A Lead message never resets the review-round or attempt counts, so a Lead and an agent cannot loop past them. Budget enforcement and the HARD turn-boundary check apply unchanged.
- **Refused with nothing stored.** A non-Lead caller, an execution that is not prepared, accepting, accepted or cancelled, an unknown recipient and a malformed key.

Limits: a Lead message does not reach an execution that has no worktrees yet (it is refused, not queued as a Director comment is).

Tests: `internal/handler/cli/message_test.go`, `internal/service/execution/workflow/messages_test.go`, `tests/execution/lead_message_test.go`.

## ADR-026 — One chat turn per conversation, with a global cap

Date: 2026-12-26. Status: implemented on `hardening/m1-alpha3`; plan AEP-PLAN-2 revision 2 (approved by the Owner 2026-12-26), finding R-1 of AEP-DESIGN-1 and E-9 of the overnight evidence.

One running turn per harness meant the Owner could not talk to another agent, or stop one conversation, while a Lead turn or a Lead follow-up ran on the same harness.

- **Registry.** The chat service keys running turns by the conversation's approval scope (`approvalScope(key)`), registered once the conversation is resolved and before the message is stored. A conversation runs one turn; the Harness console keeps its harness key.
- **Cap.** `AE_CHAT_CONCURRENCY` (default 3, bounded 1 to 8) caps the turns running at once. A turn over the cap is refused with "N chats are running; send this when one ends" and stores nothing.
- **Stop.** `StopChat(key)` stops only that conversation; `StopPrompt(harness)` stays for the console; `Close` still cancels every turn.
- **Events.** `native-chat` carries `key` (agent, project, conversation) besides `name`. Permission and decision scopes already named the conversation.
- **Desktop.** Live output is kept per conversation key (`chats`); `consoles[harness]` stays for the Harness console page. The busy-harness wait of the interim becomes a wait for the cap (`whenCapacity`, read from `ChatCapacity`), with the same `waiting` mark: "N chats are running; sent when one ends". The status bar, Daily and the sidebar count across conversations. Follow-ups use the same wait.

Limits: the cap is global, not per harness or per agent; two turns of one harness share the provider's own rate limits.

Tests: `internal/service/collaboration/chat/service_test.go`, `config/config_test.go`, `frontend/tests/chat-live-conversations.test.mjs`, `chat-steering`, `follow-ups`.

## ADR-027 — An objective owns the initiative; a plan is one of its documents

Date: 2026-12-27. Status: implemented on `hardening/m1-alpha3` for PR #220; Owner mission "Objective-Centric Architecture, Simplification and End-to-End Completion", **pending Owner acceptance**. It supersedes ADR-022 on orchestration, ADR-023 on what releases a dependency and ADR-024 on where notes and follow-ups live. The parts of those records about documents, revisions, notes and bounds still hold.

A plan document was the identity of an initiative: it held the orchestration state, the follow-ups, the home conversation and, through its links, the issues and their dependencies. An initiative could not exist before its plan. The Owner accepted every issue one by one, although one decision had approved them together. "The latest plan of a conversation" stood in for the thing the conversation was about.

- **Model.** Project -> Objective -> Issue. An objective has an identity, title, description, scope, primary conversation with its Lead, orchestration and follow-ups. A plan, designs, decisions and reports are its documents; it has at most one plan, which is revised. An issue can stand alone. Two tables are new, `objectives` and the append-only `objective_events`; everything else extends existing tables (migration 063).
- **Nothing derived is stored.** The stage (draft, approved, in progress, delivery review, accepted), the progress and what blocks acceptance are computed from the events, the documents and the issues on every read.
- **Two Owner decisions.** *Approve* records the exact scope and document revisions shown; it is refused when any of them changed. *Accept* covers the exact report and the review of each planned issue, and is refused while one is unfinished, the report does not say the delivery is ready, or a material change waits. Accepting the objective accepts its reviewed issues. A standalone issue keeps its own acceptance. Both decisions exist only in the desktop.
- **Grouping is not authorization.** `issues.objective_id` groups. `issues.approval_id` names the approval an issue was planned under, and Antra starts nothing without it.
- **Material and minor changes.** A document revision says whether it changes what was approved; unstated means material. A material one, or a new scope, holds back new planned issues until the Owner approves again. Issues already planned go on.
- **Dependencies.** A dependency is released when its issue is done, or when it was planned, passed independent review and Antra found that exact reviewed change in the target branch. Implemented, reviewed, integrated, done and accepted are separate facts and are shown apart. A dependency may belong to another objective.
- **Integration is verified, not reported.** `antra issue integrate <issue>` compares the reviewed snapshot with the target branch by content and stores the commit in the execution's checkpoint. Antra does not commit to the Owner's branch; the Lead integrates and Antra checks.
- **Interruptions.** An execution stopped by a restart or by the provider goes on by itself in its worktrees and sessions, at the stage it was in. That uses up no attempt or review round. After a provider's refusal the wait starts at 15 minutes and doubles up to 4 hours; after six refusals in a row the Lead and the Owner are told.
- **Follow-ups are on for a new objective.** Its Lead gets a turn when an issue is reviewed, fails or stops, and once when all are finished, under the bounds of ADR-024. An imported objective keeps the setting its plan had.
- **Sessions stay apart.** The Lead, a Developer and a Reviewer keep their own native sessions. The Lead receives one line per outcome and reads more on demand, so its context does not grow with the histories of the issues it delegates.
- **CLI.** `antra objective list|get|status|create|update|link|attach|pause|stop|resume`, `antra issue create --objective <key>`, `antra issue integrate <issue>`. An agent resumes only what an agent halted. `antra documents status|link|pause` and `--plan` remain as older forms that call the same service; there is one orchestration.
- **Migration.** Each plan becomes the plan of one objective with the plan's UUID, so stored start and note keys keep their meaning and nothing starts or is reported twice. Approvals keep their date and author. Description and scope stay empty because they are not guessed. An `IMPORTED` event records the mapping and what could not be carried over. The migration checks its own counts and changes nothing when one is wrong.

Alternatives rejected: a general workflow engine or an event bus (one process and durable state are enough); renaming the plan document to objective (an initiative would still not exist before its plan, and a document would still be a runtime control target); a table for integration records (it is a fact of one execution's snapshot).

Limits: Antra finds a change by its content, so a reviewed change that was altered during integration is not found and the issue goes back to its developer or the commit is named explicitly. Objectives of one project that work on the same files are not detected; the Lead orders them with a dependency. The desktop launches follow-up turns, so none runs while Antra is closed.

Tests: `internal/service/objective/*_test.go`, `internal/store/sqlite/objective*_test.go`, `internal/store/sqlite/upgrade_test.go`, `internal/handler/cli/objective*_test.go`, `internal/handler/cli/integrate_test.go`, `tests/cli`, `frontend/tests/objectives.test.mjs`, `objective-flow.test.mjs`, `orchestration-card.test.mjs`.

## ADR-028 — Project Memory is searched by section, approved first

Date: 2026-12-27. Status: implemented on `hardening/m1-alpha3` for PR #220 from the Owner-approved AEP-DESIGN-1 and AEP-PLAN-1, **pending Owner acceptance**.

An agent that looked for an earlier decision got whole documents, the newest first, drafts mixed with approved text, and nothing of what finished issues had found out. It missed the relevant text in 10 of 30 labelled questions.

- **Three sources, never copied into each other.** Engineering Knowledge is what every project follows. Project Memory is what one project decided, drafted and finished. Repository Intelligence is what the code is now (`antra repo`). When they disagree: code shows what is, an approved decision what was intended, an outcome only what an agent reported.
- **Sections.** A section is the text under one Markdown heading. The index holds the approved revision and a newer draft of each document, and the outcome of each accepted issue. It is derived: two tables in the application's SQLite, changed in the transaction that changes the source and rebuilt when the index format changes. No embeddings, service or background job.
- **Authority is a status outside the text:** approved, draft, superseded, historical or outcome. Groups are ranked apart, so a well matching draft never displaces a decision. What was left out is counted.
- **An outcome** is the objective as executed, the last handoff and the approving review of the accepted execution. Editing the issue later does not change it. An issue closed by hand has none.
- **A reviewed outcome** (`reviewed_outcome`) is the same text of an execution that passed its review and waits for the Owner. An objective is accepted once, at its end, so without it the dependents of an issue would find nothing. Only agents working on an issue of the same objective, and its primary conversation, are shown it; Antra decides that from the credential, never from an argument. It disappears while the work goes on after the review, and becomes the outcome when the Owner accepts it. An earlier accepted outcome stays for everyone else until then.
- **Replacing a document** is named when the new one is written and takes effect only with the Owner's approval, which the desktop states before the approval. An agent cannot retire a decision.
- **One service** answers every caller, so an agent gets the same answer whichever way it asks.
- **Secrets** in known formats are taken out of results, snippets and section reads, and the reader is told. `antra documents get` of a whole document is not changed: agents edit that text and store it again.

**What an issue starts from** (AEP-5, AEP-6; the same approval).

- **A context manifest is a list of references with a reason, never their text.** It belongs to the issue's scope. Antra pins each entry when it is written, refreshes the statuses at a start and freezes the list with the execution, so assignee and reviewer work from the same one. No table is added: the manifest is part of the scope and of the execution's request.
- **Two read-only MCP tools, `search_context` and `read_context`,** give every execution session the same search as the CLI, limited to the issue's project by the turn's credential. A session is told what is listed and reads what it needs; no text is put into a prompt.
- **A Codex Direct Chat gets the same two tools and nothing of an execution.** Its read-only sandbox blocks the socket of the `antra` CLI, and opening the sandbox for one read would weaken it. Antra names the tools' server when it starts or resumes the native session. The credential belongs to that conversation, ends with the session's process and reads nothing between turns. A chat with Claude keeps the CLI; a chat over all projects has no project to read. What a chat turn took in is kept with its reply and shown in its trace.
- **A turn has a budget** (`AE_CONTEXT_TURN_BYTES`, 64 KiB). Past it an execution still gets required entries, from a reserve of 32 KiB, and a chat is warned but not refused. A repeated read returns a note, not the text again.
- **Each session is told what it lacks, and no more.** A resumed session hears about changes of the list only. A new session on the same work gets the list and the references an earlier one was supplied. Sessions stay separate: references cross between them, conversations do not.
- **A required entry that was not supplied is reported, not enforced.** The handoff, or a note beside a review, names it with the agent's explanation.
- **The Tracer keeps apart** what was listed, found, loaded and returned to a turn. "Returned" is what Antra sent, not proof that the model used it.
- **Context discovery is one step of a turn** (AEP-8): the calls of the two tools and the commands of `antra repo`, in time order, with their size and time. The trace names the operation, never the command or its arguments. Text searches with the harness's own tools stay in the tool list, because their purpose cannot be told.
- **One guide for every role,** `antra guide context-discovery`, replaces search instructions in prompts, which name it in one line. An execution finds `antra` at the end of its PATH and the issue's worktrees in `ANTRA_WORKTREES`. It gets no CLI credential, so only `antra repo` and `antra guide` answer there.

Alternatives rejected: embeddings or a vector database (no evidence that words are not enough); a status written in the document (an agent could write it); one ranked list with a bonus for approved text (a strong draft can still win).

Limits: commands of `antra repo` are traced for executions only, and are recognised only where the shell command names `antra` itself; a chat shows them among its tools. A required code entry is not reported when it is unread, because Antra does not see every native read. ACP has no other way to give a server's credential than in the session request, so the adapter process holds it in memory for the session. The short notes returned after the budget is spent can take a turn slightly over it. Only `#` headings split a document. Search is by words and their stems, English stems only; Vietnamese is found without its marks. On the pinned questions the labelled section is among the first five results for 30 of 30 (20 before), without unrequested drafts; the text read falls by 36 %, which misses the planned 50 %.

## ADR-029 — Objectives are a view of Working; documents are read by objective

Date: 2026-12-27. Status: implemented on `hardening/m1-alpha3` for PR #220 at the Owner's request after using the app, **pending Owner acceptance**. Frontend only: it changes no binding, no stored data and nothing of ADR-027. It replaces the page layout described in ADR-022.

Objectives, Working and Documents each showed part of the same work. The Owner had to choose a page before knowing which part was needed, and settings of the agents stood beside the goal.

- **Three activities.** Working manages and follows the work, Documents reads it, Chat discusses it. Objectives has no sidebar entry of its own: it is a view of Working beside List, Board, Backlog and History, under one header. Links, the command palette and Overview still open an objective directly.
- **Going back returns to where you were.** The selected objective is state of its view, not the page's detail. An issue opened from an objective, or from a filtered list, returns there. The sidebar opens Working in the view it was left in.
- **What waits for the Owner comes first,** in the list of objectives and in Documents. What is accepted comes last. `ownerAsk` and `byAttention` in `services/objectives.ts` say this once for every page.
- **An objective shows the work first.** Decision, issues, documents and the goal; before the approval the goal comes before the work. Evidence, the choice of conversation, follow-ups, Stop and history are folded. Evidence opens by itself for the acceptance.
- **A filter is shown where it says something new.** Status only in the two views that mix statuses in one table. Choosing an objective and grouping by objective are one control. The issue prefix moved to the project's settings.
- **Documents are grouped by objective,** the plan first (`documentOrder`), then the project's own documents. Types, revisions, approvals and the reader are unchanged; the type is a filter and is named on each row. A document of an objective leads to the objective and to the conversation with its Lead, and its button says when an approval or acceptance waits there.

Limits: with all projects selected, the issue views still ask for one project. The filters are kept until the app closes.

Tests: `frontend/tests/objective-flow.test.mjs`, `objectives.test.mjs`, `documents-view.test.mjs`, `desktop-pages.test.mjs`, `desktop-shell.test.mjs`.

## ADR-030 — The Owner authorizes an agent's request with one card, for that request only

Date: 2026-12-27. Status: implemented on `hardening/m1-alpha3` for PR #220 at the Owner's request, **pending Owner acceptance**. It extends ADR-017 and ADR-027: the Owner still decides, but no longer has to carry out every step.

The Lead could prepare a delivery and then had to send the Owner through the desktop, issue by issue. Telling the Lead "close them" in chat had no effect, because text in a chat is not an authorization Antra can check.

- **A command that waits.** `antra owner request --close <issues> --accept <objectives> --reason <text>`, active Lead only, in its grant project, at most 50 actions. Antra checks the whole list first. What the services would refuse (a running issue, one already done, an objective with another blocker) is refused at once, and no card is shown.
- **The existing Decision card.** The question goes through the same path as a native agent's form (`acpclient.Pool.Confirm`): only the conversation that asked can answer, once, from the desktop. A stop, a timeout (10 minutes) or a closed application approves nothing. The card shows Approve and Reject, the list, the state of each issue's execution and review, the report each objective is accepted on, and the issues that could start because of it. Antra writes that text. Titles and the reason come from agents, and are kept on one line without characters that do not print.
- **No permission is stored.** The approval exists only in the waiting call, which holds the versions, reviews and report revision that were shown. There is no token, grant or table, so nothing can be used again or for something else. What changed while the card was open is refused by the same version checks as the desktop's.
- **The same services and rules.** Issues are closed with `CompleteManually` and objectives accepted with `Accept`. Nothing is bypassed. All issues are closed before the orchestration hears of any, so a closed one cannot start another of the same list. A failed action does not hold up the others, and the command reports each one and fails.
- **Audit.** The issue history and the objective's event name the Owner as the actor, with the conversation, the id of the approval, the agent that asked and its reason. The conversation keeps the full text of the card and the answer.

Alternatives rejected: a stored grant with an expiry (it can be reused, and needs its own table and page); an Owner role for the Lead (permanent); reading the approval from the chat text (an agent could claim it); the harness's own permission prompt (it approves a shell command, not what Antra will do, and "always allow" would make it permanent).

Limits: closing issues and accepting objectives only. Approving a plan stays on its page, where the plan is read. A Codex chat cannot ask, because its sandbox blocks the CLI (ADR-028). The list is not one transaction: actions done before a failure stay done. If the command ends after the approval, the approved actions are still carried out.

Tests: `decision_test.go` (ACP), `owner_test.go` (CLI), `tests/cli/owner_cli_test.go` (real store and services), `chat-decision.test.mjs`.
