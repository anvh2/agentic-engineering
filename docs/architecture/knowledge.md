# Engineering knowledge

Status: **Current**, checked against the code at `51554ae5` (2026-12-15). Code: `app/internal/service/knowledge`, `app/internal/service/execution/runtime/context_builder.go`, `app/internal/external/github`.

## What it is

Agents get engineering knowledge (engineering DNA, role definitions, standards, guides, skills and lessons) from a knowledge pack: a Git repository with a `manifest.json`, by default [anvh2/engineering-knowledge](https://github.com/anvh2/engineering-knowledge). The Director connects the source in the UI; it is stored in the `settings` row and checked out under the user cache directory (`agentic-engineering/knowledge`). Locally written documents live in the `knowledge` table (`DRAFT` or `PUBLISHED`). Roles can be imported from the pack into `roles`; an imported role stays editable and a later sync overwrites it.

## Why it is scoped

Injecting every document into every prompt costs tokens on every turn and hides what matters. Antra loads a small mandatory set up front and lists the rest so the agent can read it on demand with its own native tools (see the knowledge rules in [AGENTS.md](../../AGENTS.md)).

## How a context is built

`knowledge.BuildKnowledgeContext` runs when a participant's context is prepared and for previews:

1. **Load the manifest** of the pack (`LoadLocal`) and record the pack ID, version, status and Git revision.
2. **Detect languages** from the repositories being worked on, added to the agent's configured languages.
3. **Select entries** (`selectKnowledge`). An entry applies when its `roles` list is empty or names the agent's role, and its `languages` list is empty or matches. Applicable entries with `load: "bootstrap"` are always selected. Entries with `load: "on-demand"` are selected when the agent is assigned that document, when they match the task (a standards entry with languages, a capability named in the task text, or `quality` during review), or when they belong to an assigned group and are relevant. An assigned document that is missing or not applicable is an error.
4. **Read and verify** each selected file: at most 2 MiB per document and 32 MiB in total; a manifest SHA-256 that does not match the file is an error.
5. **Fit the bootstrap budget** (`fitBootstrap`): bootstrap entries are ordered engineering DNA first, then roles, then approved documents, then the rest, and added while the bodies fit in **24 KB** (`knowledgeBootstrapLimit`). If engineering DNA or the role does not fit, context building fails; other bootstrap documents that do not fit become on-demand with the reason "bootstrap budget".
6. **Materialize on-demand documents** into a directory and give the agent an index line per document (ID, title, kind, description, status, path). For issue turns the directory is the participant's knowledge directory, passed to the CLI with `--add-dir`.
7. **Trace** each document as `knowledge.selected` (in the bootstrap) or `knowledge.available` (listed), with its hash and estimated tokens.

The approval status of the pack does not approve its individual `draft` documents; per-entry status is shown to the agent and in the UI.

## Evidence rules

The binding rule (report native usage separately from the byte-based estimates; keep `selected`, `available`, `injected` and observed reads distinct) is in [AGENTS.md, Engineering knowledge](../../AGENTS.md#engineering-knowledge). In code, the `knowledge.selected` and `knowledge.available` trace events above carry it, and context components are written to DuckDB `context_components` for the Tracer.

## Known gap

Director chat (ACP) materializes on-demand knowledge in a temporary directory (`ae-knowledge-*` under the system temp directory), outside the chat session's working directory (`agentic-engineering/acp-chat/…` under the cache directory). Whether Claude can read it there is unverified ([#198](https://github.com/anvh2/agentic-engineering/issues/198), open as of 2026-12-13). The proposed fix is a stable per-conversation directory passed as `permissions.additionalDirectories`, plus one native check.

## Reference material in this repository

`engineering/` holds the earlier engineering handbook, agent and skill definitions as reference knowledge. It is not loaded by the runtime; keep it until its integration with the knowledge pack is designed.
