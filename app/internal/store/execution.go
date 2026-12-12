package store

import (
	"context"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	wfmodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/model"
)

// Executions persists issue executions, their streamed events and conversation.
type Executions interface {
	SaveExecution(context.Context, wfmodel.ExecutionCheckpoint) error
	LoadExecutions(context.Context) ([]wfmodel.ExecutionCheckpoint, error)
	// ExecutionRunAttempts returns durable per-turn attempt provenance.
	ExecutionRunAttempts(context.Context, string) (map[string]int, error)
	RecentExecutionEvents(context.Context, string, int) ([]wfmodel.ExecutionEvent, error)
	// ConversationMessages returns one bounded page of an issue conversation,
	// oldest first within the page.
	ConversationMessages(context.Context, collmodel.ConversationQuery) (collmodel.ConversationPage, error)
	// SaveMessageDeliveries records, in one transaction, the delivery state of
	// Director messages to their recipients. A recipient has one state per
	// message; a later call replaces it.
	SaveMessageDeliveries(context.Context, []collmodel.MessageDelivery) error
	// ConversationAttempts counts the conversation's messages per attempt.
	ConversationAttempts(ctx context.Context, issueUID string) ([]collmodel.ConversationAttempt, error)
}
