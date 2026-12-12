package coordination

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

// Reserved handles that are never participants.
const (
	UsernameHuman  = "human"
	UsernameSystem = "system"
)
