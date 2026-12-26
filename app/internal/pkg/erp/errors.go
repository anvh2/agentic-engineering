package erp

import (
	"errors"
	"fmt"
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
	IssueNothingToContinue
	IssueContinueChanged
	IssueReviewerWroteWork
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
	IssueReviewRounds
	AgentBusy
	AgentReferenced
	IssuePreflightFailed
	IssueBudgetReached
	IssueBudgetUnverifiable
	AgentEffortUnsupported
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
	IssueCompletionNotAllowed
	RepositoryPathInvalid
	AgentNameInvalid
	AgentUsernameInvalid
	AgentUsernameTaken
	AgentRoleRequired
	AgentHarnessInvalid
	BudgetInvalid
	SettingInvalid
	HarnessPathInvalid
	IssueTitleRequired
	IssueTextTooLong
	CommentLengthInvalid
	CommentRequestInvalid
	CommentTargetInvalid
	CommentNeedsReopen
	CommentNotAccepted
	AcceptNoteTooLong
	IssueRecordUnreadable
	WorkingFolderUnavailable
	HarnessLoginUnverified
	TurnTimeReached
	TurnSilent
	TurnFailureRepeated
	TurnToolCallsReached
	IssueCheckpointFailed
	TurnBudgetReached
	IssueEscalationNeedsDecision
	IssueProviderLimited
	IssueProviderUnavailable
	DeliveryStatusUnavailable
	AppNewerDatabase
	AppAlreadyRunning
	RepositoryInUse
	IssueScopeInvalid
	IssueBaseBranchMissing
	WorkspaceTerminalFailed
	WorkspacePathUnavailable
	WorkspaceFileUnpreviewable
	WorkspaceGitUnavailable
	end
)

var messages = [end]string{
	Internal:                     "internal error",
	NotReady:                     "desktop is not ready",
	Unauthenticated:              "unauthenticated",
	NotFound:                     "not found",
	Conflict:                     "conflict",
	InvalidArgument:              "invalid argument",
	Forbidden:                    "forbidden",
	IssueInvalid:                 "invalid issue execution request",
	IssueNotFound:                "issue has no execution",
	IssueRunning:                 "issue is already being executed",
	IssueAwaitingDirector:        "issue is in review and waits for the Director",
	IssueNotInReview:             "only an independently reviewed issue can be accepted",
	IssueStale:                   "the worktree changed during or after its review, so that review no longer applies; the execution log names the files: retry to continue from the changed worktree",
	IssueExecutionFailed:         "issue execution failed; the cause is in the Antra log (Application Support/agentic-engineering/v2/antra.log)",
	KnowledgeFailed:              "unable to complete the requested knowledge operation",
	TerminalFailed:               "unable to open the native harness in Terminal",
	IssueAssignmentRequired:      "select a configured assignee and a different configured reviewer",
	IssueKnowledgeRequired:       "connect engineering knowledge before running the issue",
	IssueRepositoryRequired:      "link the project to an existing Git repository root",
	IssueRetryChanged:            "retry needs the original agents, repositories, workspace policy and base branch; choose Continue to keep the work with other agents, or Start fresh to apply the other changes",
	IssueNothingToContinue:       "there is no earlier work to continue; start the execution instead",
	IssueContinueChanged:         "the work can only continue with the repositories, workspace policy, commit policy and base branch it began with; restore them on the issue, or choose Start fresh",
	IssueReviewerWroteWork:       "the chosen reviewer implemented part of this work, so its review would not be independent; choose another reviewer, or start fresh",
	IssueAttemptsExhausted:       "this issue reached its retry limit; choose Continue to keep the work in a new execution, or Start fresh",
	IssueModelUnavailable:        "the configured model is not available to this account; choose a listed model or Default and retry",
	IssueProviderLimited:         "the model provider's usage or rate limit was reached; wait for it to reset (the run evidence shows when) and retry",
	IssueProviderUnavailable:     "the model provider was temporarily unavailable; the partial work is kept, retry when it answers again",
	IssueHarnessUnavailable:      "the native harness login could not be verified",
	IssueWorkspaceDirty:          "the current checkout has uncommitted changes; commit or move them before running",
	IssueWorkspaceChanged:        "an execution worktree is missing or was changed; resolve it before retrying",
	IssueWorkspaceBusy:           "another execution or a still running native process holds this workspace",
	IssueCommitPolicy:            "HEAD or branch changed under the no commits policy",
	IssueNativeRunFailed:         "the native turn failed; see the run evidence",
	IssueHandoffIncomplete:       "the assignee reported that it could not finish, so nothing was handed to the reviewer",
	IssueNoChange:                "the assignee submitted no change in any linked repository",
	IssueReviewMissing:           "the reviewer did not record a verdict",
	IssueReviewRounds:            "review rounds are exhausted; comment with guidance and retry",
	AgentBusy:                    "the agent is part of a running execution; stop it first",
	AgentReferenced:              "the agent has issues, runs or chats on record; deactivate it instead of deleting it",
	IssuePreflightFailed:         "the execution environment does not meet a requirement; see the failure details in the Issue Execution Log",
	IssueReviewUnresolved:        "the reviewer rejected the same unchanged change again and the agents made no further progress; read the execution summary, decide, then comment with guidance and retry",
	IssueSettlementPending:       "the change was accepted, but closing its sessions is incomplete; retry Accept or restart the application to reconcile it",
	AgentEffortUnsupported:       "the agent's reasoning effort is not supported by its harness: Claude accepts low, medium or high, Codex a lowercase effort its model advertises; clear it to use the native default",
	IssueBudgetUnverifiable:      "the budget could not be verified before the next turn, so a hard budget cannot be promised; retry if the reason is a read failure, otherwise switch the budget to warn only to continue",
	IssueBudgetReached:           "the issue reached the Director's budget before the next turn; raise the budget or switch it to warn only, then retry",
	DeliveryInvalid:              "the delivery request is invalid; review the delivery plan and try again",
	DeliveryPlanChanged:          "the delivery plan changed after you reviewed it; review it again before accepting",
	DeliveryNotAuthorized:        "this delivery needs your explicit authorization for remote operations",
	DeliveryNotFound:             "the issue has no delivery for this repository",
	DeliveryNotMergeable:         "the pull request does not meet every merge requirement for its exact reviewed head",
	DeliveryRetryRefused:         "this repository delivery cannot be retried in its current state; read its recovery details",
	DeliverySnapshotChanged:      "the reviewed snapshot changed; the change needs a new review before it can be delivered",
	DeliveryFailed:               "delivery failed; see the repository's delivery activity",
	KnowledgeInvalidURL:          "enter an HTTPS github.com repository URL, such as https://github.com/owner/repository, optionally ending in /tree/<branch> or /releases/tag/<tag>",
	KnowledgeInvalidRef:          "the branch or tag name is not valid; choose one from the list or check its spelling",
	KnowledgeInvalidJSON:         "the pasted text is not valid JSON; paste the complete knowledge pack JSON (at most 8 MiB)",
	KnowledgeInvalidManifest:     "the knowledge pack manifest is unsupported or incomplete: it needs schema version 1, an ID, and 1 to 500 entries with unique IDs, safe relative paths and their content",
	KnowledgeTooLarge:            "the knowledge source exceeds the download size limit; use a smaller repository or raise AE_KNOWLEDGE_MAX_BYTES",
	IssueCompletionReason:        "a manual completion reason is at most 2000 bytes",
	IssueCompletionNotAllowed:    "the execution is still running: stop it, and wait until it has stopped, before moving the issue to Done",
	RepositoryPathInvalid:        "the repository path is not an existing Git repository root; use the absolute path of the folder that contains .git",
	AgentNameInvalid:             "enter an agent name of at most 80 bytes",
	AgentUsernameInvalid:         "use a username of up to 40 lowercase letters, digits, - or _ that starts with a letter; human and system are reserved",
	AgentUsernameTaken:           "that username belongs to another agent, active or deactivated; choose another",
	AgentRoleRequired:            "choose a role for the agent",
	AgentHarnessInvalid:          "choose Claude or Codex as the agent's harness",
	BudgetInvalid:                "enter a budget between 0 and 100,000,000 USD",
	SettingInvalid:               "choose one of the offered values for this setting",
	HarnessPathInvalid:           "use the absolute path of the harness executable, or one starting with ~/",
	IssueTitleRequired:           "enter a title for the issue",
	IssueTextTooLong:             "the title and description are longer than an issue can hold; shorten them",
	CommentLengthInvalid:         "a message needs 1 byte to 16 KiB of text",
	CommentRequestInvalid:        "the message has no valid request identifier; reload the application and send it again",
	CommentTargetInvalid:         "the message is addressed to an attempt or participant that is not current; reload the conversation",
	CommentNeedsReopen:           "reopen the issue before commenting",
	CommentNotAccepted:           "the execution is not accepting messages in its current state",
	AcceptNoteTooLong:            "the acceptance note is too long; shorten it",
	IssueRecordUnreadable:        "this issue's execution record cannot be read, so the execution is set aside: nothing resumes, retries or delivers it, and its record and worktrees are unchanged; restart with a version of the application that can read it, or continue the work in a new issue",
	WorkingFolderUnavailable:     "the working folder does not exist or cannot be opened; link the project to an existing repository, or chat from another project",
	HarnessLoginUnverified:       "the native CLI was not found or its login could not be verified; check it on the Team page, or sign in with the CLI in Terminal",
	TurnTimeReached:              "the turn reached its time limit and was stopped; the partial work is kept: read the execution log, then comment with guidance and retry",
	TurnSilent:                   "the agent reported nothing for too long with no command running, so the turn was stopped; the partial work is kept: read the execution log, then comment with guidance and retry",
	TurnFailureRepeated:          "the agent repeated the same failing command without changing anything, so the turn was stopped; the partial work is kept: read the execution log, then comment with guidance and retry",
	TurnToolCallsReached:         "the turn reached its limit of tool calls and was stopped; the partial work is kept: read the execution log, then comment with guidance and retry",
	IssueCheckpointFailed:        "the application could not save the execution's progress to its database (for example the disk was full or busy), so the run was stopped to protect the record; the partial work and recorded usage are kept: check free disk space and system load, then retry to resume",
	IssueEscalationNeedsDecision: "the agents escalated a decision to you; write your decision as a comment to the assignee or the reviewer, then retry, or choose Start fresh",
	TurnBudgetReached:            "the turn used what was left of the Director's budget and its harness stopped it; the partial work and the reported usage are kept: raise the budget or switch it to warn only, then retry",
	DeliveryStatusUnavailable:    "GitHub could not be read for this pull request; check that the gh CLI is signed in and online, then check again",
	AppNewerDatabase:             "this Antra data was written by a newer version of Antra; install that version or a newer one to open it (the data is unchanged)",
	AppAlreadyRunning:            "Antra is already running, or an agent turn from an earlier run still holds its data; quit the other Antra and open it again",
	RepositoryInUse:              "the repository is still used by an unfinished execution, so it stays linked; accept or cancel that issue's execution, or finish its delivery, then unlink the repository",
	IssueScopeInvalid:            "choose repositories linked to the issue's project and a base branch name Git accepts; a base branch needs an isolated workspace",
	IssueBaseBranchMissing:       "a repository has no branch with the issue's base branch name; fetch it or choose another base branch",
	WorkspaceTerminalFailed:      "integrated terminal operation failed; close the terminal and try again (see the Antra log)",
	WorkspacePathUnavailable:     "this path is excluded from Workspace browsing, or it no longer exists in the checkout",
	WorkspaceFileUnpreviewable:   "the file type is unsupported or exceeds the preview limit (256 KiB text; 8 MiB supported images)",
	WorkspaceGitUnavailable:      "Git status could not be read for this checkout; check that the folder is still a Git repository",
}

func (code Code) Error() string {
	if code == 0 || code >= end {
		return messages[Internal]
	}
	return messages[code]
}

func Invalid(reason Code) error {
	return fmt.Errorf("%w: %w", reason, IssueInvalid)
}

func Public(err error) Code {
	var code Code
	if errors.As(err, &code) {
		return code
	}
	return Internal
}

func Invalidf(format string, a ...any) error {
	return fmt.Errorf("%w: %s", InvalidArgument, fmt.Sprintf(format, a...))
}

func Conflictf(format string, a ...any) error {
	return fmt.Errorf("%w: %s", Conflict, fmt.Sprintf(format, a...))
}
