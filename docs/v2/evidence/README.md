# Evidence

Dated audits, acceptance reports, build records and approved designs. Each describes the state at its date, and later ADRs or code may have superseded it. Read one only when a current document links to it or a claim needs its source. The current architecture is in [the system baseline](../../architecture/system-baseline.md), and the decisions are in [decisions.md](../decisions.md).

## Native runs and acceptance

| Document | What it proves |
|---|---|
| [native-capability-evidence.md](native-capability-evidence.md), [claude-native-evidence.md](claude-native-evidence.md) | Native CLI capabilities that the design relies on (2026-11-26) |
| [AEP-07-attempt-15-16-audit.md](AEP-07-attempt-15-16-audit.md) | AEP-07 attempts 15 and 16: usage gaps of resumed Claude turns |
| [AEP-08-attempt-2-report.md](AEP-08-attempt-2-report.md), [aep-08-attempt-2-remediation.md](aep-08-attempt-2-remediation.md), [AEP-08-attempt-3-audit.md](AEP-08-attempt-3-audit.md) | AEP-08 native smoke test, its remediation and final audit |
| [m1-acceptance-test-report.md](m1-acceptance-test-report.md), [m1-acceptance-followup-checklist.md](m1-acceptance-followup-checklist.md) | Independent M1 acceptance test and retest checklist |
| [m1-final-acceptance-2026-12-09.md](m1-final-acceptance-2026-12-09.md), [native-milestone-audit-2026-12-09.md](native-milestone-audit-2026-12-09.md) | M1 final native acceptance and milestone audit |
| [m1-native-acceptance-2026-12-10.md](m1-native-acceptance-2026-12-10.md) | Native exercises P2 to P6 by the delegated Lead |
| [integration-acceptance-pr147.md](integration-acceptance-pr147.md), [pr83-acceptance.md](pr83-acceptance.md), [pr83-final-audit.md](pr83-final-audit.md) | Acceptance of PR #147 and PR #83 |
| [pr207-hardening.md](pr207-hardening.md) | PR #207 hardening: findings, application test with scripted agents and the upgrade check (2026-12-13) |
| [objective-takeover-report.md](objective-takeover-report.md) | Final report of the engineering takeover: objective model, coverage per issue, checks, disk recovery, the Owner's acceptance steps and knowledge compliance (2026-12-27) |
| [m1-overnight-validation.md](m1-overnight-validation.md) | Real Claude and Codex agents through the pipeline in an isolated instance: Direct Chat, review rounds, Stop then Continue, restart mid-work, acceptance; CONDITIONAL GO (2026-12-24) |

## Efficiency, usage and performance

| Document | What it measures |
|---|---|
| [efficiency-m0-audit.md](efficiency-m0-audit.md) | M0 baseline of turns, tokens and time (#139) |
| [m0.1-usage-reliability.md](m0.1-usage-reliability.md) | Usage measurement reliability (#125) |
| [efficiency-reliability-observability.md](efficiency-reliability-observability.md), [m1-context-efficiency-and-tracer.md](m1-context-efficiency-and-tracer.md) | Context efficiency and the Execution Tracer |
| [context-efficiency-audit.md](context-efficiency-audit.md) | Antra's share of an agent chat's initial context, before and after knowledge on demand (static; native runs pending, 2026-12-17) |
| [context-benchmark-after.md](context-benchmark-after.md), [context-benchmark-after.json](context-benchmark-after.json) | AEP-9: the context benchmark after Project Memory and Repository Intelligence, compared with the AEP-2 baseline, targets missed included (2026-12-27) |
| [m1-final-hardening-2026-12-18.md](m1-final-hardening-2026-12-18.md) | M1 final audit, fixes, demo script, pre-demo checklist, known limitations and M2 readiness (2026-12-18) |
| [runtime-optimization-plan.md](runtime-optimization-plan.md), [m1-runtime-efficiency.md](m1-runtime-efficiency.md), [performance-engineering.md](performance-engineering.md) | Runtime optimization plan, results and performance report |
| [aep-28-usage-accounting-2026-12-12.md](aep-28-usage-accounting-2026-12-12.md) | AEP-28 token totals reconciled with native evidence; per-request Claude output and Codex request evidence |
| [m2-readiness-audit-2026-12-12.md](m2-readiness-audit-2026-12-12.md) | Runtime stability and M2 (#192 to #197) extensibility readiness matrix |
| [architecture-consolidation-audit-2026-12-12.md](architecture-consolidation-audit-2026-12-12.md) | Phase A audit of the SQLite consolidation (38 tables to 22 to 23) and the service module structure; stops at the architecture review gate |
| [database-audit-2026-12-12.md](database-audit-2026-12-12.md) | Read-only audit of the SQLite and DuckDB databases (superseded by the SQLite architecture document) |
| [m1-audit-2026-12-12.md](m1-audit-2026-12-12.md) | M1 final audit: requirement traceability, findings, native validation plan, budget and acceptance gates (for review; nothing implemented) |
| [benchmark-readiness.md](benchmark-readiness.md), [experiment-2-readiness.md](experiment-2-readiness.md) | Benchmark preparation (not run) |
| [bootstrap-manifest-first-developer-go.txt](bootstrap-manifest-first-developer-go.txt), [bootstrap-payload-audit-2026-12-04.json](bootstrap-payload-audit-2026-12-04.json) | Raw bootstrap payload samples |

## Hardening and stabilization

| Document | Scope |
|---|---|
| [m1-runtime-hardening.md](m1-runtime-hardening.md), [m1-final-hardening-evidence.md](m1-final-hardening-evidence.md) | M1 runtime hardening and its evidence index |
| [stabilization-f01-f08-report.md](stabilization-f01-f08-report.md), [stabilization-qa.md](stabilization-qa.md), [stabilization-evidence/](stabilization-evidence) | Findings F01 to F08 and the stabilization checkpoint |
| [m1-benchmark-hardening-report.md](m1-benchmark-hardening-report.md) | Fixes driven by the native-vs-antra benchmark (#185 to #191) |

## Designs and build records

| Document | Subject |
|---|---|
| [charter-2026-11-26.md](charter-2026-11-26.md) | The original V2 charter; principles carried into AGENTS.md |
| [progress-checkpoint-2026-11-26.md](progress-checkpoint-2026-11-26.md) | The consolidation checkpoint that opened V2: architecture, milestones and verified native capabilities at that date |
| [ACP_INTEGRATION.md](ACP_INTEGRATION.md) | Decision to use the upstream ACP adapters for Chat |
| [execution-tracer-design.md](execution-tracer-design.md) | Approved Execution Tracer UI direction |
| [delivery-management-handoff.md](delivery-management-handoff.md) | Delivery Management as built (PR #83) |
| [human-agent-collaboration-handoff.md](human-agent-collaboration-handoff.md) | Issue conversation and steering as built (PR #83) |
| [m1-team-agent-identity.md](m1-team-agent-identity.md) | Team agent identity refactor (PR #79) |
| [acceptance-criteria-removal.md](acceptance-criteria-removal.md) | Contract after Acceptance Criteria were removed (#188) |
| [proposals/crash-process-containment.md](proposals/crash-process-containment.md) | Watcher process for native processes of a crashed app (implemented) |
| [proposals/engineering-knowledge-efficiency-proposals.md](proposals/engineering-knowledge-efficiency-proposals.md) | Proposals for the knowledge pack (not applied) |
| [audits/](audits) | PR #82 engineering-knowledge audit and feedback |
