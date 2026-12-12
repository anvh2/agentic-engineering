package collaboration

import "time"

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
	Attempt  int   `json:"attempt"`
	Messages int   `json:"messages"`
	LastSeq  int64 `json:"lastSeq"`
}
