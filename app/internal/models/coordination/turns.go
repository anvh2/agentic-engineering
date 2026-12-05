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
}
