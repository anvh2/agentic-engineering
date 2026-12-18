package desktop

import (
	"context"

	collaborationapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
	tracerapi "github.com/anvh2/agentic-engineering/app/api/tracer"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow"
)

type TraceService interface {
	GetExecutionTrace(ctx context.Context, issueID int64, attempt int) (tracerapi.View, error)
	ListAttemptSummaries(ctx context.Context, issueID int64) ([]tracerapi.AttemptSummary, error)
}

// ChatTraceService reads direct chat conversations as traces. It reads only
// the chat history, so it never waits on the issue telemetry store.
type ChatTraceService interface {
	Trace(ctx context.Context, key collaborationapi.ChatKey) (tracerapi.View, error)
	Traces(ctx context.Context, projectID int64) ([]tracerapi.ChatTraceSummary, error)
}

type ExecutionTracer struct {
	session *Session
	ready   func() (TraceService, error)
	chats   ChatTraceService
}

func NewExecutionTracer(session *Session, ready func() (TraceService, error), chats ChatTraceService) *ExecutionTracer {
	return &ExecutionTracer{session: session, ready: ready, chats: chats}
}

// GetChatTrace returns the trace of one direct conversation of an agent in a
// project scope (zero for no project).
func (t *ExecutionTracer) GetChatTrace(projectID, agentID, conversationID int64) (tracerapi.View, error) {
	ctx, err := t.session.get()
	if err != nil {
		return tracerapi.View{}, err
	}
	if t.chats == nil {
		return tracerapi.View{}, erp.NotReady
	}
	return t.chats.Trace(ctx, collaborationapi.ChatKey{ProjectID: projectID, AgentID: agentID, ConversationID: conversationID})
}

// ListChatTraces lists the direct conversations that have a reply, in one
// project (zero for every project).
func (t *ExecutionTracer) ListChatTraces(projectID int64) ([]tracerapi.ChatTraceSummary, error) {
	ctx, err := t.session.get()
	if err != nil {
		return nil, err
	}
	if t.chats == nil {
		return nil, erp.NotReady
	}
	return t.chats.Traces(ctx, projectID)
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
