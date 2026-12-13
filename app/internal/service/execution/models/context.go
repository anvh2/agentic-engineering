package models

import (
	"context"

	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
	teamapi "github.com/anvh2/agentic-engineering/app/api/team"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

type ContextSource struct {
	Agent              teamapi.Agent
	Task               string
	Phase              string
	RoleInstructions   string
	GlobalDocuments    map[string]string
	KnowledgeRoot      string
	Project            *projectapi.Project
	RepositoryDirs     []string
	KnowledgeDirectory string
	KeepDirectory      bool
	ManifestFirst      bool
}

type ContextPreview struct {
	AgentID               int64                         `json:"agent_id"`
	AgentName             string                        `json:"agent_name"`
	Harness               models.Harness                `json:"harness"`
	Role                  string                        `json:"role"`
	RoleInstructions      string                        `json:"role_instructions"`
	GlobalDocuments       map[string]string             `json:"global_documents"`
	Assigned              []string                      `json:"assigned"`
	AssignedGroups        []string                      `json:"assigned_groups"`
	KnowledgeRoot         string                        `json:"knowledge_root"`
	KnowledgeVersion      string                        `json:"knowledge_version"`
	KnowledgeStatus       string                        `json:"knowledge_status"`
	KnowledgeRevision     string                        `json:"knowledge_revision"`
	BootstrapContent      string                        `json:"bootstrap_content"`
	KnowledgeIndex        string                        `json:"knowledge_index"`
	LoadedDocuments       []string                      `json:"loaded_documents"`
	AvailableDocuments    []string                      `json:"available_documents"`
	ProjectID             int64                         `json:"project_id,omitempty"`
	ProjectName           string                        `json:"project_name,omitempty"`
	ProjectProfile        *models.ProjectProfile        `json:"project_profile,omitempty"`
	ProjectTools          map[string]models.ProjectTool `json:"project_tools,omitempty"`
	ProjectEnvironments   []models.ProjectEnvironment   `json:"project_environments,omitempty"`
	ProjectSources        map[string][]string           `json:"project_sources,omitempty"`
	ProjectRepositories   []models.Repository           `json:"project_repositories,omitempty"`
	ProjectKnowledge      map[string]string             `json:"project_knowledge,omitempty"`
	EffectiveInstructions string                        `json:"effective_instructions"`
	ContextDigest         string                        `json:"context_digest"`
	EstimatedTokens       int64                         `json:"estimated_tokens"`
	BuiltAt               string                        `json:"built_at"`
	IssueSpecificNote     string                        `json:"issue_specific_note"`
	Directory             string                        `json:"-"`
	Release               func() error                  `json:"-"`
	KnowledgeProblem      error                         `json:"-"`
}

type Knowledge struct {
	Version   string
	Status    string
	Revision  string
	Bootstrap string
	Index     string
	Loaded    []string
	Available []string
	Directory string
	Release   func() error
}

type KnowledgeLoader func(ctx context.Context, agent teamapi.Agent, repositoryDirs []string) (Knowledge, error)
