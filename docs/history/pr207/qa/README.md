# PR #207 QA and release qualification

> **Historical** (dated 2026-12-14, PR #207 head `035bff08`). Kept as evidence; may not match `master`. Current docs: [map](../../../README.md).

Independent QA/QC pass over `refactor/service-modules` (PR #207). Every document is bound to one verified revision and says which evidence must be re-run if the source changes.

| # | Document | Purpose |
|---|---|---|
| 1 | [Test strategy](01-test-strategy.md) | scope, levels, evidence classes, entry and exit criteria |
| 2 | [Test case inventory](02-test-case-inventory.md) | every automated case by group A to I with its status |
| 3 | [Traceability matrix](03-traceability-matrix.md) | requirement to test to evidence |
| 4 | [AgentMock stress and fault injection](04-agentmock-stress-report.md) | 230 stress iterations and the three races they found |
| 5 | [Native acceptance](05-native-acceptance-report.md) | five real tasks through Claude and Codex |
| 6 | [Defect register](06-defect-register.md) | defects, severity, fix, regression |
| 7 | [Product value assessment](07-product-value-assessment.md) | what the evidence does and does not prove |
| 8 | [Database and core integrity](08-database-core-integrity.md) | schema, migration, invariants |
| 9 | [Packaging verification](09-packaging-verification.md) | macOS Apple Silicon bundle |
| 10 | [Release readiness](10-release-readiness.md) | the six independent verdicts |

Evidence labels used everywhere: **mock** (AgentMock replaces only the external harness), **integration** (real SQLite, workflow, MCP and workspace code), **native** (authenticated Claude or Codex run through Antra), **build** (compile, vet, package). A result is never reported from a class that was not run.

The native lab (repository, hidden tests, knowledge pack, data directory, run evidence) lives outside this repository on the QA machine. This repository holds the harness that seeds and drives it: `app/tests/native`.
