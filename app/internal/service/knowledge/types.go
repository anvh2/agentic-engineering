package knowledge

// knowledgeBootstrapLimit is the maximum combined document body size injected into instructions.
const knowledgeBootstrapLimit = 24 * 1024

type KnowledgeContextRequest struct {
	// MaterializeDir is an application-owned directory kept for a logical
	// session. Empty uses a disposable directory for standalone previews.
	MaterializeDir string   `json:"-"`
	RepositoryDir  string   `json:"repositoryDir"`
	AgentID        string   `json:"agentId"`
	Root           string   `json:"root"`
	Role           string   `json:"role"`
	Languages      []string `json:"languages"`
	Assigned       []string `json:"assigned"`
	AssignedGroups []string `json:"assignedGroups"`
	Task           string   `json:"task"`
	Phase          string   `json:"phase,omitempty"`
	// SkipRoleDocuments omits role definition documents because the caller
	// already supplies the role instructions from SQLite.
	SkipRoleDocuments bool `json:"skipRoleDocuments,omitempty"`
	// ManifestFirst injects only Engineering DNA, the role and approved binding
	// documents; every other bootstrap document is advertised from the manifest
	// (identifier, title, description, path) and read on demand.
	ManifestFirst bool `json:"manifestFirst,omitempty"`
}

type KnowledgeTraceEvent struct {
	RunID            string `json:"runId,omitempty"`
	AgentID          string `json:"agentId,omitempty"`
	At               string `json:"at,omitempty"`
	Kind             string `json:"kind"`
	DocumentID       string `json:"documentId,omitempty"`
	Status           string `json:"status,omitempty"`
	Reason           string `json:"reason,omitempty"`
	SHA256           string `json:"sha256,omitempty"`
	EstimatedTokens  int64  `json:"estimatedTokens,omitempty"`
	InputTokens      int64  `json:"inputTokens,omitempty"`
	OutputTokens     int64  `json:"outputTokens,omitempty"`
	CacheReadTokens  int64  `json:"cacheReadTokens,omitempty"`
	CacheWriteTokens int64  `json:"cacheWriteTokens,omitempty"`
}

type KnowledgeContext struct {
	PackID          string
	Version         string
	Status          string
	Revision        string
	Bootstrap       string                `json:"bootstrap"`
	Index           string                `json:"index"`
	Directory       string                `json:"directory"`
	EstimatedTokens int64                 `json:"estimatedTokens"`
	Events          []KnowledgeTraceEvent `json:"events"`
	Loaded          []string              `json:"loaded"`
	Available       []string              `json:"available"`
	// Deferred lists bootstrap documents moved to the on-demand index because
	// the 24 KB bootstrap budget was full.
	Deferred []string `json:"deferred,omitempty"`
}
