package coordination

import "time"

// Principal is the authenticated identity of one agent turn. It is derived
// only from a per-turn bearer token and is immutable for the request.
type Principal struct {
	SessionID     string
	TurnID        string
	ParticipantID string
	Handle        string // participant handle visible to agents, e.g. "codex-developer"
	ObjectiveID   string
	ProjectID     string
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
	Handle  string `json:"handle"`
	Agent   string `json:"agent"` // native harness
	AgentID string `json:"agentId,omitempty"`
	Name    string `json:"name,omitempty"`
	Role    string `json:"role"`
	Duty    Duty   `json:"duty,omitempty"` // "assignee" or "reviewer" on this objective
}

// ObjectiveView is the scoped objective an agent may read.
type ObjectiveView struct {
	ID                 string        `json:"id"`
	Title              string        `json:"title"`
	Description        string        `json:"description"`
	AcceptanceCriteria string        `json:"acceptance_criteria"`
	Status             string        `json:"status"`
	You                Participant   `json:"you"`
	Participants       []Participant `json:"participants"`
	Tasks              []Task        `json:"tasks"`
}

// TaskStatus values. Agents may set Open (release), InProgress, Blocked and
// Submitted. Accepted and Rejected are set only by trusted callers after
// verification and review.
type TaskStatus string

const (
	TaskOpen       TaskStatus = "open"
	TaskInProgress TaskStatus = "in_progress"
	TaskBlocked    TaskStatus = "blocked"
	TaskSubmitted  TaskStatus = "submitted"
	TaskAccepted   TaskStatus = "accepted"
	TaskRejected   TaskStatus = "rejected"
)

// Task is a unit of owned work inside an objective. Revision increments on
// every change and is the compare-and-swap token for claims and updates.
type Task struct {
	ID          string     `json:"id"`
	ObjectiveID string     `json:"objective_id"`
	Title       string     `json:"title"`
	Description string     `json:"description,omitempty"`
	Status      TaskStatus `json:"status"`
	Owner       string     `json:"owner,omitempty"` // participant handle
	Summary     string     `json:"summary,omitempty"`
	Revision    int64      `json:"revision"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// MessageInsert carries the audit identity and replay information for a new message.
type MessageInsert struct {
	Message Message
	TurnID  *string
	Digest  string
	Key     string
}
