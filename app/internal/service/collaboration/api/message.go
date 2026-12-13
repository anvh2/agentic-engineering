package collaboration

import (
	"time"

	collaborationmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
)

// MessagePage is a bounded, ordered read. Reading advances the caller's read
// cursor: it records "fetched", never "acted upon".
type MessagePage struct {
	Messages  []Message `json:"messages"`
	NextAfter int64     `json:"next_after"`
	HasMore   bool      `json:"has_more"`
}

// SendMessageInput is what an agent may choose. Author, scope and time are
// assigned by collaboration.
type SendMessageInput struct {
	To             string // participant handle in the same objective, or "" for all
	Body           string
	IdempotencyKey string // required; same key + same content returns the original message, different content is ErrConflict
}

// AfterUnread as the after argument of ReadMessages reads from the caller's
// own read cursor, returning only messages not fetched before.
const AfterUnread int64 = -1

// Message is a durable collaboration message. Seq is a per-database monotonic
// sequence used for ordering and cursors; wall-clock time is informational.
type Message struct {
	Seq         int64     `json:"seq"`
	ID          string    `json:"id"`
	ObjectiveID string    `json:"objective_id"`
	From        string    `json:"from"`         // sender participant handle; "human" for the Director
	To          string    `json:"to,omitempty"` // recipient handle; empty means every participant
	Body        string    `json:"body"`
	CreatedAt   time.Time `json:"created_at"`
}

// Review is one recorded verdict.
type Review struct {
	ID           string                     `json:"id"`
	ObjectiveID  string                     `json:"objective_id"`
	Reviewer     string                     `json:"reviewer"` // participant handle
	TurnID       string                     `json:"turn_id"`
	Verdict      collaborationmodel.Verdict `json:"verdict"`
	Summary      string                     `json:"summary"`
	Verification string                     `json:"verification"`
	CreatedAt    string                     `json:"created_at"`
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
	Deliveries []collaborationmodel.MessageDelivery `json:"deliveries,omitempty"`
}

// ConversationAttempt summarizes the messages attributed to one attempt.
type ConversationAttempt struct {
	Attempt  int   `json:"attempt"`
	Messages int   `json:"messages"`
	LastSeq  int64 `json:"lastSeq"`
}
