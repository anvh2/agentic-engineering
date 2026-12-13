package tracing

import (
	"context"
	"fmt"
	"time"

	observabilityapi "github.com/anvh2/agentic-engineering/app/internal/service/observability/api"

	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
)

type Lookup interface {
	FindAttempt(ctx context.Context, executionUID string, attempt int) (observabilityapi.ResumePoint, bool, error)
}

type Unfinalized interface {
	ListUnfinalized(ctx context.Context, limit int) ([]observability.Trace, error)
}

type Resolver func(observability.Trace) (observability.TraceStatus, bool)

const reconcileLimit = 1000

func lostAttemptEnd(trace observability.Trace) time.Time {
	end := trace.StartedAt
	if trace.ActiveUntil != nil && trace.ActiveUntil.After(end) {
		end = *trace.ActiveUntil
	}
	return end.UTC()
}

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
		a.submit(observabilityapi.Batch{
			TraceOutcome: &observabilityapi.TraceOutcome{
				UID:     uid("outcome", trace.UID),
				Status:  status,
				EndedAt: lostAttemptEnd(trace),
			},
		})
		finalized++
	}
	return finalized, r.Flush(ctx)
}
