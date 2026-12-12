package runtime

import (
	"context"
	"os"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
)

// TurnReport is the outcome of one native turn. Usage is read from core, which
// converts the harness's session totals into per-turn values.
type TurnReport struct {
	TurnID          string `json:"turnId"`
	SessionID       string `json:"sessionId"`
	Participant     string `json:"participant"`
	Provider        string `json:"provider"`
	State           string `json:"state"`
	FinalText       string `json:"finalText"`
	NativeSessionID string `json:"nativeSessionId"`
	ToolFailures    int    `json:"toolFailures"`
	ModelRejected   bool   `json:"modelRejected"`
	BudgetReached   bool   `json:"budgetReached"`
	// Transport is how the turn reached the harness (agent.TransportProcess).
	Transport string `json:"transport,omitempty"`
	// CommandTelemetry says how completely the turn's commands were observed
	// (agent.CommandTelemetry*); empty when it was not assessed.
	// CommandsReconciled counts commands recovered from the Codex session record.
	CommandTelemetry       string `json:"commandTelemetry,omitempty"`
	CommandTelemetryReason string `json:"commandTelemetryReason,omitempty"`
	CommandsReconciled     int    `json:"commandsReconciled,omitempty"`
	EvidencePath           string `json:"evidencePath"`
	EvidenceSHA256         string `json:"evidenceSha256"`
	Error                  string `json:"error,omitempty"`
}

// TurnRequest describes one turn the trusted desktop runtime wants to run.
type TurnRequest struct {
	ParticipantID string
	Trigger       Trigger
	Prompt        string
	// Instructions is applied only when the turn creates a native session.
	Instructions string
	Binary       agent.Binary
	Access       agent.Access
	AddDirs      []string
	// OnStart runs once the turn is durable, before the native process starts.
	OnStart func(turnID, sessionID string) error
	// OnEvent receives native events in order, synchronously.
	OnEvent      func(agent.Event) error
	BeforeFinish func(context.Context) error
	Binding      runtimemodel.RunBinding
	LeaseFiles   []*os.File
	// Traceparent is the W3C trace context handed to the native process.
	Traceparent string
	// OnSession reports the native session ID as soon as the runtime knows it:
	// before launch for a resumed session or a Claude session the runtime
	// names, and never for a new Codex thread, whose ID arrives on an event.
	OnSession func(nativeSessionID string)
	// MaxBudgetUSD is the most this turn may spend where the harness can cap
	// it. Zero means no native cap.
	MaxBudgetUSD float64
	Effort       string
	// Launch is the turn's effective launch configuration (agent.ResolveLaunch).
	// The zero value launches the harness exactly as configured.
	Launch agent.LaunchConfig
}

// Trigger is why a turn started.
type Trigger string

const (
	TriggerStart Trigger = "START"
	TriggerHuman Trigger = "HUMAN"
)

// TurnLease is everything needed to run one native turn. Token is the only
// copy of the plaintext credential; it is never persisted.
type TurnLease struct {
	TurnID          string
	SessionID       string
	ObjectiveID     string
	Username        string
	Agent           agent.Kind
	Workdir         string
	NativeSessionID string // empty for a new Codex session; pre-assigned for a new Claude session
	NewSession      bool
	Instructions    string // bootstrap context; only meaningful when NewSession
	// SessionInstructions is the bootstrap stored with an existing session.
	// It is not new context: a harness that keeps the bootstrap in its own
	// session never sees it again. It exists for a harness that holds it only
	// in a process (Claude's --append-system-prompt), so a new process
	// resuming the session gets the same system prompt as the one it replaces.
	SessionInstructions string
	Token               string `json:"-"`
}

// SessionLaunch is what an issue run would launch a native session with.
type SessionLaunch struct {
	Binary agent.Binary
	// Fingerprint identifies the run's effective launch configuration
	// (agent.LaunchConfig.Fingerprint); empty means agent.LaunchNative.
	Fingerprint string
	// Instructions is the bootstrap a new session would be created with.
	Instructions string
}

// TurnOutcome is what the runner observed for a finished turn.
type TurnOutcome struct {
	Result agent.TurnResult
	// Resumed marks a turn that continued an existing native session.
	Resumed  bool
	StartErr error // the process could not be started or its stream failed
	// HarnessNotStarted marks a resumed turn that failed before the native
	// harness produced any output. The failure is evidence about the runtime,
	// not about the native session, so the session is kept for the next turn.
	HarnessNotStarted bool
	LogPath           string
	LogSHA256         string
}
