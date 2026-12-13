// Package collaboration holds the persisted state of an execution's mailbox:
// messages and the review a REVIEW message carries.
package collaboration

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

// Verdict is an independent reviewer's conclusion about submitted work.
type Verdict string

const (
	VerdictApproved         Verdict = "APPROVED"
	VerdictChangesRequested Verdict = "CHANGES_REQUESTED"
)
