package tracer

import (
	"context"

	observabilityapi "github.com/anvh2/agentic-engineering/app/internal/service/observability/api"
)

type Reader interface {
	ListTraces(ctx context.Context, issueUID string, limit int) ([]observabilityapi.TraceSummary, error)
	GetTrace(ctx context.Context, executionUID string, attempt int) (observabilityapi.TraceDetail, error)
}
