# Engineering Knowledge Feedback — PR #82

> **Historical** (dated 2026-11-29). Kept as evidence; may not match `master`. Current docs: [map](../../../README.md).

- **Author:** Codex
- **Date:** 2026-11-29
- **Knowledge source:** `anvh2/engineering-knowledge/main`, manifest version `1.0.0`; current repository was also present locally but behind `main`.
- **Status:** Feedback only. No Engineering Knowledge changes are proposed as standards in this repository.

## F-01: Local knowledge checkout did not contain the current database rules

- **File and rule:** `knowledge/standards/database/STANDARD.md`, DB-12 through DB-23; `manifest.json`, database guide entries; D-35 in `research/decisions.md`.
- **Context:** The local Engineering Knowledge checkout stopped at DB-11 and lacked the schema design/documentation guides. The current `main` manifest and database standard include these entries, including approved DB-23 documentation requirements.
- **Interpretation and decision:** The user-designated GitHub source is authoritative. I fetched the current manifest and relevant files from `main` before changing schema code. I did not treat the stale local copy as complete or edit it.
- **Proposed improvement:** Record or expose the pinned source revision for a task and surface when the local materialized checkout differs from it. Include a compact manifest summary of status and rule IDs so an agent can detect that an apparently complete local pack is stale.

## F-02: Role selection requires task-level inference

- **File and rule:** `manifest.json` entries for `roles.architect.ROLE.md`, `roles.developer.ROLE.md`, and `roles.reviewer.ROLE.md`; `knowledge/ENGINEERING.md`, D-33 loading rules.
- **Context:** This request combines implementation, architecture/database migration review, and independent self-review. All three roles apply to the Go/database task, but the request does not designate a primary role.
- **Interpretation and decision:** I treated Developer as the primary execution role, and loaded Architect and Reviewer responsibilities for schema/migration and self-review. This was an agent inference, not an owner-assigned role.
- **Proposed improvement:** Explain in role-selection guidance how to choose a primary role and whether secondary roles are additive or should only be loaded for a distinct review phase. Keep role selection independent of the harness identity.

## F-03: Profile applicability is unclear for the desktop application

- **File and rule:** `knowledge/profiles/team-go-service/PROFILE.md`, stack and tool rows; `knowledge/ENGINEERING.md`, layers and profile precedence.
- **Context:** The audited V2 application is a Go/Wails desktop monolith using SQLite and embedded MCP. The Team Go service profile describes gRPC, MySQL/GORM, Redis and Kafka services. General Go/database standards apply, but its service layout and database tool recommendations do not describe this application.
- **Interpretation and decision:** I did not impose the service profile's package layout or replace the existing SQLite migration tooling. The repository's explicit architecture and current tooling govern this work (D-21/GEN-06).
- **Proposed improvement:** Add explicit stack/applicability metadata to profiles and state that a profile is not applicable when its stack does not match. The manifest currently has roles/languages/load but no machine-readable stack filter.

## F-04: DB-17 and DB-23 can pull index decisions in different directions

- **File and rule:** `knowledge/standards/database/STANDARD.md`, DB-17 and DB-23; `knowledge/guides/database/schema-design.md`, review checklist; `knowledge/guides/database/schema-documentation.md`.
- **Context:** Migration 004 had explicit project/status, assignee/status, comment-time and agent-only snapshot indexes. Current storage code does not issue matching predicates; the board currently reads all issue records, and comments/snapshots are not queried by those keys. DB-23 asks for a rationale/example predicate for every explicit index, while DB-17 says to base indexes on actual query patterns and avoid speculative/redundant indexes.
- **Interpretation and decision:** I removed the explicit indexes with no matching query and retained named unique constraints, whose indexes serve actual identity/idempotency lookups. The concrete query is the evidence for adding a future index.
- **Proposed improvement:** Clarify whether a documented near-term product query is sufficient evidence for an index before the query ships, and whether a query plan/benchmark is expected for small local SQLite datasets. A short example would make DB-17 and DB-23 decisions consistent.

## F-05: Migration immutability depends on deployment history the agent may not know

- **File and rule:** `knowledge/standards/database/STANDARD.md`, DB-18; `knowledge/guides/database/transactions-migrations.md`, migration immutability and upgrade verification.
- **Context:** The PR branch contained a schema migration whose shape had evolved across commits. A prior legacy version used the same migration version for JSON-only desktop tables. The repository did not contain a release/deployment ledger proving whether any shared database had applied it.
- **Interpretation and decision:** I kept the current migration's fresh schema definition and added migration 005 to upgrade the known JSON-only version-4 schema. The integration test uses a throwaway SQLite database, and the importer retains source tables. The assumption that this branch migration has not been applied to shared data is documented as a residual risk; no shared database was accessed or modified.
- **Proposed improvement:** Define the evidence required to classify a migration as unreleased (for example a release tag/deployment record) and require upgrade fixtures for each supported schema version. Distinguish local ephemeral test application from shared schema application.

## F-06: Knowledge loading policy and a request to read the whole pack need explicit precedence

- **File and rule:** `knowledge/ENGINEERING.md`, D-33; manifest `load`, `roles`, `languages`, and per-entry `status` fields; `research/decisions.md`, D-33.
- **Context:** Normal guidance says to load only role/language-matching bootstrap entries and load applicable on-demand material progressively. This task explicitly required reading all roles, standards, guides and approved decisions. Some files are draft while the pack is approved; rule approval is separate from pack approval.
- **Interpretation and decision:** I honored the task's broad read requirement for the relevant exported categories, used the current GitHub `main` because the local checkout was stale, and relied only on owner-approved decision tags where a normative rule required approval. Draft status remained visible in my assessment.
- **Proposed improvement:** State that an explicit task instruction to inspect the full pack overrides the normal progressive-loading default, while not upgrading any draft entry's authority. Provide a manifest-driven inventory command that reports selected, read and excluded entries with their status.

## F-07: SQLite schema comment placement is engine-specific but only inferable from the guide

- **File and rule:** `knowledge/standards/database/STANDARD.md`, DB-23; `knowledge/guides/database/schema-documentation.md`, “SQLite annotated schema”.
- **Context:** DB-23 mandates table and column comments and index predicate examples. SQLite does not store queryable comments on tables, columns or indexes.
- **Interpretation and decision:** I used descriptive SQL line comments in the versioned migration, with examples at table/column declarations. I removed unused explicit indexes, so no ungrounded index predicate was documented.
- **Proposed improvement:** Put a short SQLite-specific statement directly next to DB-23 (or link it there), and clarify whether inline column comments are preferred over a separate catalog for migrations.

## Unresolved owner decisions

- Whether future board/history queries justify adding indexes before their storage predicates exist (F-04).
- Whether the deployment history for any earlier version-4 schema changes the supported migration-upgrade path (F-05).
- Whether a profile applicability field should include runtime/architecture characteristics beyond role and language (F-03).
