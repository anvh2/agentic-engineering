package store

import (
	"context"

	wfmodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/model"
)

// Executions persists issue executions and their streamed events.
type Executions interface {
	SaveExecution(context.Context, ExecutionCheckpoint) error
	LoadExecutions(context.Context) ([]ExecutionCheckpoint, error)
	// ExecutionRunAttempts returns durable per-turn attempt provenance.
	ExecutionRunAttempts(context.Context, string) (map[string]int, error)
	RecentExecutionEvents(context.Context, string, int) ([]wfmodel.ExecutionEvent, error)
}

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
	// ContextSnapshots is written only when it is not nil; a nil value keeps
	// the stored one. It changes far less often than Data.
	ContextSnapshots []byte
}
