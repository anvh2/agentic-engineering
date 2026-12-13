package runtime

import (
	"time"

	observabilityapi "github.com/anvh2/agentic-engineering/app/internal/service/observability/api"

	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
)

type TurnSummary struct {
	TurnID          string                              `json:"turnId"`
	SessionID       string                              `json:"sessionId"`
	ParticipantID   string                              `json:"participantId"`
	Username        string                              `json:"username"`
	Agent           string                              `json:"agent"`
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

type ObjectiveView struct {
	ID           string        `json:"id"`
	Title        string        `json:"title"`
	Description  string        `json:"description"`
	Status       string        `json:"status"`
	You          Participant   `json:"you"`
	Participants []Participant `json:"participants"`
}

type Participant struct {
	Username string            `json:"username"`
	Agent    string            `json:"agent"`
	AgentID  string            `json:"agentId,omitempty"`
	Name     string            `json:"name,omitempty"`
	Role     string            `json:"role"`
	Duty     runtimemodel.Duty `json:"duty,omitempty"`
}

type ParticipantDetail struct {
	ID            string            `json:"id"`
	ObjectiveID   string            `json:"objectiveId"`
	ExecutionUID  string            `json:"-"`
	Username      string            `json:"username"`
	Agent         string            `json:"agent"`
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

type Principal struct {
	SessionID     string
	TurnID        string
	ParticipantID string
	Username      string
	ObjectiveID   string
	Agent         string
	AgentID       string
	AgentName     string
	Role          string
	Duty          runtimemodel.Duty
}
