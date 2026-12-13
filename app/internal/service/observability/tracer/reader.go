package tracer

import (
	"context"

	observabilitymodel "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
)

type Reader interface {
	ListTraces(ctx context.Context, issueUID string, limit int) ([]observabilitymodel.TraceSummary, error)
	GetTrace(ctx context.Context, executionUID string, attempt int) (observabilitymodel.TraceDetail, error)
}
