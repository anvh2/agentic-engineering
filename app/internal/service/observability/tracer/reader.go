package tracer

import (
	"context"
	observability "github.com/anvh2/agentic-engineering/app/api/observability"
)

type Reader interface {
	ListTraces(ctx context.Context, issueID int64, limit int) ([]observability.TraceSummary, error)
	GetTrace(ctx context.Context, attemptID int64) (observability.TraceDetail, error)
}
