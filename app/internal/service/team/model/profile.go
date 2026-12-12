package team

// Profile is the current configuration of a Team agent. Its public ID stays
// constant when its username, native harness or engineering role changes.
type Profile struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Username       string   `json:"username"`
	Role           string   `json:"role"`
	Harness        string   `json:"harness"`
	Model          string   `json:"model"`
	Effort         string   `json:"effort,omitempty"`
	KnowledgeRoot  string   `json:"knowledgeRoot"`
	Languages      []string `json:"languages"`
	Assigned       []string `json:"assigned"`
	AssignedGroups []string `json:"assignedGroups"`
}

// AgentActivity summarizes the native runs recorded for one Team agent.
type AgentActivity struct {
	AgentID string `json:"agentId"`
	Runs    int    `json:"runs"`
	// LastActive is when the latest run ended, or started while it still runs.
	LastActive string `json:"lastActive"`
}
