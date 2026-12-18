# Antra Live Team — implementation contract

Design reference: https://antra-m4-design-review.notablelace5.chatgpt.site (simulation, not production source).

## UI preservation
Treat master as the source of truth for existing New Issue, Chat, Tracer, Session Monitor, Code Review, Delivery, settings and navigation. Reuse components and design tokens; add only necessary entry points. Capture baseline screenshots and regression tests before changes. No wholesale playground transplant or fake production data.

## New capabilities
- Objectives: submit once, track outcome and linked work, pause/stop/resume safely.
- Lead: classify risk, delegate, coordinate dependencies, recover from blockers, escalate only when authority or policy requires it. Simple tasks may bypass Lead.
- Live Team: real runtime events, agent status, decision summaries, tool activity, handoffs, evidence, timeline and owner approvals. Do not expose private chain of thought or fabricate events.
- Workflow: parallel independent work, shared developer/reviewer worktree with safe write ownership, bounded review/fix loops, durable recovery, delivery through existing mechanisms.
- Context & Cost: actual per-agent usage, cache, latency, budget and unknown-cost handling; reuse observability.
- GitHub/Jira sync: configure project scope, preview/select/import external issues, manual refresh and optional incremental polling; stable external identity, idempotent upsert, pagination, retry/backoff, conflict visibility, source links and sync status. Inbound-only by default; outbound changes require explicit owner authorization. Never auto-start imported issues. Preserve local execution and conversation state. Reuse existing auth and issue UI; keep secrets out of logs.

## Delivery and validation
One PR against master. Inspect existing M1–M4 roadmap and reconcile scope before coding; report gaps rather than silently redefining milestones. Keep existing schema/module boundaries; justify migrations and test upgrade with real-shaped fixtures. No unrelated refactors. Implement real bindings and runtime integration, not scripted simulation. Run unit, integration, race, frontend regression, agentmock repeated recovery tests, native Claude/Codex acceptance where available, real scoped GitHub/Jira sync and macOS Wails packaging. Report exact commands, results, head SHA, missing credentials and unverified paths. Do not merge. All changes and evidence stay on this branch.
