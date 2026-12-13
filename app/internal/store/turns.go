package store

import (
	"time"
)

type TurnParticipant struct {
	ObjectiveID string
	Username    string
	Provider    string
	Workdir     string
	Status      string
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
	LaunchFingerprint  string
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
