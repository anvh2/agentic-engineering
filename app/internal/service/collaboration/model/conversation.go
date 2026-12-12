package collaboration

// Delivery states of a Director message to one participant.
const (
	MessageDeliveryQueued    = "QUEUED"
	MessageDeliveryDelivered = "DELIVERED"
	MessageDeliveryFailed    = "FAILED"
)

// MessageDelivery is the state of one Director message for one recipient.
type MessageDelivery struct {
	MessageSeq int64 `json:"-"`
	// Recipient is the participant's username in the message's objective.
	Recipient string `json:"recipient"`
	Status    string `json:"status"`
	// TurnID is the native turn that carried the message; empty until one did.
	TurnID string `json:"-"`
	// Error says why the carrying turn failed; empty unless Status is failed.
	Error string `json:"error,omitempty"`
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
// durable attempt and participant attribution, as the desktop shows it.
type ConversationMessage struct {
	Attempt int    `json:"attempt"` // Zero means no durable attempt attribution.
	Seq     int64  `json:"seq"`
	From    string `json:"from"`
	To      string `json:"to"`
	Body    string `json:"body"`
	At      string `json:"at"` // UTC, RFC3339Nano.
	// RequestID is the Director action that wrote the message; empty for agents.
	RequestID string `json:"requestId,omitempty"`
	// FromName, FromHarness and FromDuty identify the sending participant as it
	// was in the message's objective, even after the Team changes.
	FromName    string `json:"fromName,omitempty"`
	FromHarness string `json:"fromHarness,omitempty"`
	FromDuty    string `json:"fromDuty,omitempty"`
	// Deliveries say, for a Director message, what became of it for each
	// recipient. They are empty for agent messages and for messages written
	// before deliveries were recorded.
	Deliveries []MessageDelivery `json:"deliveries,omitempty"`
}

// ConversationPage is one bounded page of an issue conversation. It carries
// the per-attempt counts so a client can offer attempt filters without reading
// the transcript.
type ConversationPage struct {
	IssueID string `json:"issueId"`
	// Attempt is the attempt the page is limited to; zero means every attempt.
	Attempt  int                   `json:"attempt"`
	Attempts []ConversationAttempt `json:"attempts"`
	// Messages are oldest first.
	Messages []ConversationMessage `json:"messages"`
	// HasMore reports that older messages match; pass the first message's
	// sequence as beforeSeq to read them.
	HasMore bool `json:"hasMore"`
}

// ConversationAttempt summarizes the messages attributed to one attempt.
type ConversationAttempt struct {
	Attempt  int   `json:"attempt"`
	Messages int   `json:"messages"`
	LastSeq  int64 `json:"lastSeq"`
}
