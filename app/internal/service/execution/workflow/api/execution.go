package workflow

import (
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	collaborationapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/api"
	configuration "github.com/anvh2/agentic-engineering/app/internal/service/configuration/model"
	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	workmodel "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
)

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
	PhaseQuarantined  Phase = "QUARANTINED"
)

type Cause string

const (
	CauseOwnerStop  Cause = "OWNER_STOP"
	CauseShutdown   Cause = "APPLICATION_SHUTDOWN"
	CauseLimit      Cause = "TURN_LIMIT"
	CauseBudget     Cause = "BUDGET"
	CauseCheckpoint Cause = "CHECKPOINT_FAILURE"
	CauseEscalation Cause = "ESCALATION"
)

type StartRequest struct {
	IssueID         string                    `json:"issueId"`
	IssueKey        string                    `json:"issueKey"`
	ProjectID       string                    `json:"projectId"`
	ProjectName     string                    `json:"projectName"`
	Title           string                    `json:"title"`
	Description     string                    `json:"description"`
	AssigneeID      string                    `json:"assigneeId"`
	ReviewerID      string                    `json:"reviewerId"`
	WorkspacePolicy workmodel.WorkspacePolicy `json:"workspacePolicy"`
	CommitPolicy    workmodel.CommitPolicy    `json:"commitPolicy"`
	Repositories    []workspace.Repository    `json:"repositories"`
	Comments        []string                  `json:"comments"`
	RequestID       string                    `json:"requestId"`
	Fresh           bool                      `json:"fresh"`
}

type AgentRef struct {
	ID       string            `json:"id"`
	Name     string            `json:"name"`
	Username string            `json:"username"`
	Role     string            `json:"role"`
	Harness  string            `json:"harness"`
	Model    string            `json:"model"`
	Duty     runtimemodel.Duty `json:"duty"`
}

type RepositoryState struct {
	ID             string             `json:"id"`
	Name           string             `json:"name"`
	Path           string             `json:"path"`
	BaseCommit     string             `json:"baseCommit"`
	AssigneeDir    string             `json:"assigneeDir"`
	SnapshotCommit string             `json:"snapshotCommit"`
	Files          []workspace.File   `json:"files"`
	Patch          string             `json:"patch"`
	PatchTruncated bool               `json:"patchTruncated"`
	PatchSHA256    string             `json:"patchSha256"`
	PatchPath      string             `json:"patchPath"`
	Delivery       workspace.Delivery `json:"delivery"`
}

type Usage struct {
	Model         string   `json:"model"`
	UncachedInput *int64   `json:"uncachedInput"`
	Reasoning     *int64   `json:"reasoning"`
	CostKind      string   `json:"costKind"`
	InputTokens   *int64   `json:"inputTokens"`
	CacheRead     *int64   `json:"cacheRead"`
	CacheWrite    *int64   `json:"cacheWrite"`
	Output        *int64   `json:"outputTokens"`
	CostUSD       *float64 `json:"costUsd"`
	PeakContext   *int64   `json:"peakContext"`
	Partial       bool     `json:"partial,omitempty"`
}

type Run struct {
	TurnID                 string                      `json:"turnId"`
	Attempt                int                         `json:"attempt"`
	Current                bool                        `json:"current"`
	Context                agent.ContextMetrics        `json:"context"`
	Duty                   runtimemodel.Duty           `json:"duty"`
	AgentID                string                      `json:"agentId"`
	AgentName              string                      `json:"agentName"`
	Harness                string                      `json:"harness"`
	RequestedModel         string                      `json:"requestedModel,omitempty"`
	EffectiveModel         string                      `json:"effectiveModel,omitempty"`
	ModelCheck             string                      `json:"modelCheck,omitempty"`
	ConfiguredEffort       string                      `json:"configuredEffort,omitempty"`
	RequestedEffort        string                      `json:"requestedEffort,omitempty"`
	EffectiveEffort        string                      `json:"effectiveEffort,omitempty"`
	EffortCheck            string                      `json:"effortCheck,omitempty"`
	BinaryVersion          string                      `json:"binaryVersion,omitempty"`
	NativeProfile          configuration.NativeProfile `json:"nativeProfile,omitempty"`
	Transport              string                      `json:"transport,omitempty"`
	TransportReason        string                      `json:"transportReason,omitempty"`
	UsageUnverified        bool                        `json:"usageUnverified,omitempty"`
	ProcessRoute           string                      `json:"processRoute,omitempty"`
	CommandTelemetry       string                      `json:"commandTelemetry,omitempty"`
	CommandTelemetryReason string                      `json:"commandTelemetryReason,omitempty"`
	CommandsReconciled     int                         `json:"commandsReconciled,omitempty"`
	Purpose                string                      `json:"purpose"`
	State                  string                      `json:"state"`
	StartedAt              string                      `json:"startedAt"`
	EndedAt                string                      `json:"endedAt"`
	Error                  string                      `json:"error"`
	FinalText              string                      `json:"finalText"`
	Events                 int                         `json:"events"`
	ToolFailures           int                         `json:"toolFailures"`
	Usage                  []Usage                     `json:"usage"`
	KnowledgeVersion       string                      `json:"knowledgeVersion"`
	KnowledgeRevision      string                      `json:"knowledgeRevision"`
	EvidencePath           string                      `json:"evidencePath"`
	EvidenceSHA256         string                      `json:"evidenceSha256"`
	NativeSessionID        string                      `json:"nativeSessionId"`
}

type Command struct {
	TurnID     string            `json:"turnId"`
	Duty       runtimemodel.Duty `json:"duty"`
	AgentName  string            `json:"agentName"`
	Command    string            `json:"command"`
	ExitCode   *int              `json:"exitCode"`
	Failed     bool              `json:"failed"`
	Succeeded  bool              `json:"succeeded"`
	Background bool              `json:"background"`
	Test       bool              `json:"test"`
	Output     string            `json:"output"`
	At         string            `json:"at"`
	Source     string            `json:"source,omitempty"`
	BatchIndex int               `json:"batchIndex,omitempty"`
	BatchSize  int               `json:"batchSize,omitempty"`
}

type Activity struct {
	Seq   int    `json:"seq"`
	At    string `json:"at"`
	Kind  string `json:"kind"`
	Actor string `json:"actor"`
	Text  string `json:"text"`
}

type Execution struct {
	IssueID           string                                 `json:"issueId"`
	IssueKey          string                                 `json:"issueKey"`
	ProjectID         string                                 `json:"projectId"`
	Title             string                                 `json:"title"`
	Phase             Phase                                  `json:"phase"`
	Active            bool                                   `json:"active"`
	Detail            string                                 `json:"detail"`
	Error             string                                 `json:"error"`
	Cause             Cause                                  `json:"cause,omitempty"`
	Attempt           int                                    `json:"attempt"`
	SettlementPending bool                                   `json:"settlementPending"`
	FirstAttempt      int                                    `json:"firstAttempt"`
	EscalatedAttempts []int                                  `json:"escalatedAttempts,omitempty"`
	Metrics           Metrics                                `json:"metrics"`
	ReviewRounds      int                                    `json:"reviewRounds"`
	MaxReviewRounds   int                                    `json:"maxReviewRounds"`
	PendingComments   int                                    `json:"pendingComments"`
	ObjectiveID       string                                 `json:"objectiveId"`
	Assignee          AgentRef                               `json:"assignee"`
	Reviewer          AgentRef                               `json:"reviewer"`
	Repositories      []RepositoryState                      `json:"repositories"`
	Runs              []Run                                  `json:"runs"`
	Commands          []Command                              `json:"commands"`
	Activity          []Activity                             `json:"activity"`
	Messages          []collaborationapi.ConversationMessage `json:"messages"`
	Reviews           []collaborationapi.Review              `json:"reviews"`
	Submission        string                                 `json:"submission,omitempty"`
	ApprovedReview    string                                 `json:"approvedReview"`
	AcceptedAt        string                                 `json:"acceptedAt"`
	AcceptNote        string                                 `json:"acceptNote"`
	UpdatedAt         string                                 `json:"updatedAt"`
}

type CommentResult struct {
	Delivery   string   `json:"delivery"`
	Recipients []string `json:"recipients"`
}
