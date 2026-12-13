package runtime

import (
	"context"

	teamapi "github.com/anvh2/agentic-engineering/app/internal/service/team/api"

	projectapi "github.com/anvh2/agentic-engineering/app/internal/service/project/api"

	projectmodel "github.com/anvh2/agentic-engineering/app/internal/service/project/model"
)

// ExecutionContextSource is the backend configuration data needed to build an
// execution context. All fields are resolved from SQLite; none come from the
// frontend or from issue-specific runtime state.
type ExecutionContextSource struct {
	// Profile is the agent's persisted Team profile.
	Profile teamapi.Profile
	Task    string
	Phase   string
	// RoleInstructions is the content of the role matching Profile.Role.
	// Empty when no matching role is recorded.
	RoleInstructions string
	// GlobalDocuments is the global DOCUMENT kind from SQLite.
	GlobalDocuments map[string]string
	// KnowledgeRoot is the canonical local path of the engineering-knowledge pack.
	// Loaded from the persisted knowledge source when Profile.KnowledgeRoot is empty.
	KnowledgeRoot string
	// Project is the globally selected project. Nil means no project is selected.
	Project *projectapi.Project
	// RepositoryDirs are the resolved local paths for the project's repositories,
	// used to auto-detect languages.
	RepositoryDirs []string
	// KnowledgeDirectory is the stable, application-owned on-demand directory
	// for an execution's logical session. Previews leave it empty.
	KnowledgeDirectory string
	// KeepDirectory keeps the materialized on-demand knowledge directory on disk
	// for the caller to release (used during live execution turns, not previews).
	KeepDirectory bool
	// ManifestFirst injects only Engineering DNA, the role and approved binding
	// documents and lists the other bootstrap documents from the manifest.
	ManifestFirst bool
}

// ExecutionContextPreview is the read-only result of BuildExecutionContext.
// It is returned to the UI and used by the runtime: both call the same builder.
type ExecutionContextPreview struct {
	// AgentID identifies the agent this context was built for.
	AgentID string `json:"agentId"`
	// AgentName is the agent's display name.
	AgentName string `json:"agentName"`
	// Harness is the agent's configured native CLI ("CLAUDE" or "CODEX").
	Harness string `json:"harness"`
	// Role is the agent's configured role.
	Role string `json:"role"`
	// RoleInstructions is the content resolved for the agent's role.
	RoleInstructions string `json:"roleInstructions"`
	// GlobalDocuments holds the global knowledge documents (name -> content).
	GlobalDocuments map[string]string `json:"globalDocuments"`
	// Assigned lists on-demand knowledge document IDs assigned to the agent.
	Assigned []string `json:"assigned"`
	// AssignedGroups lists knowledge group IDs assigned to the agent.
	AssignedGroups []string `json:"assignedGroups"`
	// KnowledgeRoot is the resolved knowledge source root directory.
	KnowledgeRoot string `json:"knowledgeRoot"`
	// KnowledgeVersion is the engineering-knowledge pack version.
	KnowledgeVersion string `json:"knowledgeVersion"`
	// KnowledgeStatus is the pack's approval status.
	KnowledgeStatus string `json:"knowledgeStatus"`
	// KnowledgeRevision is the Git revision of the pack at build time.
	KnowledgeRevision string `json:"knowledgeRevision"`
	// BootstrapContent is the concatenated bootstrap documents injected into instructions.
	BootstrapContent string `json:"bootstrapContent"`
	// KnowledgeIndex lists on-demand document headers.
	KnowledgeIndex string `json:"knowledgeIndex"`
	// LoadedDocuments lists knowledge document IDs in the bootstrap.
	LoadedDocuments []string `json:"loadedDocuments"`
	// AvailableDocuments lists on-demand document IDs.
	AvailableDocuments []string `json:"availableDocuments"`
	// ProjectID is the ID of the applied project, empty when none.
	ProjectID string `json:"projectId,omitempty"`
	// ProjectName is the display name of the applied project.
	ProjectName string `json:"projectName,omitempty"`
	// ProjectProfile contains the project technology and instruction profile.
	ProjectProfile *projectmodel.ProjectProfile `json:"projectProfile,omitempty"`
	// ProjectTools contains enabled tools and non-secret usage notes.
	ProjectTools map[string]projectmodel.ProjectTool `json:"projectTools,omitempty"`
	// ProjectEnvironments contains non-secret environment references.
	ProjectEnvironments []projectmodel.ProjectEnvironment `json:"projectEnvironments,omitempty"`
	// ProjectSources contains repository discovery roots mapped to repo IDs.
	ProjectSources map[string][]string `json:"projectSources,omitempty"`
	// ProjectRepositories lists repositories linked to the project.
	ProjectRepositories []projectapi.Repository `json:"projectRepositories,omitempty"`
	// ProjectKnowledge contains project-scoped document overrides.
	ProjectKnowledge map[string]string `json:"projectKnowledge,omitempty"`
	// EffectiveInstructions is the deterministic, composed configuration instructions
	// (without issue-specific runtime objective/worktree data).
	EffectiveInstructions string `json:"effectiveInstructions"`
	// ContextDigest is the SHA-256 hex digest of EffectiveInstructions.
	ContextDigest string `json:"contextDigest"`
	// EstimatedTokens is the size-derived token estimate of the effective context.
	EstimatedTokens int64 `json:"estimatedTokens"`
	// BuiltAt is when this context snapshot was created (UTC, RFC3339Nano).
	BuiltAt string `json:"builtAt"`
	// IssueSpecificNote explains that issue-scoped instructions are not included.
	IssueSpecificNote string `json:"issueSpecificNote"`
	// Directory is the materialized on-demand knowledge directory when KeepDirectory is true.
	Directory string `json:"-"`
	// Release cleans up Directory when KeepDirectory is true.
	Release func() error `json:"-"`
	// KnowledgeProblem keeps the cause for the caller's log. The preview itself
	// carries no internal error text.
	KnowledgeProblem error `json:"-"`
}

// Knowledge is the engineering knowledge selected for one agent.
type Knowledge struct {
	Version   string
	Status    string
	Revision  string
	Bootstrap string
	Index     string
	Loaded    []string // selected for this turn
	Available []string // on-demand files materialized for this turn
	Directory string   // on-demand documents; valid until Release
	Release   func() error
}

// KnowledgeLoader loads an agent's knowledge for the given repositories.
type KnowledgeLoader func(ctx context.Context, profile teamapi.Profile, repositoryDirs []string) (Knowledge, error)
