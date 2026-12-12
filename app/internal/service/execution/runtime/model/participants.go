package runtime

// Duty is the Director's assignment of a participant on an objective.
type Duty string

const (
	DutyAssignee Duty = "ASSIGNEE"
	DutyReviewer Duty = "REVIEWER"
)

// Reserved handles that are never participants.
const (
	UsernameHuman  = "human"
	UsernameSystem = "system"
)

// Participant is an agent assigned to an objective in a role. Sessions are
// attempts of a participant, so mail survives a replacement session.
type Participant struct {
	Username string `json:"username"`
	Agent    string `json:"agent"` // native harness
	AgentID  string `json:"agentId,omitempty"`
	Name     string `json:"name,omitempty"`
	Role     string `json:"role"`
	Duty     Duty   `json:"duty,omitempty"` // ASSIGNEE or REVIEWER on this objective
}

// ParticipantRecord is the trusted desktop view used to launch a native
// process. Agents cannot fetch this through MCP or change the workdir.
type ParticipantRecord struct {
	ID          string `json:"id"`
	ObjectiveID string `json:"objectiveId"`
	// ExecutionUID names the execution the participant belongs to; the store
	// resolves it when the participant is written.
	ExecutionUID  string   `json:"-"`
	Username      string   `json:"username"`
	Agent         string   `json:"agent"` // native harness
	AgentID       string   `json:"agentId,omitempty"`
	Name          string   `json:"name,omitempty"`
	Role          string   `json:"role"`
	Duty          Duty     `json:"duty,omitempty"`
	Model         string   `json:"model,omitempty"`
	KnowledgeRoot string   `json:"knowledgeRoot,omitempty"`
	Languages     []string `json:"languages,omitempty"`
	Assigned      []string `json:"assigned,omitempty"`

	Workdir string `json:"workdir"`
}
