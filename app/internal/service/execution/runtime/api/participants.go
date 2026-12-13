package runtime

import (
	"time"

	observabilityapi "github.com/anvh2/agentic-engineering/app/internal/service/observability/api"

	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
)

// TurnSummary is the desktop view of one native turn with its usage.
type TurnSummary struct {
	TurnID          string                              `json:"turnId"`
	SessionID       string                              `json:"sessionId"`
	ParticipantID   string                              `json:"participantId"`
	Username        string                              `json:"username"`
	Agent           string                              `json:"agent"` // native harness
	AgentID         string                              `json:"agentId,omitempty"`
	Name            string                              `json:"name,omitempty"`
	Role            string                              `json:"role"`
	Trigger         string                              `json:"trigger"`
	State           string                              `json:"state"`
	StartedAt       time.Time                           `json:"startedAt"`
	EndedAt         *time.Time                          `json:"endedAt,omitempty"`
	ToolFailures    int                                 `json:"toolFailures"`
	NativeError     string                              `json:"nativeError,omitempty"`
	FinalText       string                              `json:"finalText,omitempty"`
	NativeSessionID string                              `json:"nativeSessionId,omitempty"`
	LogPath         string                              `json:"logPath"`
	LogSHA256       string                              `json:"logSha256"`
	Usage           []observabilityapi.TurnUsageSummary `json:"usage"`
}

// ObjectiveView is the scoped objective an agent may read.
type ObjectiveView struct {
	ID           string        `json:"id"`
	Title        string        `json:"title"`
	Description  string        `json:"description"`
	Status       string        `json:"status"`
	You          Participant   `json:"you"`
	Participants []Participant `json:"participants"`
}

// Participant is an agent assigned to an objective in a role. Sessions are
// attempts of a participant, so mail survives a replacement session.
type Participant struct {
	Username string            `json:"username"`
	Agent    string            `json:"agent"` // native harness
	AgentID  string            `json:"agentId,omitempty"`
	Name     string            `json:"name,omitempty"`
	Role     string            `json:"role"`
	Duty     runtimemodel.Duty `json:"duty,omitempty"` // ASSIGNEE or REVIEWER on this objective
}

// ParticipantDetail is the trusted desktop view used to launch a native
// process. Agents cannot fetch this through MCP or change the workdir.
type ParticipantDetail struct {
	ID          string `json:"id"`
	ObjectiveID string `json:"objectiveId"`
	// ExecutionUID names the execution the participant belongs to; the store
	// resolves it when the participant is written.
	ExecutionUID  string            `json:"-"`
	Username      string            `json:"username"`
	Agent         string            `json:"agent"` // native harness
	AgentID       string            `json:"agentId,omitempty"`
	Name          string            `json:"name,omitempty"`
	Role          string            `json:"role"`
	Duty          runtimemodel.Duty `json:"duty,omitempty"`
	Model         string            `json:"model,omitempty"`
	KnowledgeRoot string            `json:"knowledgeRoot,omitempty"`
	Languages     []string          `json:"languages,omitempty"`
	Assigned      []string          `json:"assigned,omitempty"`

	Workdir string `json:"workdir"`
}

// Principal is the authenticated identity of one agent turn. It is derived
// only from a per-turn bearer token and is immutable for the request.
type Principal struct {
	SessionID     string
	TurnID        string
	ParticipantID string
	Username      string // participant handle visible to agents, e.g. "codex-developer"
	ObjectiveID   string
	Agent         string // native harness (legacy field)
	AgentID       string // stable Team agent identity
	AgentName     string
	Role          string
	Duty          runtimemodel.Duty
}
