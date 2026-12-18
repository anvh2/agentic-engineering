# Execution Tracer — approved UI direction

> **Historical** (dated 2026-12-02). Kept as evidence; may not match `master`. Current docs: [map](../../README.md).

Owner decision, 2026-12-02. UI direction approved; implementation and storage schema remain to be validated.

## Navigation and interaction

- Insights owns the Execution Tracer. Issue Detail provides a View trace entry point resolving the issue, execution and attempt in Insights.
- Preserve the existing PR82 desktop shell, neutral dark theme and shared design tokens. No new playground or redesign is required.
- Budget summary, elapsed time, token usage and agent turns remain visible above the trace.
- Expandable step tree with aligned waterfall, duration and usage columns; search, expand/collapse and attempt selection.
- Resizable span inspector on desktop: Overview, Context, Events and Raw. Views: Trace, Context, Usage and Compare. Empty states for missing telemetry or comparison attempts.
- Scope: AE-managed executions only. External CLI monitoring is deferred.

## Telemetry and storage direction

Use OpenTelemetry-compatible instrumentation and native harness observations. Capture preparation, context construction (DNA, roles, standards, skills, knowledge, project and issue context), session lifecycle, observed model responses, tools, MCP, investigation, implementation, testing, review, revision, verification and delivery. Distinguish observed from inferred operations and unavailable telemetry.

DuckDB is the intended embedded analytical store, subject to packaging, resource and recovery validation. SQLite remains authoritative for business state and existing budget enforcement. Avoid duplicate authoritative usage ledgers.

First define a storage-neutral read contract for execution summaries, attempts, span trees, span details, context components, usage breakdowns and comparisons. Use stable business IDs, trace/span IDs, parent relationships, timestamps, provenance and nullable usage/cost. Keep schema versioning and units explicit. Do not attribute model charges to local context loading or tools without evidence. Distinguish estimated API cost from subscription quota and incomplete coverage.

Use versioned JSON fixtures through a development/test-only adapter before implementing DuckDB. Fixtures must never appear as real production telemetry or silently replace missing data. The production adapter must return real data or an honest empty/unavailable state. Keep UI and service contracts independent of JSON and DuckDB. Validate the same read contract against both adapters when DuckDB is introduced. The JSON fixture is not a production database or a durability guarantee.

No runtime implementation, schema migration or production mock data is authorized by this design note alone. Exact schema, interface names, ingestion and retention policies remain implementation decisions.
