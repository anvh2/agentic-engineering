package tracer

import (
	"context"

	observabilitymodel "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
)

// Reader is the storage-neutral query contract used by the application
// service. Implementations return honest empty results, never synthetic data.
type Reader interface {
	// ListTraces returns attempts of one issue, oldest attempt first.
	ListTraces(ctx context.Context, issueUID string, limit int) ([]observabilitymodel.TraceSummary, error)
	// GetTrace returns ErrTraceNotFound when no telemetry exists.
	GetTrace(ctx context.Context, executionUID string, attempt int) (observabilitymodel.TraceDetail, error)
}
