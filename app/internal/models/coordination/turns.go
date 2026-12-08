package coordination

import "time"

type TurnParticipant struct {
	ObjectiveID string
	Username    string
	Provider    string
	Workdir     string
	Status      string
	WakeBudget  int
	WakesUsed   int
}

type TurnSession struct {
	ID                 string
	ParticipantID      string
	NativeID           string
	BinaryPath         string
	BinaryVersion      string
	Workdir            string
	Instructions       string
	InstructionsDigest string
	CreatedAt          time.Time
	// LaunchFingerprint is the effective launch configuration of the session's
	// latest issue run (agent.LaunchConfig.Fingerprint), read from that run's
	// launch record; empty for a session without one.
	LaunchFingerprint string
}

type TurnStart struct {
	ID        string
	SessionID string
	Trigger   string
	Prompt    string
	StartedAt time.Time
}

type TurnFinish struct {
	ID           string
	State        string
	ExitCode     int
	ToolFailures int
	NativeError  string
	FinalText    string
	LogPath      string
	LogSHA256    string
	EndedAt      time.Time
}

type UsageRecord struct {
	TurnID string
	TurnUsageSummary
	NormalizationVersion int
	Raw                  string
	Cumulative           string
	CreatedAt            time.Time
}

// RunBinding links a native turn to a durable Working attempt and records the
// effective launch configuration. Legacy standalone objectives omit it.
type RunBinding struct {
	ExecutionUID      string   `json:"executionUid"`
	Attempt           int      `json:"attempt"`
	Purpose           string   `json:"purpose"`
	Workdir           string   `json:"workdir"`
	AdditionalDirs    []string `json:"additionalDirs"`
	BinaryPath        string   `json:"binaryPath"`
	BinaryVersion     string   `json:"binaryVersion"`
	KnowledgeRevision string   `json:"knowledgeRevision"`
	// Model is the resolved override passed to this run; empty means the
	// harness default.
	Model          string   `json:"model"`
	Effort         string   `json:"effort,omitempty"`
	AssignedGroups []string `json:"assignedGroups"`
	// LaunchFingerprint identifies the run's effective launch configuration
	// (agent.LaunchConfig.Fingerprint): profile and explicit overrides. A
	// session is resumed only under the fingerprint it last ran with. Without
	// overrides it is the profile name, so the key stays "launchProfile" and
	// records written before overrides existed read the same. Empty in records
	// written before profiles were recorded, all of which launched NATIVE.
	LaunchFingerprint string `json:"launchProfile,omitempty"`
}
