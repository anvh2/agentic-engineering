// Package erp (error repository) defines the public errors shared by desktop and MCP handlers.
package erp

import (
	"errors"
)

type Code uint16

const (
	Internal Code = iota + 1
	NotReady
	Unauthenticated
	NotFound
	Conflict
	InvalidArgument
	Forbidden
	WakeBudgetExhausted
	IssueInvalid
	IssueNotFound
	IssueRunning
	IssueAwaitingDirector
	IssueNotInReview
	IssueStale
	IssueExecutionFailed
	KnowledgeFailed
	TerminalFailed
	IssueAssignmentRequired
	IssueKnowledgeRequired
	IssueRepositoryRequired
	IssueRetryChanged
	IssueAttemptsExhausted
	IssueModelUnavailable
	IssueHarnessUnavailable
	IssueWorkspaceDirty
	IssueWorkspaceChanged
	IssueWorkspaceBusy
	IssueCommitPolicy
	IssueNativeRunFailed
	IssueHandoffIncomplete
	IssueNoChange
	IssueReviewMissing
	IssueUnverified
	IssueReviewRounds
	AgentBusy
	AgentReferenced
	IssuePreflightFailed
	IssueBudgetReached
	IssueReviewBlocked
	IssueBudgetUnverifiable
	IssueRequirementAmbiguous
	AgentEffortUnsupported
	IssueOwnerVerification
	IssueReviewUnresolved
	IssueSettlementPending
	DeliveryInvalid
	DeliveryPlanChanged
	DeliveryNotAuthorized
	DeliveryNotFound
	DeliveryNotMergeable
	DeliveryRetryRefused
	DeliverySnapshotChanged
	DeliveryFailed
	KnowledgeInvalidURL
	KnowledgeInvalidRef
	KnowledgeInvalidJSON
	KnowledgeInvalidManifest
	KnowledgeTooLarge
	IssueCompletionReason
	IssueCompletionNotFailed
	end
)

var messages = [end]string{
	Internal:                  "internal error",
	NotReady:                  "desktop is not ready",
	Unauthenticated:           "unauthenticated",
	NotFound:                  "not found",
	Conflict:                  "conflict",
	InvalidArgument:           "invalid argument",
	Forbidden:                 "forbidden",
	WakeBudgetExhausted:       "wake budget exhausted",
	IssueInvalid:              "invalid issue execution request",
	IssueNotFound:             "issue has no execution",
	IssueRunning:              "issue is already being executed",
	IssueAwaitingDirector:     "issue is in review and waits for the Director",
	IssueNotInReview:          "only an independently reviewed issue can be accepted",
	IssueStale:                "implementation changed after review approval",
	IssueExecutionFailed:      "issue execution failed; see application diagnostics",
	KnowledgeFailed:           "unable to complete the requested knowledge operation",
	TerminalFailed:            "unable to open the native harness in Terminal",
	IssueAssignmentRequired:   "select a configured assignee and a different configured reviewer",
	IssueKnowledgeRequired:    "connect engineering knowledge before running the issue",
	IssueRepositoryRequired:   "link the project to an existing Git repository root",
	IssueRetryChanged:         "retry needs the original agents, repositories, workspace policy and issue scope; start fresh to apply changes",
	IssueAttemptsExhausted:    "this issue reached its retry limit; start fresh to continue",
	IssueModelUnavailable:     "the configured model is not available to this account; choose a listed model or Default and retry",
	IssueHarnessUnavailable:   "the native harness login could not be verified",
	IssueWorkspaceDirty:       "the current checkout has uncommitted changes; commit or move them before running",
	IssueWorkspaceChanged:     "an execution worktree is missing or was changed; resolve it before retrying",
	IssueWorkspaceBusy:        "another execution or a still running native process holds this workspace",
	IssueCommitPolicy:         "HEAD or branch changed under the no commits policy",
	IssueNativeRunFailed:      "the native turn failed; see the run evidence",
	IssueHandoffIncomplete:    "the assignee did not submit the task and hand it off to the reviewer",
	IssueNoChange:             "the assignee submitted no change in any linked repository",
	IssueReviewMissing:        "the reviewer did not record a verdict",
	IssueUnverified:           "the review did not establish every acceptance criterion",
	IssueReviewRounds:         "review rounds are exhausted; comment with guidance and retry",
	AgentBusy:                 "the agent is part of a running execution; stop it first",
	AgentReferenced:           "the agent has issues, runs or chats on record; deactivate it instead of deleting it",
	IssuePreflightFailed:      "the execution environment does not meet a requirement; see the failure details in the Issue Execution Log",
	IssueReviewBlocked:        "the reviewer could not verify the change because of its environment, not because of a defect; fix the environment and retry",
	IssueRequirementAmbiguous: "the reviewer could not decide an acceptance criterion as written; clarify the criterion, then retry to review the same change",
	IssueOwnerVerification:    "the reviewer found nothing the agents can fix; the remaining criteria need evidence only the Director can access: verify them, then retry to review the same change or comment with guidance",
	IssueReviewUnresolved:     "the reviewer rejected the same unchanged change again and the agents made no further progress; read the execution summary, decide, then comment with guidance and retry",
	IssueSettlementPending:    "the change was accepted, but closing its sessions is incomplete; retry Accept or restart the application to reconcile it",
	AgentEffortUnsupported:    "the agent's reasoning effort is not supported by its harness: Claude accepts low, medium or high, Codex a lowercase effort its model advertises; clear it to use the native default",
	IssueBudgetUnverifiable:   "the budget could not be verified before the next turn, so a hard budget cannot be promised; retry, or switch the budget to warn only",
	IssueBudgetReached:        "the issue reached the Director's budget before the next turn; raise the budget or switch it to warn only, then retry",
	DeliveryInvalid:           "the delivery request is invalid; review the delivery plan and try again",
	DeliveryPlanChanged:       "the delivery plan changed after you reviewed it; review it again before accepting",
	DeliveryNotAuthorized:     "this delivery needs your explicit authorization for remote operations",
	DeliveryNotFound:          "the issue has no delivery for this repository",
	DeliveryNotMergeable:      "the pull request does not meet every merge requirement for its exact reviewed head",
	DeliveryRetryRefused:      "this repository delivery cannot be retried in its current state; read its recovery details",
	DeliverySnapshotChanged:   "the reviewed snapshot changed; the change needs a new review before it can be delivered",
	DeliveryFailed:            "delivery failed; see the repository's delivery activity",
	KnowledgeInvalidURL:       "enter an HTTPS github.com repository URL, such as https://github.com/owner/repository, optionally ending in /tree/<branch> or /releases/tag/<tag>",
	KnowledgeInvalidRef:       "the branch or tag name is not valid; choose one from the list or check its spelling",
	KnowledgeInvalidJSON:      "the pasted text is not valid JSON; paste the complete knowledge pack JSON (at most 8 MiB)",
	KnowledgeInvalidManifest:  "the knowledge pack manifest is unsupported or incomplete: it needs schema version 1, an ID, and 1 to 500 entries with unique IDs, safe relative paths and their content",
	KnowledgeTooLarge:         "the knowledge source exceeds the download size limit; use a smaller repository or raise AE_KNOWLEDGE_MAX_BYTES",
	IssueCompletionReason:     "manual completion needs a reason of at most 2000 bytes",
	IssueCompletionNotFailed:  "only an issue whose execution failed can be completed manually",
}

func (code Code) Error() string {
	if code == 0 || code >= end {
		return messages[Internal]
	}
	return messages[code]
}

// Public exposes only catalog messages even when an error carries a private cause.
func Public(err error) Code {
	var code Code
	if errors.As(err, &code) {
		return code
	}
	return Internal
}
