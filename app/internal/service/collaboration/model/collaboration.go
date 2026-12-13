// Package collaboration holds the persisted state of an execution's mailbox:
// messages and the review a REVIEW message carries.
package collaboration

import "time"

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

// MessageKind is what an issue message is: mail between participants, an
// assignee's request for review, or the notice of a review.
type MessageKind string

const (
	MessageMail    MessageKind = "MAIL"
	MessageHandoff MessageKind = "HANDOFF"
	MessageReview  MessageKind = "REVIEW"
)

// ReviewKeyPrefix starts the idempotency key of a REVIEW message; the rest of
// the key is the id of the review.
const ReviewKeyPrefix = "review-"

// HandoffKeyPrefix starts the idempotency key of the message that hands an
// assignee's turn to the reviewer. Only the runtime writes it; an agent's key
// may not start with it.
const HandoffKeyPrefix = "handoff-"

// MessageInsert carries the audit identity and replay information for a new message.
type MessageInsert struct {
	Message Message
	TurnID  *string
	Digest  string
	Key     string
	// Binding attributes a Director message to an issue conversation attempt.
	// Standalone messages omit it; an agent message is attributed through the
	// run of its turn.
	Binding *MessageBinding
	// Review is the structured evidence of a REVIEW message; nil for mail and
	// handoffs. Its ID is carried by Key, which the store stores unchanged.
	Review *Review
}

// MessageBinding places a message in an issue conversation. Like RunBinding it
// is optional, so standalone coordination is unaffected.
type MessageBinding struct {
	IssueUID string
	Attempt  int
}

// Verdict is an independent reviewer's conclusion about submitted work.
type Verdict string

const (
	VerdictApproved         Verdict = "APPROVED"
	VerdictChangesRequested Verdict = "CHANGES_REQUESTED"
)

// Review is one recorded verdict.
type Review struct {
	ID           string  `json:"id"`
	ObjectiveID  string  `json:"objective_id"`
	Reviewer     string  `json:"reviewer"` // participant handle
	TurnID       string  `json:"turn_id"`
	Verdict      Verdict `json:"verdict"`
	Summary      string  `json:"summary"`
	Verification string  `json:"verification"`
	CreatedAt    string  `json:"created_at"`
}
