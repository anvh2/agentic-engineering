package models

import (
	"context"
	"os"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

type TurnRequest struct {
	ParticipantID  int64
	AttemptID      int64
	Trigger        models.TurnTrigger
	Prompt         string
	Model          string
	Effort         string
	AssignedGroups []string
	Binary         agent.Binary
	Access         agent.Access
	AddDirs        []string
	// Worktrees are the issue's worktrees, without other directories the turn
	// may read.
	Worktrees []string
	// GoWork is the content of a go.work for the turn, or nil.
	GoWork       []byte
	OnStart      func(turnID, sessionID int64) error
	OnEvent      func(agent.Event) error
	BeforeFinish func(context.Context) error
	LeaseFiles   []*os.File
	Traceparent  string
	OnSession    func(nativeSessionID string)
	MaxBudgetUSD float64
	Launch       agent.LaunchConfig
}

type BeginTurnInput struct {
	ParticipantID     int64
	AttemptID         int64
	Trigger           models.TurnTrigger
	Prompt            string
	Binary            agent.Binary
	LaunchFingerprint string
	Model             string
	Effort            string
	AssignedGroups    []string
}

type TurnReport struct {
	TurnID                 int64             `json:"turn_id"`
	SessionID              int64             `json:"session_id"`
	Participant            string            `json:"participant"`
	Harness                models.Harness    `json:"harness"`
	Status                 models.TurnStatus `json:"status"`
	FinalText              string            `json:"final_text"`
	NativeSessionID        string            `json:"native_session_id"`
	ToolFailures           int               `json:"tool_failures"`
	ModelRejected          bool              `json:"model_rejected"`
	ProviderLimited        bool              `json:"provider_limited"`
	ProviderUnavailable    bool              `json:"provider_unavailable"`
	SessionMissing         bool              `json:"session_missing"`
	BudgetReached          bool              `json:"budget_reached"`
	Transport              string            `json:"transport,omitempty"`
	CommandTelemetry       string            `json:"command_telemetry,omitempty"`
	CommandTelemetryReason string            `json:"command_telemetry_reason,omitempty"`
	CommandsReconciled     int               `json:"commands_reconciled,omitempty"`
	EvidencePath           string            `json:"evidence_path"`
	EvidenceSHA256         string            `json:"evidence_sha256"`
	Error                  string            `json:"error,omitempty"`
}

type TurnLease struct {
	TurnID              int64
	SessionID           int64
	ExecutionID         int64
	Username            string
	Harness             models.Harness
	Workdir             string
	NativeSessionID     string
	NewSession          bool
	Instructions        string
	SessionInstructions string
	Token               string `json:"-"`
}

type SessionLaunch struct {
	Binary      agent.Binary
	Fingerprint string
}

type TurnOutcome struct {
	Result            agent.TurnResult
	Resumed           bool
	StartErr          error
	HarnessNotStarted bool
	LogPath           string
	LogSHA256         string
}

type RolePreferences func(ctx context.Context, role string, harness models.Harness) ([]string, error)

// HarnessSettings is what the Settings page shows about one harness: the
// Owner's choice, each lever, the fixed changes and the effective launch.
type HarnessSettings = agent.HarnessSettingsView

type LaunchPreview struct {
	Profile     string             `json:"profile"`
	Fingerprint string             `json:"fingerprint,omitempty"`
	Native      agent.NativeLaunch `json:"native"`
	// Unenforced are saved skill exclusions the harness cannot enforce. The
	// turn runs without them and says so.
	Unenforced []string `json:"unenforced,omitempty"`
	// Refusal is set when the Owner requires saved exclusions and the harness
	// cannot enforce them, so the role's turns are refused.
	Refusal string `json:"refusal,omitempty"`
}
