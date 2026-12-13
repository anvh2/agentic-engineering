package store

import collaborationapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/api"

// MessageInsert carries the audit identity and replay information for a new message.
type MessageInsert struct {
	Message collaborationapi.Message
	TurnID  *string
	Digest  string
	Key     string
	// Binding attributes a Director message to an issue conversation attempt.
	// Standalone messages omit it; an agent message is attributed through the
	// run of its turn.
	Binding *MessageBinding
	// Review is the structured evidence of a REVIEW message; nil for mail and
	// handoffs. Its ID is carried by Key, which the store stores unchanged.
	Review *collaborationapi.Review
}

// MessageBinding places a message in an issue conversation. Like RunBinding it
// is optional, so standalone coordination is unaffected.
type MessageBinding struct {
	IssueUID string
	Attempt  int
}
