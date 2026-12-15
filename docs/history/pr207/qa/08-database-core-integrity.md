# 8. Database and core integrity assessment

> **Historical** (dated 2026-12-14, PR #207 head `035bff08`). Kept as evidence; may not match `master`. Current docs: [map](../../../README.md).

Revision verified: `035bff08199a2ca92a49149083bfc189f43a6c7a`. Evidence: **integration** and **mock**. The Owner's real database was not opened or changed.

## Verdict: GO

## What was verified

| Property | Evidence |
|---|---|
| Fresh install creates exactly the approved 22 business tables | `TestCleanInstallHasExactlyTheBusinessTables`, `TestUpgradeFromV43HasExactlyTheBusinessTables`, `TestTheTargetSchemaIsConsistent` |
| Every model round-trips through the schema; the schema rejects what the baseline forbids | `TestEveryModelRoundTripsThroughTheTargetSchema`, `TestTheTargetSchemaRejectsWhatTheBaselineForbids` |
| Foreign keys are enforced | `TestForeignKeysEnforced`; `foreign_key_check` after every stress scenario |
| Upgrade from released schemas keeps work and history | `TestUpgradeFromV37KeepsWorkAndItsHistory`, `TestMigrationFromReleasedSchema`, `TestRemoveTasksMigrationKeepsExecutionHistory`, `TestRuntimeMigrationKeepsGenerationsConversationsAndUsage` |
| Upgrade is all or nothing, also when the process dies before commit | `TestUpgradeIsAllOrNothing`, `TestUpgradeSurvivesAProcessThatDiesBeforeCommit`, `TestDeliveryUpgradeSurvivesAProcessThatDiesBeforeCommit` |
| Legacy rows removed by migration 057 are reported, backed up and verifiable | `TestUpgradeRemovesPreExecutionHistoryAndReportsIt`, `TestVerifyBackupRefusesASnapshotWithOtherRows`, `TestNewDatabaseHasNoBackupOrReport` |
| Migration ledger and checksums are protected | `TestChangedAppliedMigrationIsRefused`, `TestOpenRefusesMissingMigrationLedgerEntry`, `TestSchemaMissingPartOfItsHistoryIsRefused`, `TestNewerSchemaIsRefused` |
| Repair of a half-migrated database never loses data | `TestRepairOfTheFirstIssueConversationMigrationKeepsDataAndAttribution`, `TestRepairKeepsTheFirstVersionTableWhenARowCannotBeCarried`, `TestRepairLeavesAHealthyDatabaseUnchanged` |
| Version compare-and-swap (stale writes change nothing) | `TestSaveExecutionChecksTheVersionAndMovesTheIssueWithEveryPhase`, `TestSaveExecutionWritesNothingWhenTheVersionIsStale`, `TestIssueUpdateChecksTheVersionAndTheTransitionTable` |
| Idempotent writes by key (execution events, messages, comments, operations) | the `Replay...` and `Idempotent...` tests in `internal/store/sqlite` |
| Transactions roll back on error and panic | `TestWithTransactionRollsBackAPanickingCallback`, `TestWithTransactionKeepsTheCallbackError`, `TestRefusedProjectSaveRollsBackItsRepositories` |
| Pragmas and pool configuration | `TestOpenMigratesOnceAndSetsPragmas`, `TestOpenWithConfigAppliesPoolAndBusyTimeout` |
| Concurrent readers and writers | `TestStoreSurvivesConcurrentReadersAndWriters` (8 writers x 40 writes, 8 readers) |
| Crash recovery of in-flight executions | `tests/recovery`: `TestAbruptTerminationRecovery`, `TestRestoreInterruptsAnInFlightExecutionAndRetainsWorkspaceReferences`, usage recovery tests |
| Invariants after 230 stress iterations and 364 executions | `execfixture.CheckInvariants`: no violation |
| Native QA database after five tasks, one restart and one provider failure: `integrity_check` ok, `foreign_key_check` empty (read-only) | native |
| Native: two real databases (the QA runtime and the packaged app) opened, migrated (57 migrations) and passed `integrity_check` | native runs; packaged smoke |

## Gaps

- No upgrade test against a database of production size or age; all upgrade tests use synthetic released-schema fixtures. Migration 057 deletes legacy rows by design; the Owner decides when to run it on the real database, after taking the backup it creates.
- DuckDB telemetry is covered by package and integration tests; the stress invariants cover SQLite only.
- Disk-full and filesystem-error injection were not run.
- A single process owns the database (`runtime.lock`); multi-process access was not tested.
