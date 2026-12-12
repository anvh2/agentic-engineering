package store

import (
	"context"

	wfmodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/model"
)

// Executions persists issue executions and their streamed events.
type Executions interface {
	SaveExecution(context.Context, wfmodel.ExecutionCheckpoint) error
	LoadExecutions(context.Context) ([]wfmodel.ExecutionCheckpoint, error)
	// ExecutionRunAttempts returns durable per-turn attempt provenance.
	ExecutionRunAttempts(context.Context, string) (map[string]int, error)
	RecentExecutionEvents(context.Context, string, int) ([]wfmodel.ExecutionEvent, error)
}
