package tracing

import (
	"context"
	"fmt"
	"time"

	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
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

// lostAttemptEnd is where an attempt a crash left open ends: at the last moment
// its own record shows, never before it started. The time of reconciliation is
// only when the loss was noticed, and the downtime between would otherwise read
// as execution time. A trace with no span has no activity to show, so it ends
// when it started rather than inventing a duration.
func lostAttemptEnd(trace observability.Trace) time.Time {
	end := trace.StartedAt
	if trace.ActiveUntil != nil && trace.ActiveUntil.After(end) {
		end = *trace.ActiveUntil
	}
	return end.UTC()
}

// Reconcile finalizes attempts a crash left open. It never invents telemetry:
// spans without an outcome stay without one and read as unavailable. The end
// time is the last activity the trace recorded (see lostAttemptEnd).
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
		a.submit(observability.Batch{
			TraceOutcome: &observability.TraceOutcome{
				UID:     uid("outcome", trace.UID),
				Status:  status,
				EndedAt: lostAttemptEnd(trace),
			},
		})
		finalized++
	}
	return finalized, r.Flush(ctx)
}
