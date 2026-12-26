# M1 context and runtime capability audit (2026-12-23)

- **Branch / PR:** `hardening/m1-alpha3`, PR #220. Audited head: see section 14.
- **Method:** source reading and deterministic tests only. No native Claude or Codex inference was run. Everything below that is not marked as measured was read from code, and the file is named.
- **Scope:** Playbooks, Context Handoff, Runtime Control, Context Management, Workspace Index, Repository Index, Engineering Memory, Task Memory. This is a product and architecture audit as well as a functional one. Nothing here was removed or redesigned; classifications are proposals for the Owner.

## 1. Executive summary

1. **Playbooks, Context Handoff and Runtime Control are frontend-only features.** They live in `app/frontend/src/daily/`. There is no Go, SQL or knowledge-pack code behind Playbooks or Context Handoff, and Runtime Control is a read-only view over execution data that already exists. None of them is read by the agent runtime.
2. **Engineering Memory, Task Memory and Repository Index do not exist.** No code, table or CLI command stores curated decisions, task outcomes or a code index. The only index is a file-name list (`IndexWorkspaceFiles`) used by Cmd+P quick open.
3. **Antra stores execution history, not accumulated engineering knowledge.** Within one issue the handoff between assignee and reviewer is structured and tested. Across issues nothing is carried: a later task cannot retrieve an earlier task's decisions, changed files or review findings except by an agent listing issues by project and status and reading their comments by hand, and only in Direct Chat (the CLI is not available inside issue executions, accepted limitation C-05).
4. **What exists is sound and small.** The manifest-first knowledge path, the launch fingerprint, `launch.effective` evidence, the per-turn budget gate and the Runtime Control page's refusal to show an unbacked global stop are honest and match the architecture principle (agents own judgment, Antra owns orchestration and governance).
5. **One confirmed gap in a visible control:** the app budget (WARN or HARD) is enforced for issue executions only. Direct Chat has no budget check (section 8). The Settings text says "per issue", so the label is accurate; the Runtime Control README lists "configured app budget" next to chats, which a reader can take to cover them.
6. **Fixed during this audit (Workspace, adjacent to this scope):** a background job started in the integrated terminal survived closing the terminal; Ctrl+P, Ctrl+J and Ctrl+K typed in the shell were taken by the app. See the release readiness document for both.
7. **Recommendation:** keep what exists, relabel two things so they do not promise more than they do (Playbooks are issue templates; Context Handoff is an Owner-copied note), and design persistent memory as a small extension of the existing knowledge pack and the existing per-attempt summary instead of a new service. The proposal is `docs/v2/design/context-management-proposal.md`. It needs Owner approval before any implementation.

## 2. Current capability map

| Capability | Where it lives | Reaches the agent runtime? | Persisted where | Class |
|---|---|---|---|---|
| Playbooks | `daily/playbooks.ts`, `Daily.tsx` Playbooks view | Only as issue description text, copied once at issue creation | The new issue's description (SQLite `issues`) | frontend template |
| Context Handoff | `daily/handoff.ts`, `Daily.tsx` Context Handoff view | No. The Owner copies the text by hand | Session-local draft in the page; nothing stored | frontend note |
| Runtime Control | `daily/Daily.tsx` Runtime view | No (reads executions, requests stop through existing `StopIssue`) | Nothing | frontend monitor |
| Knowledge (organization) | `service/knowledge`, engineering-knowledge pack, `antra knowledge` CLI | Yes: bootstrap tier plus on-demand documents | Pack revision, `reads.log` per chat | backend, real |
| Assignee to reviewer handoff | `service/execution/workflow/handoff.go`, `prompts.go`, `summary.go` | Yes: it builds the next turn | Messages, verdicts and rejections in SQLite | backend, real |
| Session reuse and resume | `external/acpclient/pool.go`, `workflow/prompts.go` (`resumesSession`), launch fingerprint | Yes | In memory (pool), native session id in the execution row | backend, real |
| Effective launch configuration | `agent.ResolveLaunch`, `launch.effective` span event, role launch preview | Yes (it is what launches) | DuckDB span event, per turn | backend, real |
| Workspace file index | `handler/desktop/workspace_index.go` | No. It lists file names for the Owner's quick open | Not persisted | backend, small |
| Per-attempt execution summary | `workflow/summary.go` `executionSummary` | Not fed to later tasks | SQLite (persisted summary) | backend, real, unused as memory |
| Engineering Memory, Task Memory, Repository Index | none | n/a | n/a | absent |

## 3. Existing architecture, as read

- **Organization knowledge.** The engineering-knowledge pack is connected as a source, validated against its manifest (declared digests are checked at import, A-07), and selected by role and language. The bootstrap tier is injected; everything else is listed in an index and read on demand. Direct Chat does not inject at all by default: it writes the selected documents to a per-conversation directory and points the agent at `antra knowledge show --required` (`context-efficiency-audit.md`). `reads.log` and `knowledge.read.observed` events record what was actually read, so an available document is not reported as read.
- **Issue execution context.** `runtime/context_builder.go` and `workflow/prompts.go` assemble role, knowledge, the issue objective and unread comments, and for a new native session a recap of earlier turns. A resumed session receives only the unread part. The session is reused only when the launch fingerprint matches.
- **Handoff inside an issue.** `handOff`, `assigneeHandoff`, `reviewFindings` and `escalation` carry the assignee's report, reviewer findings and disputes to the next turn; review rounds are capped (`defaultMaxReviewRounds = 3`) and attempts are capped (`maxAttempts = 3`).
- **CLI for agents.** `antra issue list|get|create|update|assign|comment`, `project`, `agent`, `role` (read-only), `knowledge list|show`. `issue list` filters by project and status only; there is no text search, no related-files lookup, no outcome or decision records.

## 4. Product design assessment

### 4.1 Playbooks: SIMPLIFY (relabel now), REDESIGN as pack guides later

- **What it is.** Eight static templates (bug, PR review, CI failure, QA, architecture, incident, migration, feature). `playbookDescription` renders objective, repository scope, numbered steps, expected output and one constraints sentence into 560 to 600 bytes (about 150 tokens, measured with the page's own function). The Owner confirms "Create a backlog issue from this playbook? No agent will be started." and an unassigned backlog issue is created.
- **Where it is used in the execution lifecycle.** Nowhere, except that the text is now the issue description, which the agent reads like any other description. There is no template id, version or link stored with the issue (`(v1)` is only part of the text), so a later template change cannot be traced to issues created from it. No role, project or repository override exists. The Playbooks view, as the README says, has no custom template storage.
- **Duplication.** The constraints sentence repeats the autonomy and security standards already in the bootstrap tier, and the native permission and sandbox policy. Steps repeat what role instructions and the standards say for bug fixing and review.
- **Value.** Real but small: a consistent, reviewable issue description with expected outputs. It is not a "playbook" in the sense of discoverable, selectively loaded engineering workflows. The knowledge pack already has 19 `guides` entries (manifest kinds on `feat/lean-engineering-efficiency` @ `fbf7633`: guides 19, standards 12, roles 4, skills 4, references 2, engineering 1, lesson 1, profiles 1) with `load`, `status` and role/language scoping, which is the mechanism a playbook should use.
- **Proposal.** Rename the page "Issue templates" in M1 or state in its subtitle that it creates an issue description. Do not add storage or orchestration. When Owner approves the memory design, represent playbooks as `guides` entries in the pack, discovered through the manifest index and read on demand, with the template id recorded on the issue.

### 4.2 Context Handoff: KEEP as an Owner tool, rename; real handoff already exists elsewhere

- **What it is.** A markdown generator over project profile, issue, the observed attempt (phase, per-repository base and snapshot commits, captured file counts, test command count) and three Owner-written notes. It deliberately excludes absolute paths, chat transcripts, raw tool output and credentials, and it says "Verify current repository HEAD" at the end. Drafts are scoped to project and issue and do not leak across them (tested in `productivity-ui.test.mjs`).
- **Semantics.** Correct for what it is: an Owner-to-human or Owner-to-new-session note. It is not session transfer and not memory (the README says so). It never reaches an agent unless the Owner pastes it.
- **Overlap.** The agent-to-agent handoff that matters (assignee to reviewer, review findings back, escalation) is in `workflow/handoff.go` and is structured, persisted and tested. The page and the workflow share a word, not a design. Calling the page "Context Handoff" invites the question "is this what the agents receive"; it is not.
- **When to resume and when to hand off.** Today: resume the native session when the fingerprint, binary and scope match (`ResumesSession`); otherwise start a new session with a bounded recap (3,000 bytes cap in chat). That is the right rule. A new task with a different scope must not resume an old session, and nothing in the code resumes a session to reuse knowledge.
- **Proposal.** Rename to "Handoff note" and keep. Define the future machine handoff as the existing execution state plus references (section 7 of the proposal), not a second payload.

### 4.3 Runtime Control: KEEP the monitor, no new UI

- **What it is.** Lists current issue attempts and active direct chats with provider, status and reported usage; the configured budget; an owner-confirmed stop per activity. The global emergency stop is shown disabled with the reason "Requires an authoritative backend process registry and retry cancellation", which is truthful.
- **Configured, effective, supported, enforced.** The backend already separates these: `launch.effective` records fingerprint and isolation per turn, `LaunchConfig.UnenforcedSkills` names exclusions a harness cannot enforce, and the role launch preview shows the result before launch. `RequireSkillExclusions` lets the Owner turn an unenforceable exclusion from a preference into a refusal. The page does not repeat this and does not need to.
- **Is it coherent?** It is a thin monitor over three real mechanisms (Stop, the budget gate, session reuse), not a settings surface. That is the right shape. What it cannot show today: Antra-owned child processes, because there is no authoritative process registry in the UI (the backend has `ProcessTree` records for crash recovery, not a read model).
- **Gaps that matter.** Budget covers issue executions only (section 8). The Runtime Control README lists missing items honestly (orphan monitoring, retry monitoring, subscription quota).
- **Proposal.** Keep. Add no controls. A read model over `ProcessTree` records would be the only addition worth designing, after M1.

### 4.4 Workspace Index: DEFER the product direction; the current file list is sufficient for its job

- **What exists.** `IndexWorkspaceFiles` returns up to 10,000 relative file paths (20,000 entries visited, depth 32) of one linked repository, confined with `os.Root`, with no symlinks, no hidden entries (so no `.git`, `.env`), no `node_modules`, `dist`, `build`, `target` and no key or credential file names. It is called when the Owner opens quick open and is not persisted. Truncation is reported.
- **What does not exist.** Workspace-level discovery (several repositories, service boundaries, build and test entry points, shared libraries), incremental indexing, invalidation, rebuild, or any agent access. The project already records linked repositories and a profile (application, architecture, languages, frameworks); that profile is the nearest thing to a workspace index and Context Handoff can include it.
- **Boundary.** It does not scan beyond the linked repository root. That satisfies "no whole-filesystem scan".
- **Proposal.** Treat the project profile plus linked repositories as the workspace index and extend it only with the Owner-approved fields in the proposal (build and test commands per repository).

### 4.5 Repository Index: DEFER; start from deterministic tools

- **Not present.** No tree, symbol, dependency or API index, no branch or worktree awareness. Agents search with their own native tools (ripgrep, language servers), which is the correct default.
- **Evidence for need.** None measured. The questions an index would answer (where is X defined, what tests cover Y) are what native harness search does at the cost of reads. Whether an index would save tokens is unmeasured, and no native inference was allowed to measure it.
- **Proposal.** Before building anything, measure file reads and search operations per task in the existing execution traces (the tracer already records tool calls). If a gap shows, the smallest design is a derived, rebuildable manifest of git ls-files, content hashes, test and build entry points per commit and worktree. Embeddings are not justified by any evidence here.

### 4.6 Engineering Memory and Task Memory: REDESIGN needed before build (Owner approval)

- **Gap.** `executionSummary` (changed files, positions, usage, next action) is persisted per attempt but never retrieved by another task. Review findings and Decision cards live in the issue's messages. The approved-knowledge pack is the only cross-task channel, and it is human-curated and promoted by approval.
- **Principle that must hold.** Agent-generated text must not become an approved decision by itself. Antra already has this boundary for knowledge ("permanent knowledge approval", AGENTS.md). Memory has to inherit it: records start as `observed` or `proposed` and are `approved` only by the Owner.
- **Proposal.** `docs/v2/design/context-management-proposal.md`. Summary: one `task outcome` record created from data Antra already has when the Owner accepts an issue; a repository file per approved decision (ADR) so the source of truth is reviewable in Git, like the knowledge pack; retrieval through the existing `antra` CLI (`antra memory search|show`) and manifest-first listing, never injected wholesale.
- **Trellis (reference only).** Source read: the public README and top-level layout of `mindfold-ai/Trellis` (license AGPL-3.0). It keeps specs in `.trellis/spec/`, tasks in `.trellis/tasks/` (each with a `prd.md` and `implement.jsonl` / `check.jsonl` listing curated context), journals in `.trellis/workspace/`, and ends a task by promoting learnings back to the specs. The idea that fits Antra is the same one the knowledge pack already uses: in-repo, reviewable files, curated context lists per task, promotion as an explicit step. I did not read its implementation source, and its license means Antra must not copy code; only the idea is used.

## 5. Context layers: source of truth, ownership, retrieval

| Layer | Source of truth today | Owner | Scope | Retrieval today | Invalidation | Gap |
|---|---|---|---|---|---|---|
| Organization knowledge | engineering-knowledge pack, manifest, per-entry status | Owner approves | all projects | manifest index, `antra knowledge show`, bootstrap tier | pack revision change starts a new native session (fingerprint) | none for M1 |
| Project knowledge | project profile (application, architecture, languages, frameworks) and linked knowledge | Owner | project | included in issue turn instructions (`runtime/context_builder.go`, `runtime/instructions.go`) and in the handoff note | Owner edits | free text, no versioning |
| Workspace index | linked repositories list | Owner | project | `ListProjects` | link and unlink guards (P-05) | no discovery of boundaries or entry points |
| Repository index | none | n/a | n/a | agent's native search | n/a | absent |
| Engineering memory | none | n/a | n/a | n/a | n/a | absent |
| Task memory | per-attempt summary (unused), issue messages | n/a | issue | same issue only | n/a | not retrievable by other tasks |
| Execution context | `ContextPreview` per attempt, `PreviewExecutionContext` | Antra | attempt | launched turn | per turn | none |
| Session context | native session, pool, fingerprint | Antra and the harness | conversation or attempt | resume rule | fingerprint mismatch starts a new session | none |
| Context handoff | issue messages and verdicts (backend); Owner note (frontend) | Antra, Owner | issue | next turn prompt | review round and attempt caps | not a memory |

## 6. Retrieval and assembly: what an agent gets on a new task

1. Role instructions and the bootstrap standards (about 8 to 9 KB, 2.2 to 2.4k tokens on the current pack) in the turn's context; the on-demand index; the issue objective and unread comments; a recap only for a new native session.
2. No playbook discovery, no workspace or repository query, no memory or related-task retrieval.
3. Agents read repository files with their own tools. Antra does not observe or deduplicate those reads (it records command and tool evidence, not "this read was redundant").

Measured this session (deterministic `TestBootstrapPayloadAudit`, not inference):

| Pack revision | Mode | Developer, go: effective bytes (about tokens) | documents loaded | available (index) |
|---|---|---|---|---|
| `origin/main` @ `4a278a7` | FULL_BOOTSTRAP | 9,408 B (2,352) | 4 | 1 |
| `origin/main` @ `4a278a7` | MANIFEST_FIRST | 9,408 B (2,352) | 4 | 1 |
| working branch `feat/lean-engineering-efficiency` @ `fbf7633` | FULL_BOOTSTRAP | 8,904 B (2,226) | 4 | 1 |
| working branch `feat/lean-engineering-efficiency` @ `fbf7633` | MANIFEST_FIRST | 8,903 B (2,226) | 4 | 1 |
| 2026-12-04 evidence (`bootstrap-payload-audit-2026-12-04.json`) | FULL_BOOTSTRAP / MANIFEST_FIRST | 23,953 B / 6,750 B | 11 / 2 | 0 / 9 |

Reading: on the current pack the mandatory bootstrap is four documents in both modes, so the two modes now produce the same payload. The historical saving from manifest-first (about 72%) is not reproducible against the current packs; the payload shrank because the pack shrank, not because of the mode. The historical benchmark claim therefore stays an open Owner item, and no new saving should be claimed from manifest-first until a pack with a larger bootstrap tier is measured. The local `main` branch of the knowledge checkout is a stale `0.2.0` manifest (`4169940`) that this build cannot load ("entry ENGINEERING.md is missing kind, load, or document status"); `origin/main` is the one that loads.

## 7. Context handoff and resume (assessment)

- Creation: the workflow builds it from stored messages and verdicts, so it cannot drift from the issue. Consumption: the next turn prompt. Persistence: SQLite. Validation: handoff must be complete or the turn escalates (`IssueHandoffIncomplete`). Freshness: tied to the issue's message ids. Duplicate handoff: prevented by single-flight turns (`TestConcurrentControlsLaunchOneTurn`). Cross-session: handled by the resume rule and recap.
- Not supported: Lead to Developer structured handoff (the Lead role works through issue creation and comments), cross-issue handoff, interrupted-execution handoff beyond the persisted workspace and message state (`recoveryPrompt` gives a retry a checkpoint of the files changed so far, bounded by `maxRecoveryFiles`, and whether the reviewer requested changes).

## 8. Runtime control and budget (assessment)

- **Enforced by Antra (tests named):** one turn per trigger (`TestConcurrentControlsLaunchOneTurn`, `TestRepeatedStartRequestRunsOnce`), attempt cap 3, review-round cap 3, budget gate before each turn for issue executions (`hard_budget_test.go`, `hard_budget_failclosed_test.go`: HARD refuses when spend or the harness is unmeasurable), turn time and silence limits (`turn_limits_test.go`, `stop_cause_test.go`), stop propagates and records its cause, shutdown stops the running turn (`TestShutdownStopsTheRunningTurn`), pool shutdown closes busy and idle sessions (`TestACPPoolShutdown*`), idle sessions expire (`TestACPPoolKeepsThenExpiresIdleSession`).
- **Background timers in production code (all of them):** chat silence watchdog, ACP pool idle timer, process-tree recorder tick, execution guard duration and silence timers, delivery redrive with capped exponential backoff after an error. None starts a model turn. Delivery is below execution in the import rules and cannot start agents (`tools/dependencies.go`).
- **Not enforced:** budget in Direct Chat (no budget reference in `service/collaboration/chat`); Codex cost (Codex reports none, HARD refuses Codex turns by design, A-06); per-role MCP and plugin exclusions on Codex; network (D-1).
- **Cannot be observed by Antra:** external Claude or Codex processes the Owner started, provider-side quota, and processes the Owner detaches on purpose from the integrated terminal.

## 9. End-to-end scenarios

| Scenario | Result | Evidence |
|---|---|---|
| A. Knowledge reuse across tasks | **NOT SUPPORTED (capability absent).** Task B cannot retrieve Task A's decision or outcome. It can only list issues and read comments in Direct Chat. Not simulated, because no memory exists to test. | section 4.6 |
| B. Cross-agent handoff | **PASS for the assignee to reviewer path** in the issue workflow (Developer, handoff, Reviewer, findings back, escalation); **NOT SUPPORTED** for Lead to Developer structured handoff and for "retrieve more from shared memory". | `tests/execution` lifecycle, review and handoff tests: 28 budget, stop, retry, handoff and session tests ran green on this machine (300 s); CI shards green at `ed2a576b`. Worktree isolation: `shared_worktree_test.go`, `review_independence_test.go` |
| C. Repository index freshness | **NOT SUPPORTED (no repository index).** The Workspace file list is rebuilt per call, so it cannot be stale; it reflects the linked checkout, not a branch or worktree. | `workspace_index_test.go` |
| D. Interrupted execution | **PASS** | `tests/recovery` suite green locally (136 s); `TestAbruptTerminationRecovery`, `TestRestoreInterruptsAnInFlightExecutionAndRetainsWorkspaceReferences`; no auto-resume (recovery marks the run interrupted and waits for the Owner). Real process watcher after a crash: macOS-only, UNVERIFIED on a real crash |
| E. Runtime policy enforcement | **PASS in AgentMock and unit scope**; native enforcement is **OWNER VERIFICATION REQUIRED** | `launch_config_test.go`, `native_profile_test.go`, `TestChatLaunchMatchesWorkingForTheRole` (mockisolation), unenforced skills recorded and refused by `RequireSkillExclusions`; stop and shutdown tests above |
| F. Context efficiency | **MEASURED (bytes), deterministic**: see section 6. No inference used. Retrieval relevance, duplicate context and missing context are **NOT MEASURABLE** without a retrieval feature | `tests/knowledge` `TestBootstrapPayloadAudit`, `tests/chat` `TestAgentChatPromptBudget` pass |

## 10. Context efficiency

Chat first turn: Antra adds at most 1,000 bytes and no document (`TestAgentChatPromptBudget` pass); follow-ups add nothing. Issue turn bootstrap: 8.9 to 9.4 KB on the two current packs, the same in both modes. A playbook adds 560 to 600 bytes to the issue description once. Duplicate context: the Playbook constraints sentence overlaps the autonomy standard; the handoff note repeats data the tracer already holds. Agents re-reading repository files is unmeasured and unmeasurable without native runs.

## 11. Confirmed bugs and fixes (this scope)

| ID | Sev | Finding | Status |
|---|---|---|---|
| CX-1 | P2 | Direct Chat has no budget check; Runtime Control README lists the budget beside chats | **Open.** Needs an Owner decision: enforce in chat or state "issue executions only" wherever the budget is shown. Not changed tonight (semantics, UI wording, and an enforcement point are product choices) |
| CX-2 | P3 | The Playbooks page and Context Handoff page names suggest agent-visible features | **Open**, rename proposed (Owner) |
| CX-3 | Info | The historical manifest-first token saving does not reproduce on the current packs | Recorded; Owner decision on the benchmark item |
| CX-4 | Info | The knowledge checkout used by this machine is on a feature branch; its local `main` is a stale schema | Recorded; no change |

## 12. Classifications

| Capability | Class | Reason |
|---|---|---|
| Knowledge pack, manifest-first, `antra knowledge`, `reads.log` | KEEP | works, observable, small |
| Assignee to reviewer handoff | KEEP | structured, persisted, capped, tested |
| Launch fingerprint and session reuse rule | KEEP | prevents stale resume; fingerprint unchanged |
| Runtime Control page | KEEP | thin monitor, honest about missing controls |
| Budget gate | FIX (scope statement) | issue only; chat not covered (CX-1) |
| Playbooks | SIMPLIFY | issue templates; relabel; later pack `guides` |
| Context Handoff page | SIMPLIFY | rename; keep note generator |
| Workspace file index | KEEP | bounded, confined, names only |
| Workspace index (project level) | DEFER | profile and linked repositories suffice for M1 |
| Repository index | DEFER | no measured need; measure reads first |
| Engineering Memory, Task Memory | REDESIGN (proposal) | absent; needs Owner approval of promotion rules |
| Per-attempt `executionSummary` as unused data | KEEP, reuse | seed for Task Memory |
| Global emergency stop (disabled button) | KEEP disabled | honest; do not enable without a process registry |

## 13. Answers to the ten questions

1. **Are Playbooks useful and used at runtime?** Useful as issue templates. Not used at runtime beyond becoming an issue description.
2. **Is Context Handoff correct and worth keeping?** The Owner note is correct and worth keeping under a clearer name. The agent handoff worth keeping is the workflow's, not the page.
3. **Does Runtime Control enforce what the Owner sees?** It shows only what exists and disables what does not. Enforcement is in Stop, the budget gate (issue only) and session rules, which have tests. Direct Chat budget is not enforced.
4. **Can an agent retrieve design and decisions from an old task?** No, except by hand in Direct Chat.
5. **Are Workspace and Repository Index good enough for fast discovery?** There is a file-name list; no repository index. Agents rely on native search.
6. **Is the agent re-reading unnecessary context?** Antra does not add redundant context (bytes measured). Redundant repository reads by the agent are not observable without native runs.
7. **Overlap or overengineering?** No overengineering found; the risk is the opposite, labels that promise more than exists (Playbooks, Handoff).
8. **What must be fixed in M1?** Nothing in this scope blocks M1 once the Owner decides CX-1 (enforce or state the scope) and accepts the naming.
9. **What needs architecture approval first?** Engineering and Task Memory, any repository index, playbooks as pack guides, a process registry read model.
10. **Does Antra accumulate engineering knowledge per task, or only execution history?** Only execution history today.

## 14. Remaining architecture gaps and Owner decisions

- Decide CX-1: enforce the app budget in Direct Chat, or state "issue executions only" everywhere the budget is shown.
- Approve the naming change for Playbooks and Context Handoff.
- Review and approve or reject `docs/v2/design/context-management-proposal.md` (memory promotion rules, file formats, CLI surface).
- Audited head: recorded in `m1-release-readiness-2026-12-23.md` (section 2), because documents committed after the head cannot name their own commit.
