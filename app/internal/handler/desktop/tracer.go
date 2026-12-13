package desktop

import (
	"context"
	"errors"

	"github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow"
	tracerapi "github.com/anvh2/agentic-engineering/app/internal/service/observability/tracer/api"
)

type TraceService interface {
	GetExecutionTrace(ctx context.Context, issueID string, attempt int) (tracerapi.View, error)
}

type ExecutionTracer struct {
	session *Session
	ready   func() (TraceService, error)
}

func (t *ExecutionTracer) ListAttemptSummaries(issueID string) ([]tracerapi.AttemptSummary, error) {
	ctx, err := t.session.get()
	if err != nil {
		return nil, err
	}
	service, err := t.ready()
	if err != nil {
		return nil, err
	}
	reader, ok := service.(interface {
		ListAttemptSummaries(context.Context, string) ([]tracerapi.AttemptSummary, error)
	})
	if !ok {
		return nil, errors.New("trace summaries unavailable")
	}
	rows, err := reader.ListAttemptSummaries(ctx, issueID)
	return rows, workflow.PublicError(err)
}

func NewExecutionTracer(session *Session, ready func() (TraceService, error)) *ExecutionTracer {
	return &ExecutionTracer{session: session, ready: ready}
}

func (t *ExecutionTracer) GetExecutionTrace(issueID string, attempt int) (tracerapi.View, error) {
	ctx, err := t.session.get()
	if err != nil {
		return tracerapi.View{}, err
	}
	service, err := t.ready()
	if err != nil {
		return tracerapi.View{}, err
	}
	view, err := service.GetExecutionTrace(ctx, issueID, attempt)
	return view, workflow.PublicError(err)
}
