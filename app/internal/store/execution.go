package store

import (
	"context"
	"time"
)

// ExecutionCheckpoint is the current workflow state and bounded recovery data.
// Native turn, message, review and usage history have their own records.
type ExecutionCheckpoint struct {
	UID         string
	IssueUID    string
	ObjectiveID string
	Phase       string
	Attempt     int
	// RequestID is the client action that began the attempt; empty when the
	// caller supplied none. It is unique across attempts.
	RequestID string
	Version   int64
	Data      []byte
	// ContextSnapshots is written only when it is not nil; a nil value keeps
	// the stored one. It changes far less often than Data.
	ContextSnapshots []byte
}

type Executions interface {
	SaveExecution(context.Context, ExecutionCheckpoint) error
	LoadExecutions(context.Context) ([]ExecutionCheckpoint, error)
	// ExecutionRunAttempts returns durable per-turn attempt provenance.
	ExecutionRunAttempts(context.Context, string) (map[string]int, error)
	RecentExecutionEvents(context.Context, string, int) ([]ExecutionEvent, error)
	// ConversationMessages returns one bounded page of an issue conversation,
	// oldest first within the page.
	ConversationMessages(context.Context, ConversationQuery) (ConversationPage, error)
	// SaveMessageDeliveries records, in one transaction, the delivery state of
	// Director messages to their recipients. A recipient has one state per
	// message; a later call replaces it.
	SaveMessageDeliveries(context.Context, []MessageDelivery) error
	// ConversationAttempts counts the conversation's messages per attempt.
	ConversationAttempts(ctx context.Context, issueUID string) ([]ConversationAttempt, error)
}

// Delivery states of a Director message to one participant.
const (
	MessageDeliveryQueued    = "QUEUED"
	MessageDeliveryDelivered = "DELIVERED"
	MessageDeliveryFailed    = "FAILED"
)

// MessageDelivery is the state of one Director message for one recipient.
type MessageDelivery struct {
	MessageSeq int64
	// Recipient is the participant's username in the message's objective.
	Recipient string
	Status    string
	// TurnID is the native turn that carried the message; empty until one did.
	TurnID string
	// Error says why the carrying turn failed; empty unless Status is failed.
	Error string
}

// ConversationQuery selects a page of an issue conversation.
type ConversationQuery struct {
	IssueUID string
	// Attempt selects one attempt; zero selects every attempt.
	Attempt int
	// BeforeSeq returns messages older than this sequence; zero starts at the newest.
	BeforeSeq int64
	Limit     int
}

// ConversationMessage is one message of an issue conversation with its
// durable attempt and participant attribution.
type ConversationMessage struct {
	Seq int64
	// Attempt is zero only for messages written before attempts were recorded.
	Attempt int
	From    string
	To      string
	Body    string
	At      time.Time
	// RequestID is the Director's client request; empty for agent messages.
	RequestID   string
	FromName    string
	FromHarness string
	FromDuty    string
	// Deliveries are the Director message's delivery states; empty for agent
	// messages and for messages written before deliveries were recorded.
	Deliveries []MessageDelivery
}

// ConversationPage is a bounded page, oldest message first.
type ConversationPage struct {
	Messages []ConversationMessage
	// HasMore reports that older messages match the query.
	HasMore bool
}

// ConversationAttempt summarizes the messages attributed to one attempt.
type ConversationAttempt struct {
	Attempt  int
	Messages int
	LastSeq  int64
}
