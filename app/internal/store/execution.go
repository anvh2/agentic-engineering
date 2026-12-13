package store

import (
	"context"

	wfmodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/model"
)

type Executions interface {
	SaveExecution(context.Context, ExecutionCheckpoint) error
	LoadExecutions(context.Context) ([]ExecutionCheckpoint, error)
	ExecutionRunAttempts(context.Context, string) (map[string]int, error)
	RecentExecutionEvents(context.Context, string, int) ([]wfmodel.ExecutionEvent, error)
}

type ExecutionCheckpoint struct {
	UID              string
	IssueUID         string
	ObjectiveID      string
	Phase            string
	Attempt          int
	RequestID        string
	Version          int64
	Data             []byte
	ContextSnapshots []byte
}
