package desktop

import (
	"context"

	tracerapi "github.com/anvh2/agentic-engineering/app/api/tracer"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow"
)

type TraceService interface {
	GetExecutionTrace(ctx context.Context, issueID int64, attempt int) (tracerapi.View, error)
	ListAttemptSummaries(ctx context.Context, issueID int64) ([]tracerapi.AttemptSummary, error)
}

type ExecutionTracer struct {
	session *Session
	ready   func() (TraceService, error)
}

func NewExecutionTracer(session *Session, ready func() (TraceService, error)) *ExecutionTracer {
	return &ExecutionTracer{session: session, ready: ready}
}

func (t *ExecutionTracer) ListAttemptSummaries(issueID int64) ([]tracerapi.AttemptSummary, error) {
	ctx, err := t.session.get()
	if err != nil {
		return nil, err
	}
	service, err := t.ready()
	if err != nil {
		return nil, err
	}
	rows, err := service.ListAttemptSummaries(ctx, issueID)
	return rows, workflow.PublicError(err)
}

func (t *ExecutionTracer) GetExecutionTrace(issueID int64, attempt int) (tracerapi.View, error) {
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
