package runtime

import (
	"context"

	teamapi "github.com/anvh2/agentic-engineering/app/internal/service/team/api"

	projectapi "github.com/anvh2/agentic-engineering/app/internal/service/project/api"

	projectmodel "github.com/anvh2/agentic-engineering/app/internal/service/project/model"
)

type ExecutionContextSource struct {
	Profile            teamapi.Profile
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

type ExecutionContextPreview struct {
	AgentID               string                              `json:"agentId"`
	AgentName             string                              `json:"agentName"`
	Harness               string                              `json:"harness"`
	Role                  string                              `json:"role"`
	RoleInstructions      string                              `json:"roleInstructions"`
	GlobalDocuments       map[string]string                   `json:"globalDocuments"`
	Assigned              []string                            `json:"assigned"`
	AssignedGroups        []string                            `json:"assignedGroups"`
	KnowledgeRoot         string                              `json:"knowledgeRoot"`
	KnowledgeVersion      string                              `json:"knowledgeVersion"`
	KnowledgeStatus       string                              `json:"knowledgeStatus"`
	KnowledgeRevision     string                              `json:"knowledgeRevision"`
	BootstrapContent      string                              `json:"bootstrapContent"`
	KnowledgeIndex        string                              `json:"knowledgeIndex"`
	LoadedDocuments       []string                            `json:"loadedDocuments"`
	AvailableDocuments    []string                            `json:"availableDocuments"`
	ProjectID             string                              `json:"projectId,omitempty"`
	ProjectName           string                              `json:"projectName,omitempty"`
	ProjectProfile        *projectmodel.ProjectProfile        `json:"projectProfile,omitempty"`
	ProjectTools          map[string]projectmodel.ProjectTool `json:"projectTools,omitempty"`
	ProjectEnvironments   []projectmodel.ProjectEnvironment   `json:"projectEnvironments,omitempty"`
	ProjectSources        map[string][]string                 `json:"projectSources,omitempty"`
	ProjectRepositories   []projectapi.Repository             `json:"projectRepositories,omitempty"`
	ProjectKnowledge      map[string]string                   `json:"projectKnowledge,omitempty"`
	EffectiveInstructions string                              `json:"effectiveInstructions"`
	ContextDigest         string                              `json:"contextDigest"`
	EstimatedTokens       int64                               `json:"estimatedTokens"`
	BuiltAt               string                              `json:"builtAt"`
	IssueSpecificNote     string                              `json:"issueSpecificNote"`
	Directory             string                              `json:"-"`
	Release               func() error                        `json:"-"`
	KnowledgeProblem      error                               `json:"-"`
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

type KnowledgeLoader func(ctx context.Context, profile teamapi.Profile, repositoryDirs []string) (Knowledge, error)
