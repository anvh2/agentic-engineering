package desktop

import (
	"context"

	"github.com/anvh2/agentic-engineering/app/internal/service/issues"
	"github.com/anvh2/agentic-engineering/app/internal/service/tracer"
)

// TraceService is the read-only trace API available to the desktop.
type TraceService interface {
	GetExecutionTrace(ctx context.Context, issueID string, attempt int) (tracer.View, error)
}

// ExecutionTracer exposes persisted execution telemetry to the Tracer screen.
type ExecutionTracer struct {
	session *Session
	ready   func() (TraceService, error)
}

func NewExecutionTracer(session *Session, ready func() (TraceService, error)) *ExecutionTracer {
	return &ExecutionTracer{session: session, ready: ready}
}

// GetExecutionTrace returns the issue's attempts and one attempt in full;
// attempt 0 selects the latest. A missing store or missing telemetry is an
// unavailable view with a reason, never invented data.
func (t *ExecutionTracer) GetExecutionTrace(issueID string, attempt int) (tracer.View, error) {
	ctx, err := t.session.get()
	if err != nil {
		return tracer.View{}, err
	}
	service, err := t.ready()
	if err != nil {
		return tracer.View{}, err
	}
	view, err := service.GetExecutionTrace(ctx, issueID, attempt)
	return view, issues.PublicError(err)
}
