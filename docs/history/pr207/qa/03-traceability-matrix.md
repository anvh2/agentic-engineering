# 3. Requirement-to-test traceability matrix

> **Historical** (dated 2026-12-14, PR #207 head `035bff08`). Kept as evidence; may not match `master`. Current docs: [map](../../../README.md).

Revision verified: `035bff08199a2ca92a49149083bfc189f43a6c7a`. Requirements come from the Owner Decision Baseline ([owner-baseline-pr207.md](../owner-baseline.md)), the review register and the QA brief. Test names refer to the [inventory](02-test-case-inventory.md). Native column: T1 to T5 in the [native report](05-native-acceptance-report.md). All listed automated tests PASSED on the revision above.

| Req | Requirement | Automated evidence | Stress or native | Status |
|---|---|---|---|---|
| A1 | Approved 22-table schema is the only business schema | `TestCleanInstallHasExactlyTheBusinessTables`, `TestTheTargetSchemaIsConsistent`, `TestEveryModelRoundTripsThroughTheTargetSchema` | | PASSED |
| A2 | Schema rejects invalid states (FKs, enums, uniqueness) | `TestTheTargetSchemaRejectsWhatTheBaselineForbids`, `TestForeignKeysEnforced` | invariants S-1 to S-3 | PASSED |
| A3 | Migration is all or nothing and crash-safe | `TestUpgradeIsAllOrNothing`, `TestUpgradeSurvivesAProcessThatDiesBeforeCommit` | | PASSED |
| A4 | Ledger and checksum tamper refused | `TestChangedAppliedMigrationIsRefused`, `TestOpenRefusesMissingMigrationLedgerEntry`, `TestNewerSchemaIsRefused` | | PASSED |
| A5 | Legacy rows removed by 057 are reported and backed up | `TestUpgradeRemovesPreExecutionHistoryAndReportsIt`, `TestVerifyBackupRefusesASnapshotWithOtherRows` | | PASSED |
| A6 | Version CAS on writes | `TestSaveExecutionWritesNothingWhenTheVersionIsStale`, `TestIssueUpdateChecksTheVersionAndTheTransitionTable` | | PASSED |
| B1 | Issue to execution is 1:N; start fresh cancels the old one | `TestStartFreshCancelsTheOldExecutionAndItsAttemptsInOneTransaction`, `TestStartFreshReplacesTheActiveExecutionOnlyAfterTheOldOneIsTerminal`, `TestFreshStartContinuesAnExhaustedIssue` | S-1 | PASSED |
| B2 | Repeated start request runs once | `TestRepeatedStartRequestRunsOnce` | S-1 (start replay) | PASSED |
| B3 | Retry is a new attempt; attempts are capped | `TestFreshStartTotalsOnlyTheCurrentAttempt` | S-1 (exhausted attempts) | PASSED |
| B4 | Review loop with changed content; no-progress detection | `TestE2E07ReviewFindsDefectAndRevisionIsAutonomous` | S-1 (rework rounds); T1 natural change request | PASSED |
| B5 | Acceptance marks the issue done and settles the execution | `TestKeepIsolatedAcceptanceMarksTheIssueDoneAndRecordsTheDelivery`, `TestPlainAcceptStillWorksWithoutAPlan` | | PASSED (native acceptance left to the Owner) |
| B6 | A fresh start refuses a dirty checkout and a surviving process | `TestFreshStartRefusesADirtyCurrentCheckout`, `TestFreshStartWaitsForASurvivingProcess` | | PASSED |
| C1 | Mailbox, handoff and review are scoped, ordered and idempotent | `TestSendIsIdempotentAndConflictsOnDifferentContent`, `TestReadMessagesScopeOrderCursorAndPaging`, `TestReviewerReplayDoesNotDuplicateVerdictOrMessage`, `TestMailboxHandoffAndReviewsAreScopedToTheExecution` | S-3 isolation | PASSED |
| C2 | Both harnesses act as developer and reviewer | `TestNativeM1CodexImplementationClaudeReview`, `TestNativeM1ClaudeImplementationCodexReview` (mock-backed) | T1 to T5 (native, both roles) | PASSED |
| C3 | Agent identity cannot be forged; credentials never in handoff | `TestRejectsForgedIdentityAndInvalidArguments`, `TestAHandoffCarriesNoCredential` | | PASSED |
| D1 | Stop is safe at any moment | `TestStopRightAfterStartDoesNotRaceTheWorker` | S-2 (double stop); D-1, D-2 fixed | PASSED |
| D2 | Restart mid-turn stops the execution with the shutdown cause, keeps the work | `TestAbruptTerminationRecovery`, `TestRestoreInterruptsAnInFlightExecutionAndRetainsWorkspaceReferences` | S-2 (restart), T5 | PASSED |
| D3 | Provider and native faults are classified and explained | `TestE2E14NativeFaults`, `TestProviderLimited`, `TestCollaborationFailureClassification` | S-2 (rate limit, spawn error); T1 (real usage limit) | PASSED |
| D4 | Retry after reviewer failure re-runs only the reviewer | `TestContinuationFailureBeforeAnyTurnKeepsReviewRounds` | S-2; T1 | PASSED |
| D5 | Concurrent executions do not interfere | `TestE2E11ConcurrentExecutions` | S-3 (120 issues) | PASSED |
| D6 | No race, leak or deadlock | `go test -race ./...` | all stress groups under `-race` | PASSED |
| E1 | Isolated worktrees; the canonical checkout is untouched | `TestCreateKeepsWorktreesOutOfTheCanonicalStatusWithoutTrackedChanges`, `TestAnExecutionInReviewHoldsNoWorktreeLease` | T1 to T5 canonical clean | PASSED |
| E2 | Delivery by patch, branch or pull request; refuses unreviewed plans | `TestExportPatchesDeliversAfterAcceptanceWithoutTouchingTheCheckouts`, `TestLocalCommitsDeliverDedicatedBranchesPerRepository`, `TestAPlanTheDirectorDidNotReviewIsRefused`, `TestRemoteDeliveryWithoutAUsableRemoteIsRefusedAndAcceptsNothing` | | PASSED (hermetic only) |
| E3 | Delivery resumes after a restart | `TestDeliveryResumesAfterARestartAndHistorySurvivesAFreshAttempt` | | PASSED |
| F1 | One usage row per turn and model; unknown cost never a number | `TestSaveUsageKeepsTheFirstReportOfATurn`, `TestUsageRecordedOnceWithUnknownsPreserved` | invariants S-1 to S-3 | PASSED |
| F2 | Partial usage kept for interrupted, failed and lost turns | `TestInterruptedTurnKeepsPartialUsage`, `TestFailedTurnKeepsPartialUsage`, `TestLostStreamKeepsPartialUsage`, recovery usage tests | T5 interrupted turn kept tokens and cost | PASSED |
| F3 | Hard budget stops before the next turn and resumes after a raise | `TestHardBudgetStopsBeforeTheNextTurnAndResumesAfterARaise`, `TestDecideBudgetPolicy` | S-2 (hard budget) | PASSED (mock only) |
| G1 | Public errors expose only catalog messages | `TestPublicErrorExposesOnlyCatalogMessages` | | PASSED |
| G2 | Frontend typechecks, builds and passes its tests | | FE-1 to FE-3 | PASSED |
| G3 | Dashboard readable by a human | | Owner review | UNVERIFIED |
| H1 | MCP boundary, principal and revocation | `TestHTTPBoundary`, `TestProtocolAndPrincipal`, `TestErrorsRedactedAndRevocationRechecked`, `TestRealSocketAuthenticationSingleFlightAndRevocation` | | PASSED |
| H2 | Secrets redacted in logs and inventories | `TestRedactLine`, `TestClaudeMCPInventoryRedactsConfiguration`, `TestCodexRedactsTokenAndChecksIdentity` | | PASSED |
| H3 | Path escape, symlink and archive traversal refused | `TestSafeRelativePathRejectsEscapesAndGitMetadata`, `TestArchiveEntriesCannotEscapeTheInstallDirectory`, `TestStableKnowledgeRefreshDoesNotFollowReplacedDocumentSymlink` | | PASSED |
| H4 | Native permissions are never bypassed | `TestClaudeArgumentsPreserveNativePermissions` | | PASSED |
| I1 | Package builds from the revision and launches | | P-1 to P-3 | PASSED |
| I2 | Package is signed for distribution | | P-4 | FAILED (D-7) |
| I3 | Existing user database opens in the packaged app | upgrade tests | | UNVERIFIED in the package |
