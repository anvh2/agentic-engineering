package coordination

import (
	"time"

	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
)

// TurnSummary is the desktop view of one native turn with its usage.
type TurnSummary struct {
	TurnID          string                           `json:"turnId"`
	SessionID       string                           `json:"sessionId"`
	ParticipantID   string                           `json:"participantId"`
	Username        string                           `json:"username"`
	Agent           string                           `json:"agent"` // native harness
	AgentID         string                           `json:"agentId,omitempty"`
	Name            string                           `json:"name,omitempty"`
	Role            string                           `json:"role"`
	Trigger         string                           `json:"trigger"`
	State           string                           `json:"state"`
	StartedAt       time.Time                        `json:"startedAt"`
	EndedAt         *time.Time                       `json:"endedAt,omitempty"`
	ToolFailures    int                              `json:"toolFailures"`
	NativeError     string                           `json:"nativeError,omitempty"`
	FinalText       string                           `json:"finalText,omitempty"`
	NativeSessionID string                           `json:"nativeSessionId,omitempty"`
	LogPath         string                           `json:"logPath"`
	LogSHA256       string                           `json:"logSha256"`
	Usage           []observability.TurnUsageSummary `json:"usage"`
}
