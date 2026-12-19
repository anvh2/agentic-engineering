package knowledge

import "context"

type KnowledgeContextRequest struct {
	MaterializeDir    string   `json:"-"`
	RepositoryDir     string   `json:"repositoryDir"`
	LanguageDirs      []string `json:"-"`
	AgentID           string   `json:"agentId"`
	Root              string   `json:"root"`
	Role              string   `json:"role"`
	Languages         []string `json:"languages"`
	Assigned          []string `json:"assigned"`
	AssignedGroups    []string `json:"assignedGroups"`
	Task              string   `json:"task"`
	Phase             string   `json:"phase,omitempty"`
	SkipRoleDocuments bool     `json:"skipRoleDocuments,omitempty"`
	ManifestFirst     bool     `json:"manifestFirst,omitempty"`
	// OnDemand injects no document: every selected document, bootstrap ones
	// marked required, is written to MaterializeDir with an index.json that
	// the antra knowledge command reads.
	OnDemand bool `json:"-"`
	// InlineMandatory, with OnDemand, still injects the mandatory tier
	// Working injects (Engineering DNA, the role and approved standards that
	// fit the bootstrap limit); every other document stays on demand. The
	// session then follows the mandatory rules without relying on the agent
	// to read them.
	InlineMandatory bool `json:"-"`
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
	Deferred        []string              `json:"deferred,omitempty"`
}

type Loader func(context.Context, KnowledgeContextRequest) (KnowledgeContext, error)

// IndexFile is the name of the document index written beside on-demand
// knowledge. The antra knowledge command reads it.
const IndexFile = "index.json"

// ReadsFile is where `antra knowledge show` notes, one id per line, each
// document an agent read from the directory. It is evidence that the agent
// read a document, which an available or listed document is not.
const ReadsFile = "reads.log"

// KnowledgeIndex describes the knowledge one agent may read on demand.
type KnowledgeIndex struct {
	Pack      string            `json:"pack"`
	Version   string            `json:"version"`
	Status    string            `json:"status"`
	Revision  string            `json:"revision"`
	Role      string            `json:"role"`
	Documents []IndexedDocument `json:"documents"`
}

// IndexedDocument is one readable document. Path is relative to the index.
type IndexedDocument struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Kind        string `json:"kind"`
	Status      string `json:"status"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required"`
	Path        string `json:"path"`
}
