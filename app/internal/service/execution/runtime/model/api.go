package coordination

import "time"

// Principal is the authenticated identity of one agent turn. It is derived
// only from a per-turn bearer token and is immutable for the request.
type Principal struct {
	SessionID     string
	TurnID        string
	ParticipantID string
	Username      string // participant handle visible to agents, e.g. "codex-developer"
	ObjectiveID   string
	Agent         string // native harness (legacy field)
	AgentID       string // stable Team agent identity
	AgentName     string
	Role          string
	Duty          Duty
}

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

// MessagePage is a bounded, ordered read. Reading advances the caller's read
// cursor: it records "fetched", never "acted upon".
type MessagePage struct {
	Messages  []Message `json:"messages"`
	NextAfter int64     `json:"next_after"`
	HasMore   bool      `json:"has_more"`
}

// Participant is an agent assigned to an objective in a role. Sessions are
// attempts of a participant, so mail survives a replacement session.
type Participant struct {
	Username string `json:"username"`
	// Handle is the deprecated name of Username, kept so agents and clients
	// written before DB-19 still read the participant list. It is removed in a
	// later release; new code reads Username.
	Handle  string `json:"handle,omitempty"`
	Agent   string `json:"agent"` // native harness
	AgentID string `json:"agentId,omitempty"`
	Name    string `json:"name,omitempty"`
	Role    string `json:"role"`
	Duty    Duty   `json:"duty,omitempty"` // ASSIGNEE or REVIEWER on this objective
}

// ObjectiveView is the scoped objective an agent may read.
type ObjectiveView struct {
	ID           string        `json:"id"`
	Title        string        `json:"title"`
	Description  string        `json:"description"`
	Status       string        `json:"status"`
	You          Participant   `json:"you"`
	Participants []Participant `json:"participants"`
}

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
