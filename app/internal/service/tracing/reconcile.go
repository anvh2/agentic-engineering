package tracing

import (
	"context"
	"fmt"

	"github.com/anvh2/agentic-engineering/app/internal/models/observability"
)

// Lookup lets a new process continue an attempt an earlier process began.
// Sinks that do not implement it always start attempts fresh.
type Lookup interface {
	FindAttempt(ctx context.Context, executionUID string, attempt int) (observability.ResumePoint, bool, error)
}

// Unfinalized lists attempts that never received an outcome.
type Unfinalized interface {
	ListUnfinalized(ctx context.Context, limit int) ([]observability.Trace, error)
}

// Resolver decides how an unfinalized attempt ended, using the authoritative
// business state. It returns false to leave the attempt open, for example when
// the execution is waiting for the Director.
type Resolver func(observability.Trace) (observability.TraceStatus, bool)

const reconcileLimit = 1000

// Reconcile finalizes attempts a crash left open. It never invents telemetry:
// spans without an outcome stay without one and read as unavailable. The end
// time is the time of reconciliation, the first moment the loss was observable.
func (r *Recorder) Reconcile(ctx context.Context, source Unfinalized, resolve Resolver) (int, error) {
	if r == nil {
		return 0, nil
	}
	open, err := source.ListUnfinalized(ctx, reconcileLimit)
	if err != nil {
		return 0, fmt.Errorf("list unfinalized traces: %w", err)
	}
	finalized := 0
	for _, trace := range open {
		status, ok := resolve(trace)
		if !ok {
			continue
		}
		a := &Attempt{recorder: r, trace: trace}
		a.submit(observability.Batch{TraceOutcome: &observability.TraceOutcome{
			UID: uid("outcome", trace.UID), Status: status, EndedAt: nowUTC(),
		}})
		finalized++
	}
	return finalized, r.Flush(ctx)
}
