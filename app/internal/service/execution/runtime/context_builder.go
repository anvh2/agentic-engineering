package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	projectmodel "github.com/anvh2/agentic-engineering/app/internal/service/project/model"
	teammodel "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
)

// ExecutionContextSource is the backend configuration data needed to build an
// execution context. All fields are resolved from SQLite; none come from the
// frontend or from issue-specific runtime state.
type ExecutionContextSource struct {
	// Profile is the agent's persisted Team profile.
	Profile teammodel.Profile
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
	Project *projectmodel.Project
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
	// Harness is the agent's configured native CLI ("Claude" or "Codex").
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
	ProjectRepositories []projectmodel.Repository `json:"projectRepositories,omitempty"`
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

// ContextStore is the SQLite-backed portion of the context resolution.
type ContextStore interface {
	Roles(context.Context) (map[string]string, error)
	GlobalKnowledge(context.Context, string) (map[string]string, error)
	KnowledgeSource(context.Context) (map[string]string, error)
}

// ContextBuilder builds execution contexts from SQLite-sourced configuration.
// Its output is deterministic given the same inputs; it never starts an agent
// or calls any inference API.
type ContextBuilder struct {
	store ContextStore
}

// NewContextBuilder returns a ContextBuilder backed by the given store.
func NewContextBuilder(s ContextStore) *ContextBuilder {
	return &ContextBuilder{store: s}
}

// BuildExecutionContext composes the effective agent execution context from
// SQLite records. The result is the same configuration context that the runtime
// uses when launching an agent turn. It does not start an agent, create an
// execution or call any inference API.
func (b *ContextBuilder) BuildExecutionContext(ctx context.Context, src ExecutionContextSource) (ExecutionContextPreview, error) {
	if err := ctx.Err(); err != nil {
		return ExecutionContextPreview{}, err
	}
	preview := ExecutionContextPreview{
		AgentID:        src.Profile.ID,
		AgentName:      src.Profile.Name,
		Harness:        src.Profile.Harness,
		Role:           src.Profile.Role,
		Assigned:       append([]string(nil), src.Profile.Assigned...),
		AssignedGroups: append([]string(nil), src.Profile.AssignedGroups...),
		BuiltAt:        time.Now().UTC().Format(time.RFC3339Nano),
		IssueSpecificNote: "Issue-specific instructions (objective title, " +
			"teammate identity and repository worktrees) are only available after execution starts " +
			"and are not shown in the configuration preview.",
	}

	// 1. Role instructions — SQLite roles table.
	if b != nil && b.store != nil && src.Profile.Role != "" {
		roles, err := b.store.Roles(ctx)
		if err != nil {
			return ExecutionContextPreview{}, fmt.Errorf("load roles: %w", err)
		}
		if instr, ok := roles[src.Profile.Role]; ok {
			preview.RoleInstructions = instr
		}
	}
	if src.RoleInstructions != "" && preview.RoleInstructions == "" {
		preview.RoleInstructions = src.RoleInstructions
	}

	// 2. Global knowledge documents — SQLite global_knowledge table (DOCUMENT only; never DRAFT).
	if b != nil && b.store != nil {
		docs, err := b.store.GlobalKnowledge(ctx, "DOCUMENT")
		if err != nil {
			return ExecutionContextPreview{}, fmt.Errorf("load global knowledge: %w", err)
		}
		if len(docs) > 0 {
			preview.GlobalDocuments = docs
		}
	}
	if len(src.GlobalDocuments) > 0 && len(preview.GlobalDocuments) == 0 {
		preview.GlobalDocuments = src.GlobalDocuments
	}

	// 3. Knowledge root — prefer profile, fall back to persisted source.
	root := src.KnowledgeRoot
	if root == "" {
		root = src.Profile.KnowledgeRoot
	}
	if root == "" && b != nil && b.store != nil {
		source, err := b.store.KnowledgeSource(ctx)
		if err != nil {
			return ExecutionContextPreview{}, fmt.Errorf("load knowledge source: %w", err)
		}
		root = source["root"]
	}
	preview.KnowledgeRoot = root

	// 4. Engineering knowledge — build context if root is available.
	if root != "" {
		req := knowledge.KnowledgeContextRequest{
			MaterializeDir: src.KnowledgeDirectory,
			AgentID:        src.Profile.ID,
			Task:           src.Task,
			Phase:          src.Phase,
			Root:           root,
			Role:           src.Profile.Role,
			Languages:      src.Profile.Languages,
			Assigned:       src.Profile.Assigned,
			AssignedGroups: src.Profile.AssignedGroups,
			// SQLite is the canonical role text; do not inject it twice.
			SkipRoleDocuments: preview.RoleInstructions != "",
			ManifestFirst:     src.ManifestFirst,
		}
		for _, dir := range src.RepositoryDirs {
			req.Languages = knowledge.RepositoryLanguages(dir, req.Languages)
		}
		kctx, err := knowledge.BuildKnowledgeContext(ctx, req)
		if err != nil {
			preview.KnowledgeVersion = "unavailable"
			preview.KnowledgeStatus = "could not be loaded; check the knowledge source"
			preview.KnowledgeProblem = err
		} else {
			preview.KnowledgeVersion = kctx.Version
			preview.KnowledgeStatus = kctx.Status
			preview.KnowledgeRevision = kctx.Revision
			preview.BootstrapContent = kctx.Bootstrap
			preview.KnowledgeIndex = kctx.Index
			preview.LoadedDocuments = kctx.Loaded
			preview.AvailableDocuments = kctx.Available
			if kctx.Directory != "" {
				if src.KnowledgeDirectory != "" {
					preview.Directory = kctx.Directory // released only when the logical session settles
				} else if src.KeepDirectory {
					dir := kctx.Directory
					preview.Directory = dir
					preview.Release = func() error {
						if err := os.RemoveAll(dir); err != nil {
							return fmt.Errorf("remove temporary knowledge directory: %w", err)
						}
						return nil
					}
				} else {
					if rmErr := os.RemoveAll(kctx.Directory); rmErr != nil {
						return ExecutionContextPreview{}, errors.Join(fmt.Errorf("clean preview knowledge directory: %w", rmErr))
					}
				}
			}
		}
	}

	// 5. Project configuration — applies when a project is selected globally.
	if src.Project != nil {
		p := src.Project
		preview.ProjectID = p.ID
		preview.ProjectName = p.Name
		if p.Profile != (projectmodel.ProjectProfile{}) {
			profile := p.Profile
			preview.ProjectProfile = &profile
		}
		if len(p.Tools) > 0 {
			preview.ProjectTools = p.Tools
		}
		if len(p.Environments) > 0 {
			preview.ProjectEnvironments = append([]projectmodel.ProjectEnvironment(nil), p.Environments...)
		}
		if len(p.Sources) > 0 {
			preview.ProjectSources = p.Sources
		}
		if len(p.Repositories) > 0 {
			preview.ProjectRepositories = append([]projectmodel.Repository(nil), p.Repositories...)
		}
		if len(p.Knowledge) > 0 {
			preview.ProjectKnowledge = p.Knowledge
		}
	}

	// 6. Compose deterministic effective instructions and digest.
	preview.EffectiveInstructions = preview.effectiveInstructions()
	sum := sha256.Sum256([]byte(preview.EffectiveInstructions))
	preview.ContextDigest = hex.EncodeToString(sum[:])

	// 7. Size-derived token estimate (bytes / 4); explicitly not provider-reported usage.
	preview.EstimatedTokens = int64((len(preview.EffectiveInstructions) + 3) / 4)

	return preview, nil
}

// effectiveInstructions composes the full configuration instructions string in a
// deterministic order without duplicate sections or issue-specific prompt data.
func (p ExecutionContextPreview) effectiveInstructions() string {
	var b strings.Builder
	if p.RoleInstructions != "" {
		fmt.Fprintf(&b, "# Role: %s\n%s\n\n", p.Role, strings.TrimSpace(p.RoleInstructions))
	}
	if p.BootstrapContent != "" {
		fmt.Fprintf(&b, "# Engineering Knowledge %s (pack status: %s, revision: %s)\nDocuments marked draft are provisional; approved rules are binding.\n%s\n",
			p.KnowledgeVersion, p.KnowledgeStatus, p.KnowledgeRevision, strings.TrimSpace(p.BootstrapContent))
	}
	if p.KnowledgeIndex != "" {
		fmt.Fprintf(&b, "\n# On-demand knowledge index (read a document only when relevant)\n%s\n", strings.TrimSpace(p.KnowledgeIndex))
	}
	if len(p.GlobalDocuments) > 0 {
		names := make([]string, 0, len(p.GlobalDocuments))
		for name := range p.GlobalDocuments {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			fmt.Fprintf(&b, "\n# Global: %s\n%s\n", name, strings.TrimSpace(p.GlobalDocuments[name]))
		}
	}
	if p.ProjectID != "" {
		var proj strings.Builder
		if p.ProjectProfile != nil {
			pr := p.ProjectProfile
			if pr.Application != "" {
				fmt.Fprintf(&proj, "- Application: %s\n", pr.Application)
			}
			if pr.Architecture != "" {
				fmt.Fprintf(&proj, "- Architecture: %s\n", pr.Architecture)
			}
			if pr.Languages != "" {
				fmt.Fprintf(&proj, "- Languages: %s\n", pr.Languages)
			}
			if pr.Frameworks != "" {
				fmt.Fprintf(&proj, "- Frameworks: %s\n", pr.Frameworks)
			}
			if pr.Storage != "" {
				fmt.Fprintf(&proj, "- Storage: %s\n", pr.Storage)
			}
			if pr.Capabilities != "" {
				fmt.Fprintf(&proj, "- Capabilities: %s\n", pr.Capabilities)
			}
			if pr.Exclude != "" {
				fmt.Fprintf(&proj, "- Exclude: %s\n", pr.Exclude)
			}
			if pr.Instructions != "" {
				fmt.Fprintf(&proj, "\n%s\n", strings.TrimSpace(pr.Instructions))
			}
		}
		if len(p.ProjectTools) > 0 {
			toolNames := make([]string, 0, len(p.ProjectTools))
			for name, tool := range p.ProjectTools {
				if tool.Enabled {
					toolNames = append(toolNames, name)
				}
			}
			sort.Strings(toolNames)
			for _, name := range toolNames {
				tool := p.ProjectTools[name]
				if tool.Notes != "" {
					fmt.Fprintf(&proj, "- Tool %s: %s\n", name, tool.Notes)
				} else {
					fmt.Fprintf(&proj, "- Tool %s: enabled\n", name)
				}
			}
		}
		if len(p.ProjectEnvironments) > 0 {
			for _, env := range p.ProjectEnvironments {
				fmt.Fprintf(&proj, "- Environment %s (%s): target=%s tools=%s\n", env.Name, env.Access, env.Target, env.Tools)
			}
		}
		if len(p.ProjectKnowledge) > 0 {
			kNames := make([]string, 0, len(p.ProjectKnowledge))
			for name := range p.ProjectKnowledge {
				kNames = append(kNames, name)
			}
			sort.Strings(kNames)
			for _, name := range kNames {
				fmt.Fprintf(&proj, "\n## Project Knowledge: %s\n%s\n", name, strings.TrimSpace(p.ProjectKnowledge[name]))
			}
		}
		if proj.Len() > 0 {
			fmt.Fprintf(&b, "\n# Project Configuration: %s (runtime safety rules and permissions remain enforced)\n%s",
				p.ProjectName, proj.String())
		}
	}
	return strings.TrimSpace(b.String())
}

// KnowledgeRoot returns the knowledge pack an agent loads from: its own, or
// else the persisted knowledge source.
func (b *ContextBuilder) KnowledgeRoot(ctx context.Context, profile teammodel.Profile) (string, error) {
	if strings.TrimSpace(profile.KnowledgeRoot) != "" || b == nil || b.store == nil {
		return profile.KnowledgeRoot, nil
	}
	source, err := b.store.KnowledgeSource(ctx)
	if err != nil {
		return "", err
	}
	return source["root"], nil
}
