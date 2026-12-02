package coordination

import "time"

// TurnUsageSummary preserves unknown usage counters as NULL rather than
// converting them into misleading zeros. Costs are API-equivalent estimates.
type TurnUsageSummary struct {
	Provider      string   `json:"provider"`
	Model         string   `json:"model"`
	UncachedInput *int64   `json:"uncachedInput"`
	CacheRead     *int64   `json:"cacheRead"`
	CacheWrite    *int64   `json:"cacheWrite"`
	Output        *int64   `json:"output"`
	Reasoning     *int64   `json:"reasoning"`
	CostUSD       *float64 `json:"costUsd"`
	CostKind      string   `json:"costKind"`
}

type TurnSummary struct {
	TurnID          string             `json:"turnId"`
	SessionID       string             `json:"sessionId"`
	ParticipantID   string             `json:"participantId"`
	Username        string             `json:"username"`
	Agent           string             `json:"agent"` // native harness
	AgentID         string             `json:"agentId,omitempty"`
	Name            string             `json:"name,omitempty"`
	Role            string             `json:"role"`
	Trigger         string             `json:"trigger"`
	State           string             `json:"state"`
	StartedAt       time.Time          `json:"startedAt"`
	EndedAt         *time.Time         `json:"endedAt,omitempty"`
	ToolFailures    int                `json:"toolFailures"`
	NativeError     string             `json:"nativeError,omitempty"`
	FinalText       string             `json:"finalText,omitempty"`
	NativeSessionID string             `json:"nativeSessionId,omitempty"`
	LogPath         string             `json:"logPath"`
	LogSHA256       string             `json:"logSha256"`
	Usage           []TurnUsageSummary `json:"usage"`
}
