package runtime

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
