# Context management proposal: accumulated engineering knowledge (draft for Owner review)

- **Status:** proposal. Nothing here is implemented. It needs the Owner's approval of the promotion rules (section 6) before any code.
- **Date:** 2026-12-23. **Evidence base:** `docs/v2/evidence/m1-context-runtime-capability-audit.md`.
- **Reference read:** the public README and layout of `mindfold-ai/Trellis` (AGPL-3.0). Only the idea is used: in-repo reviewable files, curated context per task, explicit promotion. No code is copied and its implementation source was not read.

## 1. Product goals

1. A new task starts with the few decisions, constraints and past outcomes that bear on it, found by the agent in one or two commands, each traceable to a source.
2. Knowledge that is worth keeping outlives the conversation that produced it, and stays correct: approved by the Owner, superseded explicitly, never stronger than the current code.
3. No new service, no external broker, no embeddings. SQLite, files in Git and the existing `antra` CLI.

## 2. Non-goals

Replacing the harness's own search or memory; storing conversations as memory; a vector database; automatic approval of agent-written decisions; indexing anything outside a linked repository; M2 orchestration features.

## 3. Current limitations

Only execution history exists. `executionSummary` is persisted per attempt and never read by another task. The CLI lists issues by project and status and shows one issue with comments; it has no search and no outcome or decision records, and it is not available inside issue executions (C-05). There is no repository or workspace index beyond a file-name list for quick open. Playbooks and Context Handoff are frontend-only.

## 4. Proposed logical architecture

Three record types, one retrieval surface, reusing what exists:

| Layer | Record | Source of truth | Status values |
|---|---|---|---|
| Organization / project knowledge | pack entries (exists) | engineering-knowledge Git | draft, approved (per entry, exists) |
| Engineering Memory | **Decision record** (ADR-like): id, title, summary, scope (project, repositories, modules), source refs, relevant files, decision status, revision, supersedes | a Markdown file with front matter in the project repository under a configured folder (default `docs/decisions/`), reviewed in Git like code | proposed, approved, superseded; plus `observed` (a fact seen in code or a run) and `hypothesis` (agent suggestion) which are never shown as decisions |
| Task Memory | **Task outcome**: issue id, objective, root cause, approach, decisions made, alternatives rejected, changed files and symbols, tests and results, review findings, remaining risks, related issues, commit and PR refs | SQLite, derived at acceptance from `executionSummary`, messages, verdicts and delivery records; Owner can edit before it is kept | draft (generated), kept (Owner accepted), discarded |
| Workspace and repository facts | profile fields plus per-repository build and test commands and entry points (small additions to the project profile) | project metadata edited by the Owner or proposed by an agent and approved | as profile today |

A repository index is **not** part of this proposal. It is a separate decision (section 9).

## 5. Context lifecycle (what an agent receives)

1. Assembly stays manifest-first: role, bootstrap tier, objective, unread messages. Add a **one-line pointer** to memory, not content: "related outcomes and decisions: `antra memory search <terms>`".
2. The agent runs `antra memory search` and `antra memory show <id>` on demand. Results show id, title, status, revision, source, and age; `observed` and `hypothesis` are labelled; superseded records are hidden unless asked.
3. Every record carries file and commit references. The agent must check them against the working tree before relying on them; the CLI prints "records can be stale; verify against the code".
4. Antra records which memory ids were actually shown (as it already does for `reads.log`), so evidence distinguishes selected, available, injected and read.

## 6. Memory lifecycle and approval

- **Creation:** task outcome drafts are generated when the Owner accepts an issue (no model call; assembled from stored data). The Owner can accept, edit or discard in the acceptance screen.
- **Promotion to a decision:** only by an Owner action that writes the file and marks it `approved`. An agent may propose by committing a `proposed` file in its worktree, which then goes through normal review and delivery. This keeps one approval boundary, the same as permanent knowledge.
- **Supersession:** a new record names the id it supersedes; the old one stays, hidden by default.
- **Retention:** outcomes keep for the life of the project; discarded ones are deleted. Decision files live in Git, so retention follows the repository.
- **Staleness:** a record whose referenced files changed after its revision is flagged "references changed" in search results. It is never deleted automatically.

## 7. Index lifecycle (deferred, conditional)

Do not build a repository index on this proposal. First measure, from existing traces, file reads and searches per task for the same repository. If reads dominate cost, the smallest design is a **derived** manifest per commit and worktree: `git ls-files`, content hashes, test and build entry points and, for languages where it is cheap and deterministic, top-level symbols. It is rebuildable from the repository at any time, excludes generated, vendor, dependency, binary and secret-like files with the same rules as the Workspace browser (`workspaceNameAllowed`), keeps a bounded size, and is keyed by worktree path and HEAD so an agent never receives context from another branch. Lexical search (ripgrep) remains the default retrieval; semantic search needs evidence that lexical plus structured metadata fails.

## 8. Retrieval flow and agent interaction

`antra memory search` (full-text over SQLite FTS for outcomes plus a grep over the decision folder), `antra memory show`, `antra memory related --issue <id>` (same files or modules, from changed-file references). All output is bounded, includes sources, and has a `--json` form. Available in issue executions too (this resolves C-05 for memory without opening the rest of the CLI), read-only for agents. Agents propose through files and comments, not through a write command.

## 9. Playbooks

Represent them as `guides` entries in the knowledge pack (manifest-first, role and language scoped, per-entry status), discovered with `antra knowledge list`. Record the playbook id and revision on the issue when created from one. No orchestration, no custom template store.

## 10. Data ownership and security boundaries

Decision files belong to the repository (Owner and team, reviewed in Git). Task outcomes belong to the project in SQLite on the Owner's machine. Nothing is sent to a service. Retrieval is confined to linked repositories and the project database. Redaction: outcomes use the existing evidence redaction (stderr, tool labels); no prompts, reasoning or raw tool output are stored. Memory records never contain credentials and are excluded from indexes when matching secret-name patterns.

## 11. Resource constraints

Outcome rows are a few KB. Search is bounded (limit and byte cap per call, as `antra knowledge show` already is). No background job, no polling, no inference.

## 12. Migration strategy

One additive SQLite migration (`task_outcomes`, FTS table) and one config key for the decision folder. No change to existing tables or to the launch fingerprint, so live sessions keep their meaning. Existing issues get outcomes only if the Owner asks to generate them from stored summaries.

## 13. Incremental plan (each step shippable, each needs Owner approval)

1. Rename Playbooks and Context Handoff pages (labels only).
2. Task outcome draft at acceptance, stored and visible in the issue; no retrieval yet. Measure whether the Owner keeps them.
3. `antra memory search|show|related` for kept outcomes, available in issue executions; add the one-line pointer to the opening.
4. Decision files: folder convention, front-matter validation, the `proposed` to `approved` Owner action, supersession.
5. Playbooks as pack guides; record playbook id on the issue.
6. Only if measured need: derived repository manifest.

## 14. Risks and open questions for the Owner

- Does the Owner want outcomes kept per issue automatically (draft, accept) or only on demand?
- Folder convention for decisions per repository, or one project-level repository?
- Is `observed` worth keeping as a status, or is it enough that agents report findings in outcomes?
- C-05 scope: memory commands in issue executions only, or the whole read-only CLI?
- Success measure: fewer repository reads and repeated review findings on related issues, measured on traces. Without a baseline from native runs this stays unproven, and no token saving is claimed.
