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
