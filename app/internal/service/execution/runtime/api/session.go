package runtime

import (
	"context"
	"os"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
)

type TurnReport struct {
	TurnID                 string `json:"turnId"`
	SessionID              string `json:"sessionId"`
	Participant            string `json:"participant"`
	Provider               string `json:"provider"`
	State                  string `json:"state"`
	FinalText              string `json:"finalText"`
	NativeSessionID        string `json:"nativeSessionId"`
	ToolFailures           int    `json:"toolFailures"`
	ModelRejected          bool   `json:"modelRejected"`
	BudgetReached          bool   `json:"budgetReached"`
	Transport              string `json:"transport,omitempty"`
	CommandTelemetry       string `json:"commandTelemetry,omitempty"`
	CommandTelemetryReason string `json:"commandTelemetryReason,omitempty"`
	CommandsReconciled     int    `json:"commandsReconciled,omitempty"`
	EvidencePath           string `json:"evidencePath"`
	EvidenceSHA256         string `json:"evidenceSha256"`
	Error                  string `json:"error,omitempty"`
}

type TurnRequest struct {
	ParticipantID string
	Trigger       Trigger
	Prompt        string
	Instructions  string
	Binary        agent.Binary
	Access        agent.Access
	AddDirs       []string
	OnStart       func(turnID, sessionID string) error
	OnEvent       func(agent.Event) error
	BeforeFinish  func(context.Context) error
	Binding       runtimemodel.RunBinding
	LeaseFiles    []*os.File
	Traceparent   string
	OnSession     func(nativeSessionID string)
	MaxBudgetUSD  float64
	Effort        string
	Launch        agent.LaunchConfig
}

type Trigger string

const (
	TriggerStart Trigger = "START"
	TriggerHuman Trigger = "HUMAN"
)

type TurnLease struct {
	TurnID              string
	SessionID           string
	ObjectiveID         string
	Username            string
	Agent               agent.Kind
	Workdir             string
	NativeSessionID     string
	NewSession          bool
	Instructions        string
	SessionInstructions string
	Token               string `json:"-"`
}

type SessionLaunch struct {
	Binary       agent.Binary
	Fingerprint  string
	Instructions string
}

type TurnOutcome struct {
	Result            agent.TurnResult
	Resumed           bool
	StartErr          error
	HarnessNotStarted bool
	LogPath           string
	LogSHA256         string
}
