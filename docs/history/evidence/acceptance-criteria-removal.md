# Review requirements and verification

> **Historical** (dated 2026-12-11). Kept as evidence; may not match `master`. Current docs: [map](../../README.md).

The owner changed issue #188 on 2026-12-11 to remove Acceptance Criteria from Antra. The issue description is the source of requirements for both participants. There is no separate criteria editor, Properties list, execution table, MCP field, criterion kind, parser, command matcher, blocker classification, owner-verification state or automatic complete-verification turn.

The independent reviewer reads the description, inspects the captured snapshot, chooses checks within the issue constraints, and submits APPROVED or CHANGES_REQUESTED. `submit_review.verification` remains bounded free text with the commands and observed results the reviewer reports. Stored JSON from an older review is displayed verbatim as text, safely escaped, rather than interpreted as criterion results. Observed commands, their test labels, sources and results remain separately visible in Evidence; those observations do not judge a review.

The runtime still enforces reviewer independence, per-turn tool authorization, attempt isolation, exact captured snapshots and unchanged worktrees. Review rounds, turn limits, budget, Director acceptance and delivery checks retain their boundaries. A second rejection of unchanged content escalates to the Director regardless of verification text. The runtime retains its missing-verdict reminder, which asks for a verdict rather than judging review content.

## Upgrade and legacy imports

SQLite migration 038 runs in the existing migration transaction. It appends nonempty old criteria under `## Acceptance criteria`, retaining the original text, unless that exact text already occurs in the description. It synchronizes issue JSON with the resulting column and removes the retired fields and columns. Objectives retain their old requirements as description text. Every execution checkpoint except ACCEPTED merges its frozen criteria into its own frozen description and corresponding objective description, independently of subsequent issue edits. This includes PREPARING, IMPLEMENTING, REVIEWING, REVISING, RESPONDING, STOPPING and ACCEPTING executions left active when the application stops, as well as IN_REVIEW, FAILED, STOPPED and INTERRUPTED. Migration happens before checkpoint restoration can mark an active execution INTERRUPTED. Accepted execution checkpoints are historical data and are not rewritten.

Legacy desktop JSON imports apply the same merge before saving; the browser forwards legacy fields to the backend before generated models discard them. Failed migrations roll back the writes and migration ledger entry. A second start does not merge again. The normal pre-upgrade SQLite backup remains available. Review records, messages, activity, event files and DuckDB rows are not rewritten by this migration; historical tracer tables and readers remain for that history.

Deduplication compares exact text; semantically similar or differently formatted requirements are preserved rather than guessed equivalent.
