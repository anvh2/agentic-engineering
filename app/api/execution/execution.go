package execution

import "github.com/anvh2/agentic-engineering/app/internal/models"

type Principal struct {
	ExecutionID   int64          `json:"execution_id"`
	ProjectID     int64          `json:"project_id"`
	AttemptID     int64          `json:"attempt_id"`
	TurnID        int64          `json:"turn_id"`
	SessionID     int64          `json:"session_id"`
	ParticipantID int64          `json:"participant_id"`
	AgentID       int64          `json:"agent_id"`
	Username      string         `json:"username"`
	AgentName     string         `json:"agent_name"`
	Role          string         `json:"role"`
	Duty          models.Duty    `json:"duty"`
	Harness       models.Harness `json:"harness"`
}

type Turn struct {
	models.ExecutionTurn
	Participant     models.ExecutionParticipant `json:"participant"`
	NativeSessionID string                      `json:"native_session_id"`
	AttemptNumber   int                         `json:"attempt_number"`
	Usage           []models.Usage              `json:"usage"`
}

type ObjectiveMember struct {
	Username string         `json:"username"`
	AgentID  int64          `json:"agent_id"`
	Name     string         `json:"name"`
	Role     string         `json:"role"`
	Harness  models.Harness `json:"harness"`
	Duty     models.Duty    `json:"duty"`
}

type ObjectiveView struct {
	Key          string                `json:"key"`
	Title        string                `json:"title"`
	Description  string                `json:"description"`
	Phase        models.ExecutionPhase `json:"phase"`
	You          ObjectiveMember       `json:"you"`
	Participants []ObjectiveMember     `json:"participants"`
}
