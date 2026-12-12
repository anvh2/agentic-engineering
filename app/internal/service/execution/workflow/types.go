// Package issues executes Working issues through the native collaboration
// runtime: the assignee implements, an independent reviewer judges, and only
// the Director accepts. Execution checkpoints, native turns, messages, tasks, reviews and usage
// stay in the collaboration store.
package issues

import (
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	working "github.com/anvh2/agentic-engineering/app/internal/service/work/model"

	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	coordination "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
)

const (
	// ErrInvalidRequest wraps a reason the Director can fix.
	ErrInvalidRequest = erp.IssueInvalid
	// ErrNotFound means the issue has no execution in this app session.
	ErrNotFound = erp.IssueNotFound
	// ErrAlreadyRunning is the duplicate execution guard.
	ErrAlreadyRunning = erp.IssueRunning
	// ErrAwaitingDirector means a reviewed result waits for a decision.
	ErrAwaitingDirector = erp.IssueAwaitingDirector
	// ErrNotInReview means there is no reviewed result to accept.
	ErrNotInReview = erp.IssueNotInReview
	// ErrStale means the work changed during or after its review.
	ErrStale = erp.IssueStale
)

// Phase is the execution state of an issue.
type Phase string

const (
	PhasePreparing    Phase = "PREPARING"
	PhaseImplementing Phase = "IMPLEMENTING"
	PhaseReviewing    Phase = "REVIEWING"
	PhaseRevising     Phase = "REVISING"
	PhaseResponding   Phase = "RESPONDING"
	PhaseStopping     Phase = "STOPPING"
	PhaseAccepting    Phase = "ACCEPTING"
	PhaseInReview     Phase = "IN_REVIEW"
	PhaseAccepted     Phase = "ACCEPTED"
	PhaseStopped      Phase = "STOPPED"
	PhaseInterrupted  Phase = "INTERRUPTED"
	PhaseFailed       Phase = "FAILED"
	// PhaseQuarantined is shown for an execution whose record cannot be read.
	// It is never stored.
	PhaseQuarantined Phase = "QUARANTINED"
)

// Cause says why a run ended. The first cause stays recorded: a later event, such
// as a successful save after a failed one, never replaces it.
type Cause string

const (
	// CauseOwnerStop means the Director pressed Stop.
	CauseOwnerStop Cause = "OWNER_STOP"
	// CauseShutdown means the application was closed while the run was active.
	CauseShutdown Cause = "APPLICATION_SHUTDOWN"
	// CauseLimit means a turn reached a runtime limit (time, silence, repeated
	// failures or tool calls).
	CauseLimit Cause = "TURN_LIMIT"
	// CauseBudget means the Director's budget stopped a turn or kept the next
	// one from starting.
	CauseBudget Cause = "BUDGET"
	// CauseCheckpoint means the execution's progress could not be saved.
	CauseCheckpoint Cause = "CHECKPOINT_FAILURE"
	// CauseEscalation means the agents asked the Director for a decision: the
	// assignee reported a blocker outside its control, or the reviewer kept a
	// finding the assignee disputed. It is not an execution failure: the
	// attempt does not count toward the retry limit, and it resumes only with
	// the Director's decision.
	CauseEscalation Cause = "ESCALATION"
)

// StartRequest is what the Director's board knows about an issue.
type StartRequest struct {
	IssueID         string                  `json:"issueId"`
	IssueKey        string                  `json:"issueKey"`
	ProjectID       string                  `json:"projectId"`
	ProjectName     string                  `json:"projectName"`
	Title           string                  `json:"title"`
	Description     string                  `json:"description"`
	AssigneeID      string                  `json:"assigneeId"`
	ReviewerID      string                  `json:"reviewerId"`
	WorkspacePolicy working.WorkspacePolicy `json:"workspacePolicy"`
	CommitPolicy    working.CommitPolicy    `json:"commitPolicy"`
	// Repositories are every repository linked to the project; the first is the
	// primary working directory.
	Repositories []workspace.Repository `json:"repositories"`
	// Comments are Director comments written before the execution started.
	Comments []string `json:"comments"`
	// RequestID identifies one Director action. Repeating it returns the
	// execution it started instead of starting another attempt.
	RequestID string `json:"requestId"`
	// Fresh abandons the worktrees and native sessions of a failed, stopped or
	// interrupted execution and starts again. Earlier records are kept.
	Fresh bool `json:"fresh"`
}

// AgentRef is the configuration snapshot of an assigned Team agent.
type AgentRef struct {
	ID       string            `json:"id"`
	Name     string            `json:"name"`
	Username string            `json:"username"`
	Role     string            `json:"role"`
	Harness  string            `json:"harness"`
	Model    string            `json:"model"`
	Duty     coordination.Duty `json:"duty"`
}

// RepositoryState is one linked repository's workspace and captured change.
type RepositoryState struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Path       string `json:"path"`
	BaseCommit string `json:"baseCommit"`
	// AssigneeDir is the worktree both participants share. The name is the one
	// stored executions use.
	AssigneeDir    string           `json:"assigneeDir"`
	SnapshotCommit string           `json:"snapshotCommit"`
	Files          []workspace.File `json:"files"`
	Patch          string           `json:"patch"`
	PatchTruncated bool             `json:"patchTruncated"`
	PatchSHA256    string           `json:"patchSha256"`
	PatchPath      string           `json:"patchPath"`
	// Delivery says how the approved change relates to the selected checkout.
	Delivery workspace.Delivery `json:"delivery"`
}

// Usage is one model's provider-reported usage in one run. Nil means the
// harness did not report it.
type Usage struct {
	Model         string `json:"model"`
	UncachedInput *int64 `json:"uncachedInput"`
	Reasoning     *int64 `json:"reasoning"`
	CostKind      string `json:"costKind"`
	InputTokens   *int64 `json:"inputTokens"` // includes cache reads and writes
	CacheRead     *int64 `json:"cacheRead"`
	CacheWrite    *int64 `json:"cacheWrite"`
	Output        *int64 `json:"outputTokens"`
	// CostUSD is the harness's own API-equivalent estimate.
	CostUSD *float64 `json:"costUsd"`
	// PeakContext is the largest input context one request carried. Unlike
	// InputTokens, which sums every request, it is what the model held at once.
	PeakContext *int64 `json:"peakContext"`
	// Partial marks usage that covers only part of the turn (#125): the
	// counters are a lower bound and the turn is not fully measured.
	Partial bool `json:"partial,omitempty"`
}

// Run is one native turn.
type Run struct {
	TurnID string `json:"turnId"`
	// Attempt is the execution attempt the turn ran in; Current says it is the
	// view's current one. Earlier attempts' runs stay as history.
	Attempt   int                  `json:"attempt"`
	Current   bool                 `json:"current"`
	Context   agent.ContextMetrics `json:"context"`
	Duty      coordination.Duty    `json:"duty"`
	AgentID   string               `json:"agentId"`
	AgentName string               `json:"agentName"`
	Harness   string               `json:"harness"`
	// RequestedModel is what the runtime asked the harness for; empty means it
	// delegated to the harness default. EffectiveModel is what the native stream
	// reported it ran, and ModelCheck how the two agree (see agent.CheckModel).
	// BinaryVersion is the native CLI version resolved before the turn.
	RequestedModel   string `json:"requestedModel,omitempty"`
	EffectiveModel   string `json:"effectiveModel,omitempty"`
	ModelCheck       string `json:"modelCheck,omitempty"`
	ConfiguredEffort string `json:"configuredEffort,omitempty"`
	RequestedEffort  string `json:"requestedEffort,omitempty"`
	EffectiveEffort  string `json:"effectiveEffort,omitempty"`
	EffortCheck      string `json:"effortCheck,omitempty"`
	BinaryVersion    string `json:"binaryVersion,omitempty"`
	// NativeProfile is the profile the turn really ran with (NATIVE or LEAN).
	NativeProfile string `json:"nativeProfile,omitempty"`
	// Transport is how the turn reached the harness. Every turn now runs as
	// PROCESS (one process per turn). Runs recorded before persistent sessions
	// were removed may hold PERSISTENT or FALLBACK, with TransportReason,
	// UsageUnverified and ProcessRoute; they are kept to display that history
	// and are no longer written.
	Transport       string `json:"transport,omitempty"`
	TransportReason string `json:"transportReason,omitempty"`
	UsageUnverified bool   `json:"usageUnverified,omitempty"`
	ProcessRoute    string `json:"processRoute,omitempty"`
	// CommandTelemetry is how completely the turn's commands were observed:
	// STREAM_COMPLETE, RECONCILED (commands the native stream missed were added
	// from Codex's own session record), PARTIAL or UNAVAILABLE. Empty means not
	// assessed. The reason explains PARTIAL and UNAVAILABLE.
	CommandTelemetry       string  `json:"commandTelemetry,omitempty"`
	CommandTelemetryReason string  `json:"commandTelemetryReason,omitempty"`
	CommandsReconciled     int     `json:"commandsReconciled,omitempty"`
	Purpose                string  `json:"purpose"`
	State                  string  `json:"state"` // running, succeeded, failed, interrupted
	StartedAt              string  `json:"startedAt"`
	EndedAt                string  `json:"endedAt"`
	Error                  string  `json:"error"`
	FinalText              string  `json:"finalText"`
	Events                 int     `json:"events"`
	ToolFailures           int     `json:"toolFailures"`
	Usage                  []Usage `json:"usage"`
	KnowledgeVersion       string  `json:"knowledgeVersion"`
	KnowledgeRevision      string  `json:"knowledgeRevision"`
	EvidencePath           string  `json:"evidencePath"`
	EvidenceSHA256         string  `json:"evidenceSha256"`
	NativeSessionID        string  `json:"nativeSessionId"`
}

// Command is a shell command observed in a native event stream.
type Command struct {
	TurnID     string            `json:"turnId"`
	Duty       coordination.Duty `json:"duty"`
	AgentName  string            `json:"agentName"`
	Command    string            `json:"command"`
	ExitCode   *int              `json:"exitCode"`
	Failed     bool              `json:"failed"`
	Succeeded  bool              `json:"succeeded"`
	Background bool              `json:"background"`
	// Test marks commands that look like a test run. The exit status is that
	// of the whole shell command.
	Test   bool   `json:"test"`
	Output string `json:"output"`
	At     string `json:"at"`
	// Source is "codex-rollout" for a command the native stream did not report and
	// the app recovered from Codex's own session record; empty means the stream.
	Source string `json:"source,omitempty"`
	// BatchIndex and BatchSize place a command inside a Codex code-mode call that
	// ran several; BatchSize is 0 outside one.
	BatchIndex int `json:"batchIndex,omitempty"`
	BatchSize  int `json:"batchSize,omitempty"`
}

// Activity is one lifecycle or native action event.
type Activity struct {
	Seq   int    `json:"seq"`
	At    string `json:"at"`
	Kind  string `json:"kind"`
	Actor string `json:"actor"`
	Text  string `json:"text"`
}

// Message is a durable collaboration message.
type Message struct {
	Attempt int    `json:"attempt"` // Zero means no durable attempt attribution.
	Seq     int64  `json:"seq"`
	From    string `json:"from"`
	To      string `json:"to"`
	Body    string `json:"body"`
	At      string `json:"at"`
	// RequestID is the Director action that wrote the message; empty for agents.
	RequestID string `json:"requestId,omitempty"`
	// FromName, FromHarness and FromDuty identify the sending participant as it
	// was in the message's objective, even after the Team changes.
	FromName    string `json:"fromName,omitempty"`
	FromHarness string `json:"fromHarness,omitempty"`
	FromDuty    string `json:"fromDuty,omitempty"`
	// Deliveries say, for a Director message, what became of it for each
	// recipient. They are empty for agent messages and for messages written
	// before deliveries were recorded.
	Deliveries []MessageDelivery `json:"deliveries,omitempty"`
}

// MessageDelivery is a Director message's state for one recipient: queued for
// the participant's next turn, delivered by a turn that succeeded, or failed
// because that turn failed. A failed message is delivered again when the
// execution is retried.
type MessageDelivery struct {
	// Recipient is the participant's username.
	Recipient string `json:"recipient"`
	Status    string `json:"status"`
	Error     string `json:"error,omitempty"`
}

// Execution is the full view of one issue's execution.
type Execution struct {
	IssueID   string `json:"issueId"`
	IssueKey  string `json:"issueKey"`
	ProjectID string `json:"projectId"`
	Title     string `json:"title"`
	Phase     Phase  `json:"phase"`
	Active    bool   `json:"active"`
	Detail    string `json:"detail"`
	Error     string `json:"error"`
	// Cause is the first reason the last run ended; empty while one runs or
	// when no cause was recorded.
	Cause   Cause `json:"cause,omitempty"`
	Attempt int   `json:"attempt"`
	// SettlementPending means the accepted task is durable but its objective,
	// sessions or temporary knowledge cleanup still need reconciliation.
	SettlementPending bool `json:"settlementPending"`
	// FirstAttempt is the attempt that began the current worktrees; the retry
	// limit counts from it.
	FirstAttempt int `json:"firstAttempt"`
	// EscalatedAttempts are the attempts that ended in an escalation to the
	// Director, in order. The retry limit does not count them.
	EscalatedAttempts []int `json:"escalatedAttempts,omitempty"`
	// Metrics totals the runs of the current attempt apart from earlier ones.
	Metrics         Metrics            `json:"metrics"`
	ReviewRounds    int                `json:"reviewRounds"`
	MaxReviewRounds int                `json:"maxReviewRounds"`
	PendingComments int                `json:"pendingComments"`
	ObjectiveID     string             `json:"objectiveId"`
	Assignee        AgentRef           `json:"assignee"`
	Reviewer        AgentRef           `json:"reviewer"`
	Repositories    []RepositoryState  `json:"repositories"`
	Runs            []Run              `json:"runs"`
	Commands        []Command          `json:"commands"`
	Activity        []Activity         `json:"activity"`
	Messages        []Message          `json:"messages"`
	Reviews         []collmodel.Review `json:"reviews"`
	// Submission is the assignee's latest handoff, as the reviewer received it.
	Submission     string `json:"submission,omitempty"`
	ApprovedReview string `json:"approvedReview"`
	AcceptedAt     string `json:"acceptedAt"`
	AcceptNote     string `json:"acceptNote"`
	UpdatedAt      string `json:"updatedAt"`
}

// CommentResult tells the Director what happens to a comment.
type CommentResult struct {
	// Delivery is started, queued, on_retry or recorded.
	Delivery   string   `json:"delivery"`
	Recipients []string `json:"recipients"` // agent handles mentioned
}
