# DuckDB schema constraints and documentation audit

Baseline: engineering-knowledge 1.0.0, DB-15, DB-20, DB-23. Applies to migrations 001–004. Historical SQL comments remain unchanged to preserve checksums; this document supersedes outdated examples.

## Identity and deletion policy

All twelve telemetry tables use sequence-backed BIGINT internal IDs and unique non-null opaque string UIDs. Producers should generate UUIDs; synthetic fixtures use readable IDs. Internal foreign keys reference BIGINT IDs. SQLite references are external opaque IDs, not cross-database foreign keys. No cascade or soft deletion is supported. The store is append-only; retention and explicit purge are deferred pending owner approval. Never delete SQLite business state as a consequence of telemetry retention.

The schema ledger uses integer version as its primary key, migration filename (e.g. 001_create_observability.sql), SHA-256 checksum (64 hex characters), and UTC applied_at (e.g. 2026-12-02 10:00:00). Example row: version=1, name=001_create_observability.sql, checksum=64 hex characters, applied_at=2026-12-02 10:00:00.

## Constraints and boundaries

- UID uniqueness and payload digest enforce immutable replay. Example digest: 0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef. Legacy hashes retain their original semantics.
- Trace attempt identity is unique by execution_uid and attempt. Agent snapshots are unique by trace and agent; turns by participant and ordinal.
- Migration 004 adds a unique index on usage_records.span_id. Existing duplicate rows cause migration failure, not silent deletion.
- Migration 005 adds append-only `span_outcomes` and `trace_outcomes` (one outcome per span; one per trace, keyed by payload fingerprint). Span and trace rows stay immutable: a span without an outcome in an unfinalized trace reads as RUNNING, and in a finalized trace as UNAVAILABLE. Identical replays are no-ops; changed content for the same key is a conflict.
- Provider request identity is optional and unique by provider and request ID when known. Provider account scoping remains a runtime contract decision.
- Parent/span/agent/knowledge references are resolved within the current trace by repository queries in the ingestion transaction. Foreign keys alone do not enforce same-trace membership. Direct writes are unsupported; composite foreign-key enforcement remains open.
- Fixed lifecycle, source, verdict and cost enums use SQL CHECK constraints. Extensible span kind, context kind, load policy and turn phase use uppercase identifier validation in the repository. Role and harness identifiers are dynamic registry references, not closed enums.
- UTC intervals are checked by the repository. Unknown counts, costs and completion times remain NULL, not zero.
- Monetary amounts are integer micro-USD. SQLite remains the enforced budget authority.

## Current JSON examples (DB-23)

All three JSON columns contain only allowlisted identifier strings, never raw content.

| Column | Example | Key meanings |
| --- | --- | --- |
| spans.attributes | {"model":"claude-sonnet-4-6","operation":"model.invoke"} | model: provider model key; operation: stable operation identifier |
| span_events.attributes | {"status":"PASSED","component_key":"ENGINEERING.md"} | status: observed result label; component_key: stable knowledge identifier |
| configuration_snapshots.metadata | {"version":"1.0.0","harness":"CLAUDE"} | version: source revision; harness: runtime adapter key |

Other allowed keys: provider (provider identifier), phase (runtime phase), error_code (catalog key), load_policy (selection policy). Values must be identifiers of at most 128 bytes. This is not a complete secret detector.

## Verification status

Static audit only. Actual migration upgrade, duplicate rejection, formatting, build, race tests and platform compatibility remain unverified. Do not mark Phase A accepted until these checks pass. Named implicit constraints and same-trace composite FK design remain open.
