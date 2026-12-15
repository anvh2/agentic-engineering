# 2. Complete test case inventory

> **Historical** (dated 2026-12-14, PR #207 head `035bff08`). Kept as evidence; may not match `master`. Current docs: [map](../../../README.md).

Revision verified: `035bff08199a2ca92a49149083bfc189f43a6c7a` (branch `refactor/service-modules`). Status is from one `go test -race -count=1 -json ./...` run on that revision, 2026-12-14. Every case is a Go test function, identified by package and name; its preconditions are its fixture, its steps and expected result are its body, and its evidence is the pass record of that run. A passing status is never carried over to a revision other than the one above.

## Additional cases outside the default run

| ID | Group | Case | Method | Status | Evidence |
|---|---|---|---|---|---|
| S-1 | B | Core lifecycle, 100 iterations (approve and accept, rework rounds, stop and retry, failure and retry, start replay, exhausted attempts then fresh start, comment replay) | mock, `-tags stress -race` | PASSED | [stress report](04-agentmock-stress-report.md) |
| S-2 | D | Failure and recovery, 100 iterations (spawn error, rate limit, interruption, tool failure, reviewer error and reviewer-only retry, no verdict, restart mid-turn, double stop, hard budget and resume, duplicate and reordered events, empty response) | mock, `-tags stress -race` | PASSED | stress report |
| S-3 | D | Concurrent randomized, 30 iterations of 4 issues with random response queues | mock, `-tags stress -race` | PASSED | stress report |
| S-4 | A | Store under 8 concurrent writers and 8 readers | integration, `-tags stress -race` | PASSED | stress report |
| S-5 | D | Stop immediately after start, 30 iterations (regression for D-1) | integration, `-race` | PASSED | `app/tests/execution/stop_after_start_test.go` |
| N-1 to N-5 | B, D | Native tasks T1 to T5 | native | PASSED (see report for T1, T4 notes) | [native report](05-native-acceptance-report.md) |
| FE-1 | G | Frontend typecheck | build | PASSED | `npm run typecheck` |
| FE-2 | G | Frontend production build | build | PASSED | `npm run build` |
| FE-3 | G | Frontend tests, 22 | integration | PASSED | `npm test` |
| P-1 | I | `wails build` darwin/arm64 from the exact revision | build | PASSED | [packaging](09-packaging-verification.md) |
| P-2 | I | Packaged binary starts, migrates, stamps its revision, shuts down on SIGTERM | package | PASSED | packaging |
| P-3 | I | Packaged app launched through LaunchServices opens one window | package | PASSED | packaging |
| P-4 | I | Bundle passes strict code-signature verification | package | FAILED | defect D-8 |
| UI-1 | G | Scripted UI flows in `app/tests/ui` | native UI | NOT RUN | need a live window and DevTools |
| K-1 | C | Three knowledge tests that read the real engineering-knowledge checkout | integration | NOT RUN (skipped by precondition) | listed below |
| X-1 | D | Fake Claude helper process test | integration | NOT RUN (skipped, helper-only test) | listed below |

## Summary by group

| Group | Name | Tests | Passed | Failed | Not run |
|---|---|---|---|---|---|
| A | Database & Data Integrity | 95 | 95 | 0 | 0 |
| B | Issue & Execution Lifecycle | 129 | 129 | 0 | 0 |
| C | Agent Collaboration | 98 | 95 | 0 | 3 |
| D | Runtime Reliability & Fault Injection | 186 | 185 | 0 | 1 |
| E | Workspace & Delivery | 43 | 43 | 0 | 0 |
| F | Usage, Cost & Budget | 79 | 79 | 0 | 0 |
| G | UX & Observability | 5 | 5 | 0 | 0 |
| H | Security & Authorization | 23 | 23 | 0 | 0 |
| I | Packaging & App Lifecycle | 24 | 24 | 0 | 0 |
| | **Total** | **682** | **678** | **0** | **4** |

Subtests executed in addition: 392. Packages: 41 passed, 0 failed, 32 without test files.

## A. Database & Data Integrity

| Package | Test | Subtests | Status |
|---|---|---|---|
| internal/external/agent | TestLeanClaudeLoadsCollaborationSchemasUpFront |  | PASSED |
| internal/external/agent | TestRequestLedgerClassifiesCacheStatePerRequest |  | PASSED |
| internal/external/agent | TestRequestLedgerCorrelatesDelayedResultAfterEviction |  | PASSED |
| internal/external/agent | TestRequestLedgerCorrelatesToolCallsWithTheirResults |  | PASSED |
| internal/external/agent | TestRequestLedgerIgnoresWhatItCannotAttribute |  | PASSED |
| internal/external/agent | TestRequestLedgerLargeStreamKeepsMemoryBounded |  | PASSED |
| internal/external/agent | TestRequestLedgerMergesPartialRequestUpdates |  | PASSED |
| internal/external/agent | TestRequestLedgerRejectsReplayBeyondRecentWindow |  | PASSED |
| internal/store | TestEventWriterBackpressuresAndFlushesOnTimer |  | PASSED |
| internal/store | TestEventWriterThresholdBarrierAndFailure |  | PASSED |
| internal/store/duckdb | TestApplyMigrationsRejectsNilConnection |  | PASSED |
| internal/store/duckdb | TestMigrationsAreVersioned |  | PASSED |
| internal/store/sqlite | TestATurnCannotUseAnAttemptOfAnotherExecution |  | PASSED |
| internal/store/sqlite | TestATurnRunsOnceFinishesOnceAndLeavesNoLivePrincipal |  | PASSED |
| internal/store/sqlite | TestAgentActivityCountsEveryTurnOfAnAgentsParticipants |  | PASSED |
| internal/store/sqlite | TestAgentCannotLeaveOrBeDeletedWhileAnExecutionRuns |  | PASSED |
| internal/store/sqlite | TestAgentUsernamesAreUnique |  | PASSED |
| internal/store/sqlite | TestAgentsKeepEffortAndMetadataAcrossUpdates |  | PASSED |
| internal/store/sqlite | TestBindRunsOnTheGivenConnection |  | PASSED |
| internal/store/sqlite | TestChangeRepositoryEnforcesTheTransitionTableAndExpectedState | 3 | PASSED |
| internal/store/sqlite | TestChangedAppliedMigrationIsRefused |  | PASSED |
| internal/store/sqlite | TestCleanInstallHasExactlyTheBusinessTables |  | PASSED |
| internal/store/sqlite | TestConversationMetadataKeepsTheLatestSession |  | PASSED |
| internal/store/sqlite | TestDeactivatedAgentsListSeparatelyAndStayInactiveWhenSavedAgain |  | PASSED |
| internal/store/sqlite | TestDeliveryUpgradeSurvivesAProcessThatDiesBeforeCommit |  | PASSED |
| internal/store/sqlite | TestDoneIssueStaysDoneWhileAnExecutionIsUnsettled |  | PASSED |
| internal/store/sqlite | TestEnsureConversationIsOnePerScopeAndRefusesMissingTargets |  | PASSED |
| internal/store/sqlite | TestExecutionEventsReplayIdempotentlyAndRefuseAChangedReplay |  | PASSED |
| internal/store/sqlite | TestForeignKeysEnforced |  | PASSED |
| internal/store/sqlite | TestHistoryAndProjectQueries |  | PASSED |
| internal/store/sqlite | TestIssueBecomesDoneOnlyWhenEveryRepositoryCompletes |  | PASSED |
| internal/store/sqlite | TestIssueCommentsReplayByKeyAndRejectAChangedBody |  | PASSED |
| internal/store/sqlite | TestIssueRefusesUnknownAssigneesAndProjects |  | PASSED |
| internal/store/sqlite | TestIssueUpdateChecksTheVersionAndTheTransitionTable |  | PASSED |
| internal/store/sqlite | TestIssuesGetPerProjectKeysAndACreatedActivity |  | PASSED |
| internal/store/sqlite | TestKnowledgeDraftsAndPublishedDocumentsAreStoredApart |  | PASSED |
| internal/store/sqlite | TestMailboxHandoffAndReviewsAreScopedToTheExecution |  | PASSED |
| internal/store/sqlite | TestManualCompletionRecordsTheReasonAndBlocksActiveExecutions |  | PASSED |
| internal/store/sqlite | TestMigrationFromReleasedSchema |  | PASSED |
| internal/store/sqlite | TestNewDatabaseHasNoBackupOrReport |  | PASSED |
| internal/store/sqlite | TestNewerSchemaIsRefused |  | PASSED |
| internal/store/sqlite | TestOpenMigratesOnceAndSetsPragmas |  | PASSED |
| internal/store/sqlite | TestOpenRefusesMissingMigrationLedgerEntry |  | PASSED |
| internal/store/sqlite | TestOpenWithConfigAppliesPoolAndBusyTimeout |  | PASSED |
| internal/store/sqlite | TestOpenWithInvalidConfigFailsBeforeCreatingDatabase |  | PASSED |
| internal/store/sqlite | TestOperationsAreIdempotentAndKeepTheirFirstIntent |  | PASSED |
| internal/store/sqlite | TestPlannedDeliveriesAreInertUntilAcceptance |  | PASSED |
| internal/store/sqlite | TestProjectKeyIsUniqueAndAMissingProjectIsReported |  | PASSED |
| internal/store/sqlite | TestProjectsShareRepositoriesAndKeepTheirTypedMetadata |  | PASSED |
| internal/store/sqlite | TestRecentExecutionEventsReturnTheNewestInOrder |  | PASSED |
| internal/store/sqlite | TestRefusedProjectSaveRollsBackItsRepositories |  | PASSED |
| internal/store/sqlite | TestRemoveTasksMigrationKeepsExecutionHistory |  | PASSED |
| internal/store/sqlite | TestRepairKeepsTheFirstVersionTableWhenARowCannotBeCarried |  | PASSED |
| internal/store/sqlite | TestRepairLeavesAHealthyDatabaseUnchanged |  | PASSED |
| internal/store/sqlite | TestRepairOfTheFirstIssueConversationMigrationKeepsDataAndAttribution |  | PASSED |
| internal/store/sqlite | TestRetriesAreBoundToTheRepositoryVersion |  | PASSED |
| internal/store/sqlite | TestRoleSkillExclusionsAreReplacedPerRoleAndHarness |  | PASSED |
| internal/store/sqlite | TestRoleSyncAddsUpdatesRetiresAndReportsConflicts |  | PASSED |
| internal/store/sqlite | TestRolesRefuseNamesThatDifferOnlyInCase |  | PASSED |
| internal/store/sqlite | TestRuntimeConsolidationRefusesToLoseData | 7 | PASSED |
| internal/store/sqlite | TestSaveExecutionChecksTheVersionAndMovesTheIssueWithEveryPhase |  | PASSED |
| internal/store/sqlite | TestSaveExecutionWritesNothingWhenTheVersionIsStale |  | PASSED |
| internal/store/sqlite | TestSaveMessageReplaysByKeyAndRefusesAChangedChecksum |  | PASSED |
| internal/store/sqlite | TestSaveParticipantsFreezesTheContextAndKeepsTheMailboxCursorOnReplay |  | PASSED |
| internal/store/sqlite | TestSaveParticipantsRefusesAnUnknownAgentAndRollsBackTheBatch |  | PASSED |
| internal/store/sqlite | TestSavingTheKnowledgeSourceSyncsRolesInOneTransaction |  | PASSED |
| internal/store/sqlite | TestSchemaMissingPartOfItsHistoryIsRefused |  | PASSED |
| internal/store/sqlite | TestSelectedProjectBecomesNullWhenItsProjectIsRemoved |  | PASSED |
| internal/store/sqlite | TestSessionsRetireOnlyWhenIdleAndCloseWhenTheExecutionSettles |  | PASSED |
| internal/store/sqlite | TestSettingsStartWithDefaultsAndPersistTypedMetadataAcrossReopen |  | PASSED |
| internal/store/sqlite | TestStartExecutionCreatesTheFirstAttemptTheIssueConversationAndMovesTheIssue |  | PASSED |
| internal/store/sqlite | TestStartFreshCancelsTheOldExecutionAndItsAttemptsInOneTransaction |  | PASSED |
| internal/store/sqlite | TestUnreferencedAgentsCanBeDeleted |  | PASSED |
| internal/store/sqlite | TestUpdateSettingsKeepsASingleRowAndRollsBackARefusedChange |  | PASSED |
| internal/store/sqlite | TestUpgradeEndsDeliveryAtTheDraftPullRequest |  | PASSED |
| internal/store/sqlite | TestUpgradeFromV37KeepsWorkAndItsHistory |  | PASSED |
| internal/store/sqlite | TestUpgradeFromV43HasExactlyTheBusinessTables |  | PASSED |
| internal/store/sqlite | TestUpgradeGivesProjectsAndRepositoriesAnInternalKey |  | PASSED |
| internal/store/sqlite | TestUpgradeIsAllOrNothing |  | PASSED |
| internal/store/sqlite | TestUpgradeKeepsTheOperationLedgerOnTheRepositoryDelivery |  | PASSED |
| internal/store/sqlite | TestUpgradeMovesTheAgentEffortOutOfItsProfileCopy |  | PASSED |
| internal/store/sqlite | TestUpgradeRemovesPreExecutionHistoryAndReportsIt |  | PASSED |
| internal/store/sqlite | TestUpgradeStoresTheHarnessAsAnEnum |  | PASSED |
| internal/store/sqlite | TestUpgradeSurvivesAProcessThatDiesBeforeCommit |  | PASSED |
| internal/store/sqlite | TestVerifyBackupRefusesASnapshotWithOtherRows |  | PASSED |
| internal/store/sqlite | TestWithTransactionKeepsTheCallbackError |  | PASSED |
| internal/store/sqlite | TestWithTransactionRollsBackAPanickingCallback |  | PASSED |
| tests/agent | TestClaudeMockObserverRoundTrip |  | PASSED |
| tests/agent | TestCodexMockObserverRoundTrip |  | PASSED |
| tests/execution | TestRuntimeProvidesTheObjectiveTaskAndMessagesWithoutAgentRoundTrips |  | PASSED |
| tests/store | TestEveryModelRoundTripsThroughTheTargetSchema |  | PASSED |
| tests/store | TestStartFreshReplacesTheActiveExecutionOnlyAfterTheOldOneIsTerminal |  | PASSED |
| tests/store | TestStreamingLoadKeepsEveryEventInOrder |  | PASSED |
| tests/store | TestTheTargetSchemaIsConsistent |  | PASSED |
| tests/store | TestTheTargetSchemaRejectsWhatTheBaselineForbids | 37 | PASSED |

## B. Issue & Execution Lifecycle

| Package | Test | Subtests | Status |
|---|---|---|---|
| internal/service/execution/workflow | TestPublicErrorExposesOnlyCatalogMessages | 4 | PASSED |
| internal/service/execution/workflow | TestTurnGuardRepetition | 10 | PASSED |
| internal/service/execution/workflow | TestTurnGuardTime | 11 | PASSED |
| internal/service/project | TestSaveCreatesAndUpdatesAProjectWithItsCheckouts |  | PASSED |
| internal/service/project | TestSaveRefusesANewCheckoutThatIsNotAGitRepositoryButKeepsLinkedOnes |  | PASSED |
| internal/service/project | TestSaveRefusesWhatIsNotAProject | 6 | PASSED |
| internal/service/project | TestSaveReportsAMissingAndAConflictingProject |  | PASSED |
| internal/service/work | TestCompleteManuallyWaitsForTheIssueToBeIdleAndBoundsTheReason |  | PASSED |
| internal/service/work | TestSaveCreatesAnIssueWithItsKeyAndUpdatesItThroughTheExecutionGuard |  | PASSED |
| internal/service/work | TestSaveMapsMissingRowsToNotFoundAndGuardRefusalsThrough |  | PASSED |
| internal/service/work | TestSaveRefusesInvalidIssuesBeforeTouchingTheStore |  | PASSED |
| tests/core | TestClaudeSessionTotalsAreChargedPerTurn |  | PASSED |
| tests/core | TestCodexCumulativeRegressionIsNotReportedAsComplete |  | PASSED |
| tests/core | TestCollaborationFailureClassification | 2 | PASSED |
| tests/core | TestFailedParticipantSaveLeavesNothing |  | PASSED |
| tests/core | TestFreshClaudeInvocationsAreChargedInFull |  | PASSED |
| tests/core | TestHandOffMessagesTheReviewerOncePerTurnAndOpensTheReview |  | PASSED |
| tests/core | TestMutationsRevalidateTheLiveTurn |  | PASSED |
| tests/core | TestParticipantHandlesAndObjectiveView |  | PASSED |
| tests/core | TestReadMessagesBoundsOutputWithoutAdvancingPastUnread |  | PASSED |
| tests/core | TestReadMessagesScopeOrderCursorAndPaging |  | PASSED |
| tests/core | TestReopenPreservesOrderingAndCursor |  | PASSED |
| tests/core | TestResumedClaudeSessionTotalsAreStoredPerTurn |  | PASSED |
| tests/core | TestReviewerReplayDoesNotDuplicateVerdictOrMessage |  | PASSED |
| tests/core | TestSendIsIdempotentAndConflictsOnDifferentContent |  | PASSED |
| tests/core | TestSendValidation |  | PASSED |
| tests/core | TestUnreadMessagesAreBoundedAndOnlyMarkedFetchedExplicitly |  | PASSED |
| tests/execution | TestAFailedSettlementStaysPendingUntilItSucceeds |  | PASSED |
| tests/execution | TestAFailedTurnIsNeverAHandoff |  | PASSED |
| tests/execution | TestAPlanTheDirectorDidNotReviewIsRefused |  | PASSED |
| tests/execution | TestATurnThatPassesALimitWaitsForTheDirector | 4 | PASSED |
| tests/execution | TestAcceptSettlesTheObjectiveAndKeepsItsEvidence |  | PASSED |
| tests/execution | TestAgentMockFullHappyPathAndContextBuilder |  | PASSED |
| tests/execution | TestAgentsCannotCompleteAnIssueOverMCP |  | PASSED |
| tests/execution | TestAnEmptyResponseStillHandsTheChangeOver |  | PASSED |
| tests/execution | TestAnswerAfterHandoffIsHandedOffInOneTurn |  | PASSED |
| tests/execution | TestAnswerWithoutCodeChangeKeepsTheReviewedSnapshot |  | PASSED |
| tests/execution | TestApprovalWithUnmatchedCommandReachesReviewAfterOneTurn | 3 | PASSED |
| tests/execution | TestAssigneeAndReviewerMustBeDifferentAgents |  | PASSED |
| tests/execution | TestBothAgentsAreAskedToCheckTheirOwnPositionFirst |  | PASSED |
| tests/execution | TestBothProfilesKeepNativeDefaultsWithoutOwnerOverrides | 2 | PASSED |
| tests/execution | TestChangeDuringReviewDiscardsTheVerdict | 3 | PASSED |
| tests/execution | TestChangedNativeSessionIsReplacedOnRetry |  | PASSED |
| tests/execution | TestCommentOnAnExecutedIssueNeverBlocksTheService |  | PASSED |
| tests/execution | TestCommitDuringReviewIsRefused |  | PASSED |
| tests/execution | TestContinuationFailureBeforeAnyTurnKeepsReviewRounds |  | PASSED |
| tests/execution | TestContinuedClaudeTurnIsHandedOffAndReviewedOnce |  | PASSED |
| tests/execution | TestContradictoryClaudeTurnKeepsItsReason |  | PASSED |
| tests/execution | TestConversationQueryIsBoundedPagedAndProjectScoped |  | PASSED |
| tests/execution | TestCurrentCheckoutHappyPath |  | PASSED |
| tests/execution | TestDeactivatedAgentCannotStartAnExecution |  | PASSED |
| tests/execution | TestDefaultProfileLeavesEveryTurnNative |  | PASSED |
| tests/execution | TestDirectorCommentsAndStaleApproval |  | PASSED |
| tests/execution | TestDirectorCompletesAFailedIssueWithoutChangingItsExecution |  | PASSED |
| tests/execution | TestEachInvalidCommentAndIssueEditHasItsOwnMessage |  | PASSED |
| tests/execution | TestEffortEvidenceSeparatesRequestedFromObserved |  | PASSED |
| tests/execution | TestEscalationResumeKeepsItsRoundsAndDropsTheStaleRejection |  | PASSED |
| tests/execution | TestEscalationsResumeOnlyWithADecisionAndDoNotUseAttempts |  | PASSED |
| tests/execution | TestEventPersistenceFailureFailsTheExecution |  | PASSED |
| tests/execution | TestExportPatchesDeliversAfterAcceptanceWithoutTouchingTheCheckouts |  | PASSED |
| tests/execution | TestFailedPreflightDiagnosesLeavesNothingAndRetries |  | PASSED |
| tests/execution | TestFailedPreflightDoesNotBlockAnotherProject |  | PASSED |
| tests/execution | TestFailureSummaryDoesNotPresentSupersededFindingsAsCurrent |  | PASSED |
| tests/execution | TestFailuresStillCountBesideEscalations |  | PASSED |
| tests/execution | TestFreshStartAfterAnEscalationKeepsItsRecord |  | PASSED |
| tests/execution | TestFreshStartCancelsTheAbandonedObjective |  | PASSED |
| tests/execution | TestFreshStartContinuesAnExhaustedIssue |  | PASSED |
| tests/execution | TestFreshStartKeepsOneConversationWithoutDuplicates |  | PASSED |
| tests/execution | TestFreshStartRefusesADirtyCurrentCheckout |  | PASSED |
| tests/execution | TestFreshStartThatCannotBePersistedAbandonsNothing |  | PASSED |
| tests/execution | TestFreshStartTotalsOnlyTheCurrentAttempt |  | PASSED |
| tests/execution | TestFreshStartWaitsForASurvivingProcess |  | PASSED |
| tests/execution | TestIncompleteHandoffAndReviewGates | 4 | PASSED |
| tests/execution | TestInjectedMessagesStayUnreadWhenTheTurnFails |  | PASSED |
| tests/execution | TestKnowledgeDirectorySurvivesRetryAndIsReplacedByFreshStart |  | PASSED |
| tests/execution | TestLaunchPreviewMatchesExecution | 2 | PASSED |
| tests/execution | TestLeanProfileAppliesToBothHarnessesAndIsRecordedPerRun |  | PASSED |
| tests/execution | TestLocalCommitsDeliverDedicatedBranchesPerRepository |  | PASSED |
| tests/execution | TestManualCompletionOfAReopenedAcceptedIssue |  | PASSED |
| tests/execution | TestManualCompletionOfAResultInReviewNeitherAcceptsNorDiscardsIt | 2 | PASSED |
| tests/execution | TestManualCompletionOfAnIssueThatNeverRan | 2 | PASSED |
| tests/execution | TestManualCompletionReasonIsOptionalAndBounded |  | PASSED |
| tests/execution | TestNewEvidenceThatResolvesNothingIsReportedAndEscalated |  | PASSED |
| tests/execution | TestNewEvidenceWithoutACodeChangeStillEscalates |  | PASSED |
| tests/execution | TestOnlyADisputeOrABlockerEscalates | 3 | PASSED |
| tests/execution | TestPlainAcceptStillWorksWithoutAPlan |  | PASSED |
| tests/execution | TestProfileChangeBetweenTurnsStartsANewSession |  | PASSED |
| tests/execution | TestRepeatedStartRequestRunsOnce |  | PASSED |
| tests/execution | TestRequestAndToolEventsAreEmittedBeforeTheTurnEnds |  | PASSED |
| tests/execution | TestRequestsAndToolCallsAreTracedAndAResumeColdStartIsFlagged |  | PASSED |
| tests/execution | TestResolvedModelAliasIsRecorded |  | PASSED |
| tests/execution | TestResolvedModelIsRecordedInTurnLaunch |  | PASSED |
| tests/execution | TestResumableExecutionsKeepTheirSessions |  | PASSED |
| tests/execution | TestResumedTurnCarriesTheStoredSessionBootstrap |  | PASSED |
| tests/execution | TestRetryAfterExhaustedReviewRoundsGetsFreshRounds |  | PASSED |
| tests/execution | TestRetryAfterNoProgressIsNotJudgedByTheStaleRejection |  | PASSED |
| tests/execution | TestRetryKeepsScopeAndIsBounded |  | PASSED |
| tests/execution | TestReviewerToolchainShadowedByLoginShellFailsBeforeDispatch |  | PASSED |
| tests/execution | TestRolePreferenceChangeStartsANewSession |  | PASSED |
| tests/execution | TestRolePreferencesApplyOnlyToTheirRole |  | PASSED |
| tests/execution | TestRound1SimpleAutonomousTask |  | PASSED |
| tests/execution | TestRound2ReviewAndRevision |  | PASSED |
| tests/execution | TestRound3MultiSessionHandoffCarriesFindingsNotTranscripts |  | PASSED |
| tests/execution | TestRound4KnowledgeDrivenEngineering |  | PASSED |
| tests/execution | TestRound7ExecutionSurvivesATelemetryStoreThatRejectsEverything |  | PASSED |
| tests/execution | TestRound7FullQueueDropsTelemetryNotTheExecution |  | PASSED |
| tests/execution | TestRound8ContextEfficiencyIsMeasuredAndNotRegressed |  | PASSED |
| tests/execution | TestRunHistoryKeepsItsConfigurationWhenTheAgentChanges |  | PASSED |
| tests/execution | TestRunningExecutionKeepsItsScopeWhenTheDirectorSwitches |  | PASSED |
| tests/execution | TestRuntimeReadsStoredFindingsForTheRevisionAndTheSummary |  | PASSED |
| tests/execution | TestS1DisputeTheReviewerAcceptsEndsInApproval |  | PASSED |
| tests/execution | TestS2DisputeTheReviewerKeepsEscalatesAfterOneExchange |  | PASSED |
| tests/execution | TestS3UnchangedResubmissionWithoutADisputeIsNoProgress |  | PASSED |
| tests/execution | TestS4NewFindingOnUnchangedContentEscalates |  | PASSED |
| tests/execution | TestS5ExhaustedRoundsEndWithAnActionableSummary |  | PASSED |
| tests/execution | TestSavingAProjectRefusesAnUnusableNewRepositoryPath |  | PASSED |
| tests/execution | TestSettleRefusesARunningTurn |  | PASSED |
| tests/execution | TestSteeringRefusesStaleTargetsClosedConversationsAndChangedRequests |  | PASSED |
| tests/execution | TestSuccessFromAnotherSessionIsNotAccepted |  | PASSED |
| tests/execution | TestSwitchingProjectsNeverReusesTheEarlierScope |  | PASSED |
| tests/execution | TestTeamActivityCountsEachAgentsRecordedRuns |  | PASSED |
| tests/execution | TestTheFinalResponseIsTheHandoffOfTheCapturedSnapshot |  | PASSED |
| tests/execution | TestTypedSteeringReachesOnlyTheChosenParticipantAndResumesItsSession |  | PASSED |
| tests/execution | TestUnavailableModelCanBeReplaced | 2 | PASSED |
| tests/execution | TestUnenforceableOverrideIsRefusedNotDropped |  | PASSED |
| tests/execution | TestUnenforceableOverrideSavedMidRunIsReported |  | PASSED |
| tests/execution | TestUnenforceableReviewerOverrideFailsPreflightBeforeDispatch |  | PASSED |
| tests/execution | TestUnprobeableHarnessPathFailsPreflightInsteadOfFallingBack |  | PASSED |
| tests/execution | TestUnsupportedEffortFailsPreflightBeforeDispatch |  | PASSED |

## C. Agent Collaboration

| Package | Test | Subtests | Status |
|---|---|---|---|
| internal/external/acpadapter | TestArchiveLinksAreRejected |  | PASSED |
| internal/external/acpadapter | TestConsentDoesNotChangeTheLicenceStatus |  | PASSED |
| internal/external/acpadapter | TestCorruptedArtifactIsRejectedDiscardedAndRetried |  | PASSED |
| internal/external/acpadapter | TestFreshInstallResolvesAbsolutePathsAndRepeatedInstallDownloadsNothing |  | PASSED |
| internal/external/acpadapter | TestIncompatibleCLIVersionsAreRefused |  | PASSED |
| internal/external/acpadapter | TestOfflineIsReportedAsOfflineAndRetryable |  | PASSED |
| internal/external/acpadapter | TestPendingLicenceNeedsExplicitConsent |  | PASSED |
| internal/external/acpadapter | TestPinnedManifestIsComplete |  | PASSED |
| internal/external/acpadapter | TestPublishRollsBackWhenTheMoveFails |  | PASSED |
| internal/external/acpadapter | TestReplacedEntryIsNotVerifiedAndChangesIdentity |  | PASSED |
| internal/external/acpadapter | TestStateReportsInstallProgress |  | PASSED |
| internal/external/acpadapter | TestTwoInstancesShareOneInstallation |  | PASSED |
| internal/external/acpadapter | TestUnsupportedPlatformAndHarness |  | PASSED |
| internal/external/acpclient | TestACPLaunchCarriesSkillOverrides |  | PASSED |
| internal/external/acpclient | TestACPLaunchChangeStartsANewSession |  | PASSED |
| internal/external/acpclient | TestACPLaunchRefusesUnenforceableOverrides |  | PASSED |
| internal/external/acpclient | TestACPModelAdapterFailureIsNotAModelError |  | PASSED |
| internal/external/acpclient | TestACPModelAppliesToResumedSession |  | PASSED |
| internal/external/acpclient | TestACPModelChangeStartsADifferentSession |  | PASSED |
| internal/external/acpclient | TestACPModelResumeWithoutOptionsStartsAVerifiedFreshSession |  | PASSED |
| internal/external/acpclient | TestACPModelSelection | 12 | PASSED |
| internal/external/acpclient | TestACPPoolFailureClosesSession |  | PASSED |
| internal/external/acpclient | TestACPPoolKeepsThenExpiresIdleSession |  | PASSED |
| internal/external/acpclient | TestACPSessionResume | 4 | PASSED |
| internal/external/acpclient | TestCancelledPromptReturnsWhenTheAdapterIgnoresItsInput |  | PASSED |
| internal/external/acpclient | TestClaudeProcessEnvironment |  | PASSED |
| internal/external/acpclient | TestDecorateReportsEachReadinessLayer |  | PASSED |
| internal/external/acpclient | TestDecorateWaitsForTheNativeLogin |  | PASSED |
| internal/external/acpclient | TestFakeACPAdapter |  | PASSED |
| internal/external/acpclient | TestInstallNeedsConsentForAPendingLicenceAndRetriesFailures |  | PASSED |
| internal/external/acpclient | TestManagedCancelledHandshakeIsNotRemembered |  | PASSED |
| internal/external/acpclient | TestManagedFailedHandshakeIsRememberedBrieflyThenRetried |  | PASSED |
| internal/external/acpclient | TestManagedHandshakeIsRepeatedWhenTheExecutableChanges |  | PASSED |
| internal/external/acpclient | TestManagedLaunchHonoursDefaultAndExplicitModels |  | PASSED |
| internal/external/acpclient | TestManagedResolutionFailureIsReturnedClassified |  | PASSED |
| internal/external/acpclient | TestManagedResolveInstallsLazilyAndCachesTheHandshake |  | PASSED |
| internal/external/acpclient | TestManagedResolveRefusesAnIncompatibleOrUnreadableCLI |  | PASSED |
| internal/service/collaboration/chat | TestChatLaunchResolvesRolePreferences |  | PASSED |
| internal/service/collaboration/chat | TestChatNamesAnUnavailableWorkingFolder | 2 | PASSED |
| internal/service/collaboration/chat | TestChatRefusesUnenforceableExclusions |  | PASSED |
| internal/service/collaboration/chat | TestConversationHistoryReadOnlyForAgentRecap |  | PASSED |
| internal/service/collaboration/chat | TestNormalizedModel |  | PASSED |
| internal/service/collaboration/chat | TestRecap | 3 | PASSED |
| internal/service/collaboration/chat | TestRecordedStoresBothSidesOfAPrompt | 4 | PASSED |
| internal/service/collaboration/chat | TestRunACPClassifiesAdapterInstallationFailures |  | PASSED |
| internal/service/collaboration/chat | TestRunACPKeepsAdapterFailuresGeneric |  | PASSED |
| internal/service/collaboration/chat | TestRunACPPassesTheConfiguredModel |  | PASSED |
| internal/service/collaboration/chat | TestRunACPReportsModelFailuresActionably |  | PASSED |
| internal/service/collaboration/chat | TestStreamedTranscriptDoesNotCopyEveryPrefix |  | PASSED |
| internal/service/knowledge | TestAssignedStandardsRemainDiscoverableWithAuthoritativeManifest | 3 | PASSED |
| internal/service/knowledge | TestBuildKnowledgeContextCancelled |  | PASSED |
| internal/service/knowledge | TestBuildKnowledgeContextDefersDocumentsThatDoNotFit |  | PASSED |
| internal/service/knowledge | TestBuildKnowledgeContextIndexNamesResolvedPaths |  | PASSED |
| internal/service/knowledge | TestBuildKnowledgeContextManifestFirstInjectsOnlyBindingContent |  | PASSED |
| internal/service/knowledge | TestBuildKnowledgeContextRejectsInvalidAssignment |  | PASSED |
| internal/service/knowledge | TestBuildKnowledgeContextSelectsByRoleAndLanguage |  | PASSED |
| internal/service/knowledge | TestBuildKnowledgeContextVerifiesHash |  | PASSED |
| internal/service/knowledge | TestGroupAssignmentSelectsOnlyWhatTheTaskNeeds |  | PASSED |
| internal/service/knowledge | TestImportJSONAndRead |  | PASSED |
| internal/service/knowledge | TestKnowledgeRelativePath |  | PASSED |
| internal/service/knowledge | TestLoadLocalGenericManifest |  | PASSED |
| internal/service/knowledge | TestLoadLocalRequiresManifestApplicabilityMetadata | 3 | PASSED |
| internal/service/knowledge | TestMarkdownBodyRemovesOnlyCompleteFrontMatter |  | PASSED |
| internal/service/knowledge | TestMaterializeKnowledgeKeepsScope |  | PASSED |
| internal/service/knowledge | TestSelectKnowledgeAppliesLoadRoleAndLanguage |  | PASSED |
| internal/service/knowledge | TestSelectKnowledgeRejectsInapplicableAssignment |  | PASSED |
| internal/service/knowledge | TestTaskPhaseDiscoveryPreservesMandatoryAndLanguageStandards |  | PASSED |
| internal/service/team/doctor | TestClaudePluginInventoryDeduplicatesScopes |  | PASSED |
| internal/service/team/doctor | TestClaudePluginUnsupportedRegistry |  | PASSED |
| internal/service/team/doctor | TestDirectoryCheck |  | PASSED |
| internal/service/team/doctor | TestDiscoverSkills |  | PASSED |
| internal/service/team/doctor | TestEnvironmentInspectsTheSuppliedLocations |  | PASSED |
| tests/agent | TestMockAdapterDefaultSuccessfulTurn | 2 | PASSED |
| tests/agent | TestMockAdapterEventsAreEmitted |  | PASSED |
| tests/agent | TestMockAdapterFailedMCPEventsAreRouted |  | PASSED |
| tests/agent | TestMockAdapterKind |  | PASSED |
| tests/agent | TestMockAdapterNewSessionIDPropagated |  | PASSED |
| tests/agent | TestMockAdapterNewSessionThenResume | 2 | PASSED |
| tests/agent | TestMockAdapterQueueError |  | PASSED |
| tests/agent | TestMockAdapterQueueNativeError |  | PASSED |
| tests/agent | TestMockAdapterQueueSuccessFIFO |  | PASSED |
| tests/agent | TestMockAdapterQueueToolFailures |  | PASSED |
| tests/agent | TestMockAdapterRecordsSpec |  | PASSED |
| tests/agent | TestMockAdapterReset |  | PASSED |
| tests/agent | TestMockAdapterRespectsContextDeadline |  | PASSED |
| tests/chat | TestChatNamesAnUnverifiedHarness |  | PASSED |
| tests/chat | TestHarnessSessionIsResumedWithRecapOnlyAsFallback |  | PASSED |
| tests/knowledge | TestBootstrapPayloadAudit |  | NOT RUN (skipped by its own precondition) |
| tests/knowledge | TestKnowledgeRolesLifecycle |  | PASSED |
| tests/knowledge | TestRealPackBootstrapSizeAndNoDuplicateRole |  | NOT RUN (skipped by its own precondition) |
| tests/knowledge | TestSyncRealEngineeringKnowledge |  | NOT RUN (skipped by its own precondition) |
| tests/team | TestCodexExclusionsCanOnlyBeRemoved |  | PASSED |
| tests/team | TestEnvironmentGitProbeHonoursCancellation |  | PASSED |
| tests/team | TestEnvironmentRunsGitInANativeBuild |  | PASSED |
| tests/team | TestRoleSkillPreferencesPersistAcrossReopen |  | PASSED |
| tests/team | TestRoleSkillPreferencesValidation |  | PASSED |
| tests/team | TestTeamAgentAssignmentsRejectDuplicateDuty |  | PASSED |
| tests/team | TestTeamAgentsShareHarnessWithDistinctIdentity |  | PASSED |

## D. Runtime Reliability & Fault Injection

| Package | Test | Subtests | Status |
|---|---|---|---|
| internal/external/acpadapter | TestCloseStopsAndJoinsARunningInstallation |  | PASSED |
| internal/external/acpadapter | TestConcurrentInitializationInstallsOnce |  | PASSED |
| internal/external/acpadapter | TestInterruptedDownloadIsDiscardedAndRetried |  | PASSED |
| internal/external/acpadapter | TestInterruptedInstallationIsRecoveredAndDamageIsRepaired |  | PASSED |
| internal/external/acpclient | TestACPPoolShutdownCancelsIdleTimer |  | PASSED |
| internal/external/acpclient | TestACPPoolShutdownClosesBusySessions |  | PASSED |
| internal/external/acpclient | TestACPPoolShutdownClosesOneShotSession |  | PASSED |
| internal/external/agent | TestAFinishedRunLeavesNoDescendant |  | PASSED |
| internal/external/agent | TestALeftoverMayFinishByItself |  | PASSED |
| internal/external/agent | TestAReusedGroupIsNotALeftover |  | PASSED |
| internal/external/agent | TestCancelKillsGroupWhenSIGINTIgnored |  | PASSED |
| internal/external/agent | TestCancelSendsSIGINTFirst |  | PASSED |
| internal/external/agent | TestCheckModel | 19 | PASSED |
| internal/external/agent | TestClaudeAccessStaysInsideNativeSandbox |  | PASSED |
| internal/external/agent | TestClaudeCollaborationOutageFailsTheTurn |  | PASSED |
| internal/external/agent | TestClaudeConfigUsesEnvironmentPlaceholder |  | PASSED |
| internal/external/agent | TestClaudeEffortIsExplicitAndValidated |  | PASSED |
| internal/external/agent | TestClaudeIncreasingInvocationCountersAndReplay |  | PASSED |
| internal/external/agent | TestClaudeLeanProfilePreservesNativeCapabilities |  | PASSED |
| internal/external/agent | TestClaudeMalformedStreamDoesNotBecomeSuccess |  | PASSED |
| internal/external/agent | TestClaudeObservationsSeparateRefusalsFromResults |  | PASSED |
| internal/external/agent | TestClaudePerTurnChargesTheInvocationsTotals |  | PASSED |
| internal/external/agent | TestClaudePerTurnCrashKeepsObservedRequests |  | PASSED |
| internal/external/agent | TestClaudeResultWithoutWorkIsStillADuplicate |  | PASSED |
| internal/external/agent | TestClaudeResumedSessionTotalsAreRecognised |  | PASSED |
| internal/external/agent | TestClaudeSandboxGrantsOnlyTheBuildCache |  | PASSED |
| internal/external/agent | TestClaudeStreamKeepsStreamedOutputWithoutATranscript |  | PASSED |
| internal/external/agent | TestClaudeStreamNeverCallsACutOffRequestFinal |  | PASSED |
| internal/external/agent | TestClaudeStreamReportsTheFinalOutputOfEachRequest |  | PASSED |
| internal/external/agent | TestClaudeTelemetryEnvironment |  | PASSED |
| internal/external/agent | TestClaudeTranscriptStopsWhenTheFileIsReplaced |  | PASSED |
| internal/external/agent | TestClaudeTurnCutOffInAContinuation |  | PASSED |
| internal/external/agent | TestCleanEnvDropsHarnessIdentityAndKeepsBasics |  | PASSED |
| internal/external/agent | TestCodexArgsIncludeAdditionalDirectoriesBeforeResume |  | PASSED |
| internal/external/agent | TestCodexArgsPreserveNativeHarness |  | PASSED |
| internal/external/agent | TestCodexEffortIsExplicitAndValidated |  | PASSED |
| internal/external/agent | TestCodexFailureClassification | 6 | PASSED |
| internal/external/agent | TestCodexNativeRequestsCountDistinctObservedResponses |  | PASSED |
| internal/external/agent | TestCodexObservations |  | PASSED |
| internal/external/agent | TestCodexRejectsUnsafeLaunchInputs |  | PASSED |
| internal/external/agent | TestCodexRequiresTerminalEvidence |  | PASSED |
| internal/external/agent | TestCodexStreamClaimsNoTelemetryWhenTheRecordShowsNoInterruptedTurn |  | PASSED |
| internal/external/agent | TestCodexStreamDoesNotCountAReplayedStreamTwice |  | PASSED |
| internal/external/agent | TestCodexStreamKeepsPeakContextUnknownWithoutCompleteRecords |  | PASSED |
| internal/external/agent | TestCodexStreamNeverInventsAModelWhenTheRolloutNamesNone |  | PASSED |
| internal/external/agent | TestCodexStreamRecoversTheBatchedGitFailuresOfAEP12 |  | PASSED |
| internal/external/agent | TestCodexStreamReportsEachResponseFromTheRollout |  | PASSED |
| internal/external/agent | TestCodexStreamReportsTheModelAndEffortFromTheRollout |  | PASSED |
| internal/external/agent | TestCodexStreamReportsUnavailableTelemetryWhenTheRolloutIsMissing |  | PASSED |
| internal/external/agent | TestCommandTelemetryState |  | PASSED |
| internal/external/agent | TestContextMeterBookkeepingStaysBounded |  | PASSED |
| internal/external/agent | TestContextMeterCountsRecordedCodexKnowledgeReads |  | PASSED |
| internal/external/agent | TestContextMeterDeduplicatesWithoutRetainingPayload |  | PASSED |
| internal/external/agent | TestContinuedClaudeProcess | 4 | PASSED |
| internal/external/agent | TestContinuedClaudeTurnAddsUpIncrementalReports |  | PASSED |
| internal/external/agent | TestContinuedClaudeTurnIgnoresReplay | 3 | PASSED |
| internal/external/agent | TestContinuedClaudeTurnKeepsAFailure |  | PASSED |
| internal/external/agent | TestContinuedClaudeTurnOfAResumedSession |  | PASSED |
| internal/external/agent | TestDecodedEventIsSharedAcrossConsumers |  | PASSED |
| internal/external/agent | TestEndOrphansAfterACrash | 2 | PASSED |
| internal/external/agent | TestEndOrphansLeavesWhatItCannotIdentify | 4 | PASSED |
| internal/external/agent | TestEndOrphansRemovesAHalfWrittenRecord |  | PASSED |
| internal/external/agent | TestExplicitSkillExclusionsAreEnforcedOrRefused |  | PASSED |
| internal/external/agent | TestFakeClaudeProcess |  | NOT RUN (skipped by its own precondition) |
| internal/external/agent | TestFindCodexRolloutValidatesTheThreadAndStaysInsideTheHome |  | PASSED |
| internal/external/agent | TestHarnessSearchPathClaudeUsesTheApplicationPath |  | PASSED |
| internal/external/agent | TestHarnessSearchPathCodexFollowsTheLoginShell |  | PASSED |
| internal/external/agent | TestHarnessSearchPathNeverSubstitutesTheApplicationPath | 4 | PASSED |
| internal/external/agent | TestInterruptedTurnIsNotAttributedAnEarlierTurnsCommands | 2 | PASSED |
| internal/external/agent | TestInterruptedTurnRecoversTheCommandsRunBeforeTheStop |  | PASSED |
| internal/external/agent | TestInterruptedTurnReportsACallStillInFlightAsPartial |  | PASSED |
| internal/external/agent | TestInterruptedTurnWithNoRecordedStopIsPartial |  | PASSED |
| internal/external/agent | TestInterruptedTurnWithoutAStartTimeIsUnavailable |  | PASSED |
| internal/external/agent | TestInvalidClaudeTelemetryNeverFailsTheTurnAndNeverReachesTheChild |  | PASSED |
| internal/external/agent | TestKillRemainingChecksTheIdentity |  | PASSED |
| internal/external/agent | TestLaunchFingerprintCoversTheEffectiveConfiguration |  | PASSED |
| internal/external/agent | TestLeanPreservesNativeCapabilitiesOnBothHarnesses |  | PASSED |
| internal/external/agent | TestLeaseIsHeldByASurvivingNativeProcess |  | PASSED |
| internal/external/agent | TestMissingCommandsAddsOnlyWhatTheStreamDidNotReport | 3 | PASSED |
| internal/external/agent | TestMissingCommandsKeepsARepeatedCommandAsOftenAsItRan |  | PASSED |
| internal/external/agent | TestModelRejected |  | PASSED |
| internal/external/agent | TestNativeClaudeArgsGolden |  | PASSED |
| internal/external/agent | TestNativeClaudeMCPConfigGolden |  | PASSED |
| internal/external/agent | TestNativeCodexArgsGolden |  | PASSED |
| internal/external/agent | TestNonZeroExitIsAResultNotAnError |  | PASSED |
| internal/external/agent | TestObservedCommandSuccess | 6 | PASSED |
| internal/external/agent | TestObservedCompactionRecognizesNativeReports |  | PASSED |
| internal/external/agent | TestObservedEffortRequiresProviderResponse |  | PASSED |
| internal/external/agent | TestObservedModelReadsOnlyTheInitEvent |  | PASSED |
| internal/external/agent | TestOrphanHelper |  | PASSED |
| internal/external/agent | TestOversizedLineIsAStreamError |  | PASSED |
| internal/external/agent | TestProviderLimited |  | PASSED |
| internal/external/agent | TestReadBoundedLineDropsAnOversizedRecord |  | PASSED |
| internal/external/agent | TestRelativeBinaryRefused |  | PASSED |
| internal/external/agent | TestResumedTurnAfterAStopDoesNotRepeatTheStoppedTurnsCommands |  | PASSED |
| internal/external/agent | TestRunEndsWhenTheHarnessExits | 3 | PASSED |
| internal/external/agent | TestRunEndsWhileADescendantKeepsWriting |  | PASSED |
| internal/external/agent | TestRunKeepsTheOutputWrittenBeforeTheExit |  | PASSED |
| internal/external/agent | TestScanCodexRolloutReportsAMissingRecordAsUnavailable |  | PASSED |
| internal/external/agent | TestScanRolloutAlignsAScriptThatPrintsSomethingThatIsNotAToolResult |  | PASSED |
| internal/external/agent | TestScanRolloutNeverCallsBrokenRequestRecordsComplete |  | PASSED |
| internal/external/agent | TestScanRolloutNeverGivesAnUnreadableResultAnExitStatus |  | PASSED |
| internal/external/agent | TestScanRolloutNeverInventsCommandsItCannotMatch | 3 | PASSED |
| internal/external/agent | TestScanRolloutReadsOnlyTheLatestTopLevelTurn |  | PASSED |
| internal/external/agent | TestScanRolloutReadsPromiseAllSettledResults |  | PASSED |
| internal/external/agent | TestScanRolloutRecordsEachResponseOfAEP28 |  | PASSED |
| internal/external/agent | TestScanRolloutRecoversTheBatchedGitFailures |  | PASSED |
| internal/external/agent | TestScanRolloutUsesTheCommandAScriptPrintedBesideItsResult |  | PASSED |
| internal/external/agent | TestShellReadPathsAcceptsOnlyPlainReads |  | PASSED |
| internal/external/agent | TestStdinPromptAndLines |  | PASSED |
| internal/external/agent | TestStopLeavesNoDescendant | 2 | PASSED |
| internal/external/agent | TestTailBufferKeepsTheEnd |  | PASSED |
| internal/external/agent | TestTurnEnvExportsOnlyWellFormedTraceContext |  | PASSED |
| internal/external/agent | TestValidClaudeTelemetryIsPassedAndNotReportedDegraded |  | PASSED |
| internal/external/agent | TestWatcherEndsTheTreesOfAKilledApplication |  | PASSED |
| internal/external/agent | TestWatcherHelper |  | PASSED |
| internal/external/agent | TestWatcherLeavesARunningApplicationAlone |  | PASSED |
| internal/external/github | TestCheckoutSizeStopsAtTheQuota |  | PASSED |
| internal/handler/desktop | TestIssueEventsObserverStopsWithOwner |  | PASSED |
| internal/handler/mcp | TestConcurrentPrincipals |  | PASSED |
| internal/pkg/harness | TestValidateEffortFollowsInstalledHarnessContracts |  | PASSED |
| internal/service/execution/runtime/environment | TestDiagnosticsAreSanitized |  | PASSED |
| internal/service/execution/runtime/environment | TestEnvironmentPreflightRejectsUnsupportedNodeBeforeInference |  | PASSED |
| internal/service/execution/runtime/environment | TestEnvironmentWarnings | 5 | PASSED |
| internal/service/execution/runtime/environment | TestGoToolchainFollowsTheModuleAndUsesACachedToolchain |  | PASSED |
| internal/service/execution/runtime/environment | TestGoVersionBelowTheModuleIsReportedWhenSelectionIsPinnedLocal |  | PASSED |
| internal/service/execution/runtime/environment | TestInstallAdviceFollowsWhatThePackageDeclares | 6 | PASSED |
| internal/service/execution/runtime/environment | TestMissingRequiredToolIsActionableAndSanitized |  | PASSED |
| internal/service/execution/runtime/environment | TestNestedManifestsAreDiscoveredWithoutAFixedLayout |  | PASSED |
| internal/service/execution/runtime/environment | TestNodeRequirements |  | PASSED |
| internal/service/execution/runtime/environment | TestOptionalProjectToolDoesNotBlockButARepositoryRequirementDoes |  | PASSED |
| internal/service/execution/runtime/environment | TestOversizedInstructionFilesFollowsHarnessLoadingRules |  | PASSED |
| internal/service/execution/runtime/environment | TestProjectToolsRequireGitAndOnlyWarnAboutTheRest |  | PASSED |
| internal/service/execution/workflow | TestTurnGuardStopIsNotALimit |  | PASSED |
| internal/service/observability/tracer | TestCompletenessIsPartialWhenFragmentsWereLostOrAreStillPending |  | PASSED |
| internal/service/observability/tracing | TestEventOnceSubmitsConcurrentDuplicatesOnce |  | PASSED |
| internal/service/observability/tracing | TestExpiredShutdownCancelsWriterAndAbandonsPendingWork |  | PASSED |
| internal/service/observability/tracing | TestLostFragmentIsLogged |  | PASSED |
| internal/service/observability/tracing | TestRetryBackoffIsCancelledByShutdown |  | PASSED |
| internal/service/observability/tracing | TestWriterThatIgnoresCancellationIsReportedNotAssumedStopped |  | PASSED |
| internal/store/sqlite | TestInterruptRunningTurnsRecordsTheReasonAndTheLastEventTime |  | PASSED |
| tests/acceptance | TestE2E01CleanInstallBootstrapAndRestart |  | PASSED |
| tests/acceptance | TestE2E06HealthServiceLifecycle |  | PASSED |
| tests/acceptance | TestE2E07ReviewFindsDefectAndRevisionIsAutonomous |  | PASSED |
| tests/acceptance | TestE2E11ConcurrentExecutions |  | PASSED |
| tests/acceptance | TestE2E14NativeFaults | 4 | PASSED |
| tests/acceptance | TestE2E14UnavailableHarnessRunsNoTurn |  | PASSED |
| tests/agent | TestMockAdapterCancelledContextReturnsInterrupted |  | PASSED |
| tests/agent | TestMockAdapterConcurrentRunsAreSafe |  | PASSED |
| tests/agent | TestMockAdapterQueueInterrupted |  | PASSED |
| tests/chat | TestNativeChatIsStoredAcrossRestarts |  | PASSED |
| tests/core | TestHostCrashLeavesTheTurnUnmeasured |  | PASSED |
| tests/core | TestLostClaudeTurnDoesNotUnsettleTheNextTurn | 2 | PASSED |
| tests/core | TestSingleFlightResumeAndRecovery |  | PASSED |
| tests/execution | TestAFailedCheckpointStaysTheCauseAndNeverBecomesADirectorStop |  | PASSED |
| tests/execution | TestAStoppedTurnIsNotReportedAsALimit |  | PASSED |
| tests/execution | TestAnOwnerStopAndAShutdownAreRecordedAsTheirOwnCause | 3 | PASSED |
| tests/execution | TestConcurrentControlsLaunchOneTurn |  | PASSED |
| tests/execution | TestConcurrentStartsRunOnce |  | PASSED |
| tests/execution | TestConversationAttributesMessagesToAttemptsAndSurvivesRestart |  | PASSED |
| tests/execution | TestKnowledgePathsAndAccessStayStableAcrossTurnsAndRecovery |  | PASSED |
| tests/execution | TestManualCompletionOfAStoppedExecution |  | PASSED |
| tests/execution | TestManualCompletionOfAnInterruptedExecutionWaitsForSurvivingProcesses |  | PASSED |
| tests/execution | TestManualCompletionWaitsUntilTheExecutionHasStopped |  | PASSED |
| tests/execution | TestNegativeControlUndiscoverableStandardsStopTheExecution |  | PASSED |
| tests/execution | TestRecoverySettlesAnAcceptedObjectiveLeftActive |  | PASSED |
| tests/execution | TestReworkAcceptanceAndRestartInBothDirections | 2 | PASSED |
| tests/execution | TestShutdownStopsTheRunningTurn |  | PASSED |
| tests/execution | TestSteeringWhileRunningQueuesOnceAndSurvivesRestart |  | PASSED |
| tests/execution | TestStopKeepsPartialWorkAndRetryResumes |  | PASSED |
| tests/execution | TestStopOrRestartDuringReviewKeepsTheChangeForRetry | 2 | PASSED |
| tests/execution | TestStopRightAfterStartDoesNotRaceTheWorker |  | PASSED |
| tests/execution | TestStoppedReviewThatChangedFilesReturnsToTheDeveloper |  | PASSED |
| tests/execution | TestSummaryIsNotRepeatedByAnAnswerOrARecovery |  | PASSED |
| tests/helpers/scenario | TestACompleteContextHasNoViolations |  | PASSED |
| tests/helpers/scenario | TestEveryFixtureIsSimulatedAndWellFormed |  | PASSED |
| tests/helpers/scenario | TestNegativeControlsAreDetected | 11 | PASSED |
| tests/helpers/scenario | TestResumedSessionMustNotReceiveTheBootstrapAgain |  | PASSED |
| tests/helpers/scenario | TestStaleContextFingerprintIsDetectable |  | PASSED |
| tests/mockisolation | TestEveryHarnessLaunchSiteIsGuarded |  | PASSED |
| tests/observability | TestIngestionStopsAfterShutdown |  | PASSED |
| tests/recovery | TestAbruptTerminationRecovery |  | PASSED |
| tests/recovery | TestCrashHelper |  | PASSED |
| tests/recovery | TestLostClaudeTurnWithoutAReadableTranscriptStaysUnknown | 7 | PASSED |
| tests/recovery | TestRestartNeverCallsAnUnreadableCodexTurnComplete | 2 | PASSED |
| tests/recovery | TestRestartRecoversTheCommandsALostCodexTurnRan |  | PASSED |

## E. Workspace & Delivery

| Package | Test | Subtests | Status |
|---|---|---|---|
| internal/external/acpclient | TestACPPoolKeyIsolation |  | PASSED |
| internal/external/github | TestParseKnowledgeGitHubURL |  | PASSED |
| internal/external/remote | TestFindPullRequestPrefersOpenAndMatchingBranch |  | PASSED |
| internal/external/workspace | TestCaptureCurrentCheckoutExcludesLinkedWorktreesAndHarnessFiles | 3 | PASSED |
| internal/external/workspace | TestCaptureRecordsFullBlobIDs |  | PASSED |
| internal/external/workspace | TestChangedSinceNamesWhatDiffersFromARetainedSnapshot |  | PASSED |
| internal/external/workspace | TestCheckDelivery | 5 | PASSED |
| internal/external/workspace | TestCommitBranchIsIdempotentAndNeverOverwrites |  | PASSED |
| internal/external/workspace | TestCommitBranchLeavesTheCheckoutUntouched |  | PASSED |
| internal/external/workspace | TestCreateKeepsWorktreesOutOfTheCanonicalStatusWithoutTrackedChanges |  | PASSED |
| internal/external/workspace | TestCreateLeavesTheLocalExcludeAloneWhenWorktreesAreAlreadyIgnored |  | PASSED |
| internal/external/workspace | TestExportPatchIsAtomicIdempotentAndVerifiable |  | PASSED |
| internal/external/workspace | TestNestedSubmodulesAreVerified | 7 | PASSED |
| internal/external/workspace | TestPushAndReconcile |  | PASSED |
| internal/external/workspace | TestSnapshotsShowWhatIsStored |  | PASSED |
| internal/external/workspace | TestSubmoduleConfigurationIsNeverRun | 2 | PASSED |
| internal/external/workspace | TestSubmodulesAreCapturedExactly | 7 | PASSED |
| internal/external/workspace | TestTargetBranch |  | PASSED |
| internal/external/workspace | TestUnreadableSubmoduleIsNotCaptured |  | PASSED |
| internal/external/workspace | TestUnsafeNamesAreRejected |  | PASSED |
| internal/external/workspace | TestVerifySnapshot | 5 | PASSED |
| internal/external/workspace | TestVerifySnapshotAcceptsAPatchReviewedWithAShorterAbbreviation |  | PASSED |
| internal/service/execution/runtime/environment | TestDependenciesAreFoundInTheRepositoryAboveAnIsolatedWorktree |  | PASSED |
| internal/service/execution/runtime/environment | TestEnvironmentPromptFollowsTheWorktree |  | PASSED |
| internal/service/execution/runtime/environment | TestManifestsAreReadOnlyFromRegularFilesOfTheWorktree | 14 | PASSED |
| internal/service/observability/tracing | TestFailureIsIsolatedRetriedAndNeverPanics |  | PASSED |
| internal/service/team/doctor | TestClaudeMCPWorkspaceIsolation |  | PASSED |
| internal/store/sqlite | TestAcceptanceWithoutADeliveryStillMarksTheIssueDone |  | PASSED |
| internal/store/sqlite | TestIssueMessagesPageByAttemptAreAttributedAndKeepTheirDeliveryState |  | PASSED |
| internal/store/sqlite | TestKeepIsolatedCompletesAtAcceptanceAndMarksTheIssueDone |  | PASSED |
| tests/execution | TestAgentsAreToldWhatTheirWorktreesLack |  | PASSED |
| tests/execution | TestAnExecutionInReviewHoldsNoWorktreeLease |  | PASSED |
| tests/execution | TestCurrentCheckoutDeliveryPolicy | 3 | PASSED |
| tests/execution | TestDeliveryNeedsIsolatedWorkspaces |  | PASSED |
| tests/execution | TestDeliveryReportsConflicts |  | PASSED |
| tests/execution | TestDeliveryResumesAfterARestartAndHistorySurvivesAFreshAttempt |  | PASSED |
| tests/execution | TestFreshWorktreeWithNestedFrontendAndCachedToolchainRuns |  | PASSED |
| tests/execution | TestKeepIsolatedAcceptanceMarksTheIssueDoneAndRecordsTheDelivery |  | PASSED |
| tests/execution | TestMessageDeliveryStatusFollowsTheCarryingTurn |  | PASSED |
| tests/execution | TestMissingWorktreeBlocksRetry |  | PASSED |
| tests/execution | TestParticipantsShareOneWorktreePerRepository |  | PASSED |
| tests/execution | TestRemoteDeliveryWithoutAUsableRemoteIsRefusedAndAcceptsNothing |  | PASSED |
| tests/recovery | TestRestoreInterruptsAnInFlightExecutionAndRetainsWorkspaceReferences |  | PASSED |

## F. Usage, Cost & Budget

| Package | Test | Subtests | Status |
|---|---|---|---|
| internal/external/agent | TestClaudeBudgetStopIsNamedAndKeepsItsUsage |  | PASSED |
| internal/external/agent | TestClaudeEvidenceAndUsage |  | PASSED |
| internal/external/agent | TestClaudeModelUsageIsInvocationScoped |  | PASSED |
| internal/external/agent | TestClaudeNativeBudgetCapIsOptInAndRoundedUp |  | PASSED |
| internal/external/agent | TestCodexUnknownAndMalformedUsage |  | PASSED |
| internal/external/agent | TestCodexUsageNormalizationAndReplay |  | PASSED |
| internal/external/agent | TestContinuedClaudeTurnSucceedsWithItsWholeUsage |  | PASSED |
| internal/external/agent | TestInterruptedTurnKeepsTheTokensCodexRecorded |  | PASSED |
| internal/external/agent | TestInterruptedUsageIsNotTakenFromAnotherTurnOrACompletedOne |  | PASSED |
| internal/external/agent | TestReconciledEventNeverCarriesTheTurnToken |  | PASSED |
| internal/service/collaboration/chat | TestRecordedReplyCarriesItsUsage |  | PASSED |
| internal/service/collaboration/chat | TestReplyUsageKeepsWhatTheHarnessReportedAndNothingElse | 3 | PASSED |
| internal/service/knowledge | TestBuildKnowledgeContextEnforcesBodyBudget |  | PASSED |
| internal/service/observability/budget | TestDecideBudgetPolicy | 15 | PASSED |
| internal/service/observability/budget | TestGuarantee |  | PASSED |
| internal/service/observability/budget | TestSpendCoverage |  | PASSED |
| internal/service/observability/tracer | TestAttemptSelectionAndNullableTotals |  | PASSED |
| internal/service/observability/tracer | TestBudgetEnforcementFollowsTheRecordedPolicyNotAGuess |  | PASSED |
| internal/service/observability/tracer | TestCostCoverageClassification |  | PASSED |
| internal/service/observability/tracer | TestMissingStorageAndMissingTelemetryAreHonest |  | PASSED |
| internal/service/observability/tracer | TestOpenSpansDoNotReadAsRunningAfterTheAutonomousWorkEnded |  | PASSED |
| internal/service/observability/tracer | TestPipelineStateIsSurfacedWithoutATrace |  | PASSED |
| internal/service/observability/tracer | TestTokenCoverageCountsTurnsWithUsage |  | PASSED |
| internal/service/observability/tracer | TestTokenCoverageDoesNotCountPartialUsage |  | PASSED |
| internal/service/observability/tracing | TestAttemptRecentUIDMemoryIsBounded |  | PASSED |
| internal/service/observability/tracing | TestBatchesCoalesceInOrderAndFlushOnClose |  | PASSED |
| internal/service/observability/tracing | TestBudgetSnapshotIsSubmittedOncePerAttempt |  | PASSED |
| internal/service/observability/tracing | TestClosedRecorderRejectsAndDisabledTracingIsSafe |  | PASSED |
| internal/service/observability/tracing | TestConcurrentBudgetRetriesSubmitOnce |  | PASSED |
| internal/service/observability/tracing | TestConflictingReplayIsLossOnlyForRuntimeRecords |  | PASSED |
| internal/service/observability/tracing | TestEventOnceKeysAreScopedToTheTurnAndStable |  | PASSED |
| internal/service/observability/tracing | TestEventOncePersistenceFailureIsReported |  | PASSED |
| internal/service/observability/tracing | TestFullQueueDropsWithoutBlockingAndCountsLoss |  | PASSED |
| internal/service/observability/tracing | TestIdentifiersAreStableAndReplaySafe |  | PASSED |
| internal/service/observability/tracing | TestLossIsPersistedAsAnEventOnTheNextSuccessfulWrite |  | PASSED |
| internal/service/observability/tracing | TestRefusedBudgetSnapshotIsRetriedUnchanged |  | PASSED |
| internal/service/observability/tracing | TestSessionFallbackRejectsReusedSession |  | PASSED |
| internal/service/observability/tracing | TestSubmittedIsNotEvidenceOfPersistence |  | PASSED |
| internal/service/observability/tracing | TestTraceparentIsW3CStableAndNilSafe |  | PASSED |
| internal/store/duckdb | TestFingerprintIsStableAndDetectsChangedIntent |  | PASSED |
| internal/store/duckdb | TestMetadataAllowlist |  | PASSED |
| internal/store/duckdb | TestOutcomesFoldIntoSpansAndTracesInPlace |  | PASSED |
| internal/store/duckdb | TestSafeAttributes |  | PASSED |
| internal/store/duckdb | TestSensitiveTextRejected |  | PASSED |
| internal/store/duckdb | TestSplitStatements |  | PASSED |
| internal/store/duckdb | TestValidateBatch | 6 | PASSED |
| internal/store/sqlite | TestChatMessagesAreBoundedAndTheirUsageIsStoredOncePerReply |  | PASSED |
| internal/store/sqlite | TestExecutionSpendCountsKnownAndUnknownCostsAndTurnsWithoutUsage |  | PASSED |
| internal/store/sqlite | TestRuntimeMigrationKeepsGenerationsConversationsAndUsage |  | PASSED |
| internal/store/sqlite | TestSaveUsageKeepsTheFirstReportOfATurn |  | PASSED |
| internal/store/sqlite | TestSessionUsageReturnsOnlyEarlierTurnsOfTheSameSessionAndHarness |  | PASSED |
| internal/store/sqlite | TestTurnsListNewestFirstWithTheirParticipantAttemptAndUsage |  | PASSED |
| tests/core | TestCompactedClaudeTurnStoresProvenTokensAsPartial |  | PASSED |
| tests/core | TestFailedTurnKeepsPartialUsage |  | PASSED |
| tests/core | TestInterruptedTurnKeepsPartialUsage |  | PASSED |
| tests/core | TestLostStreamKeepsPartialUsage |  | PASSED |
| tests/core | TestTokenLifecycle |  | PASSED |
| tests/core | TestUsageRecordedOnceWithUnknownsPreserved |  | PASSED |
| tests/execution | TestBudgetCapInsideATurnIsReportedAsTheBudget | 2 | PASSED |
| tests/execution | TestBudgetPolicyIsRecordedForEveryAttemptEvenWithoutABudget |  | PASSED |
| tests/execution | TestClaudeIncreasingInvocationUsageSurvivesResume |  | PASSED |
| tests/execution | TestHardBudgetRejectsHarnessWithoutCostOrNativeCapBeforeFirstTurn |  | PASSED |
| tests/execution | TestHardBudgetStopsBeforeTheNextTurnAndResumesAfterARaise |  | PASSED |
| tests/execution | TestHardBudgetWithoutReportedCostStopsInsteadOfPretendingToProtect |  | PASSED |
| tests/execution | TestReassignmentKeepsTheFirstAgentsHistoryAndSpend |  | PASSED |
| tests/execution | TestS6PausesAndBudgetStopsEndWithASummary | 1 | PASSED |
| tests/execution | TestUnreadableBudgetSettingsStopTheTurnInsteadOfFailingOpen |  | PASSED |
| tests/execution | TestUnreadableSettingsKeepRunningUnderAKnownWarnOnlyBudget |  | PASSED |
| tests/execution | TestWarnBudgetReportsAndNeverStops |  | PASSED |
| tests/observability | TestBackpressureAsksForRetryAndTheRetryStoresEachRecordOnce |  | PASSED |
| tests/observability | TestMetricsAreCountedNotStoredBecauseTheyCarryNoTrace |  | PASSED |
| tests/observability | TestProviderLogsCorrelateToTheTurnSpanWithoutTouchingTheUsageLedger |  | PASSED |
| tests/observability | TestProviderLogsWithoutTraceContextCorrelateThroughTheBoundSession |  | PASSED |
| tests/observability | TestProviderSpansBecomeChildrenAndUnknownTracesAreNeverInvented |  | PASSED |
| tests/observability | TestReceiverRejectsUnauthenticatedMalformedAndOversizedRequests |  | PASSED |
| tests/observability | TestTraceContextOutranksAmbiguousResumedSession |  | PASSED |
| tests/recovery | TestRestartRecoversTheUsageOfALostClaudeTurn |  | PASSED |
| tests/team | TestBudgetValidationAndGlobalDocumentRemoval |  | PASSED |
| tests/team | TestEachInvalidAgentAndBudgetValueHasItsOwnMessage |  | PASSED |

## G. UX & Observability

| Package | Test | Subtests | Status |
|---|---|---|---|
| internal/handler/desktop | TestKnowledgeErrorsSayWhatToCorrect |  | PASSED |
| internal/handler/otlp | TestReceiverAcceptsBothBearerForms | 8 | PASSED |
| internal/handler/otlp | TestReceiverAdmission | 7 | PASSED |
| internal/handler/otlp | TestReceiverGzip | 3 | PASSED |
| internal/pkg/erp | TestCatalogHasUniqueCodesAndMessages |  | PASSED |

## H. Security & Authorization

| Package | Test | Subtests | Status |
|---|---|---|---|
| internal/external/acpadapter | TestArchiveEntriesCannotEscapeTheInstallDirectory |  | PASSED |
| internal/external/agent | TestClaudeArgumentsPreserveNativePermissions |  | PASSED |
| internal/external/agent | TestCodexRedactsTokenAndChecksIdentity |  | PASSED |
| internal/external/agent | TestRedactLine | 9 | PASSED |
| internal/external/discovery | TestCodexAuthentication | 7 | PASSED |
| internal/external/remote | TestCreateDraftNeverBuildsOptionsFromInput |  | PASSED |
| internal/external/remote | TestParseRepository |  | PASSED |
| internal/external/remote | TestProviderErrorsPropagate |  | PASSED |
| internal/external/remote | TestRepositoryString |  | PASSED |
| internal/handler/mcp | TestErrorsRedactedAndRevocationRechecked |  | PASSED |
| internal/handler/mcp | TestHTTPBoundary | 7 | PASSED |
| internal/handler/mcp | TestMutationsReturnReceiptsWithoutEchoingContent | 2 | PASSED |
| internal/handler/mcp | TestOfficialSDKClient |  | PASSED |
| internal/handler/mcp | TestOversizedReviewNamesTheLimitWithoutEchoingContent | 2 | PASSED |
| internal/handler/mcp | TestProtocolAndPrincipal |  | PASSED |
| internal/handler/mcp | TestReadMessagesKeepsCursorAndIdentifiersWithoutRepeatingTheObjective |  | PASSED |
| internal/handler/mcp | TestRejectsForgedIdentityAndInvalidArguments | 9 | PASSED |
| internal/service/execution/runtime/environment | TestOversizedInstructionFilesIgnoresSymlinks |  | PASSED |
| internal/service/knowledge | TestSafeRelativePathRejectsEscapesAndGitMetadata |  | PASSED |
| internal/service/knowledge | TestStableKnowledgeRefreshDoesNotFollowReplacedDocumentSymlink |  | PASSED |
| internal/service/team/doctor | TestClaudeMCPInventoryRedactsConfiguration |  | PASSED |
| internal/service/team/doctor | TestCodexMCPInventoryRedactsConfiguration |  | PASSED |
| tests/execution | TestAHandoffCarriesNoCredential |  | PASSED |

## I. Packaging & App Lifecycle

| Package | Test | Subtests | Status |
|---|---|---|---|
| cmd | TestObservabilityLifecycle |  | PASSED |
| cmd | TestObservabilityPipelineStartsReceiverAndReportsHonestly |  | PASSED |
| cmd | TestObservabilityUnavailable |  | PASSED |
| cmd | TestTheDataDirectoryIsPrivate | 4 | PASSED |
| cmd | TestWailsBindingsExposeOnlyDesktopOperations |  | PASSED |
| config | TestACPIdleTimeoutConfiguration | 4 | PASSED |
| config | TestDeadlinesAndQuotaAreConfigurable |  | PASSED |
| config | TestSQLitePoolIsConfigurableWithinBounds |  | PASSED |
| config | TestTurnLimitsAreConfigurableWithinBounds |  | PASSED |
| internal/external/discovery | TestClaudeModelsComeFromTheCLIWithoutItsOwnDefault |  | PASSED |
| internal/external/discovery | TestClaudeModelsReportAFailedRequest |  | PASSED |
| internal/external/discovery | TestCodexModelsListOnlyVisibleCatalogEntries |  | PASSED |
| internal/external/discovery | TestFakeAppServer |  | PASSED |
| internal/external/discovery | TestMissingOverride |  | PASSED |
| internal/external/discovery | TestRelativeOverride |  | PASSED |
| internal/external/discovery | TestResolveCodexModel | 6 | PASSED |
| internal/external/discovery | TestScanCancelled |  | PASSED |
| internal/external/discovery | TestScanCodexStderr |  | PASSED |
| internal/external/discovery | TestUnsupportedAgent |  | PASSED |
| internal/pkg/buildinfo | TestFromBuildInfo | 4 | PASSED |
| internal/pkg/buildinfo | TestLinkTimeStamp |  | PASSED |
| tools | TestEveryTestFileBelongsToACodeFile |  | PASSED |
| tools | TestModuleBoundaries |  | PASSED |
| tools | TestProductionDependencyBoundaries |  | PASSED |

## Method and limits

- Source: the `Action` records of `go test -json`. A case is a top-level test function; subtests are counted, not listed.
- Group assignment is a mechanical classification by package path, refined by keywords in the test name (security, cost, migration, delivery, recovery). It is a navigation aid, not a claim that a case covers only that group; one case can serve several groups. The requirement-level mapping is the [traceability matrix](03-traceability-matrix.md).
- Group G is thin in automated Go tests (5) because dashboard behaviour is verified by the frontend suite (22 tests) and by the Owner's review of the real dashboard; scripted UI flows were not run.
- The 4 cases not run are skipped by their own precondition, not failed.
