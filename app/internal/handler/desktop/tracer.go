package desktop

import (
	"context"
	"errors"

	issues "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracer"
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

// ListAttemptSummaries returns lightweight persisted attempt summaries.
func (t *ExecutionTracer) ListAttemptSummaries(issueID string) ([]tracer.AttemptSummary, error) {
	ctx, err := t.session.get()
	if err != nil {
		return nil, err
	}
	service, err := t.ready()
	if err != nil {
		return nil, err
	}
	reader, ok := service.(interface {
		ListAttemptSummaries(context.Context, string) ([]tracer.AttemptSummary, error)
	})
	if !ok {
		return nil, errors.New("trace summaries unavailable")
	}
	rows, err := reader.ListAttemptSummaries(ctx, issueID)
	return rows, issues.PublicError(err)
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
