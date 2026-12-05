package store

import "context"

// ExecutionCheckpoint is the current workflow state and bounded recovery data.
// Native turn, message, review and usage history have their own records.
type ExecutionCheckpoint struct {
	UID         string
	IssueUID    string
	ObjectiveID string
	Phase       string
	Attempt     int
	// RequestID is the client action that began the attempt; empty when the
	// caller supplied none. It is unique across attempts.
	RequestID string
	Version   int64
	Data      []byte
}

type Executions interface {
	SaveExecution(context.Context, ExecutionCheckpoint) error
	LoadExecutions(context.Context) ([]ExecutionCheckpoint, error)
	// ExecutionRunAttempts returns durable per-turn attempt provenance.
	ExecutionRunAttempts(context.Context, string) (map[string]int, error)
	RecentExecutionEvents(context.Context, string, int) ([]ExecutionEvent, error)
}
