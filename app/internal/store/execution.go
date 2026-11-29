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
	Version     int64
	Data        []byte
}

type Executions interface {
	SaveExecution(context.Context, ExecutionCheckpoint) error
	LoadExecutions(context.Context) ([]ExecutionCheckpoint, error)
	RecentExecutionEvents(context.Context, string, int) ([]ExecutionEvent, error)
}
