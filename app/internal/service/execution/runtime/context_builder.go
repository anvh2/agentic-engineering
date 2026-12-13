package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	teamapi "github.com/anvh2/agentic-engineering/app/internal/service/team/api"

	projectapi "github.com/anvh2/agentic-engineering/app/internal/service/project/api"

	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"
	knowledgeapi "github.com/anvh2/agentic-engineering/app/internal/service/knowledge/api"
	knowledgemodel "github.com/anvh2/agentic-engineering/app/internal/service/knowledge/model"

	projectmodel "github.com/anvh2/agentic-engineering/app/internal/service/project/model"
)

type ContextStore interface {
	Roles(context.Context) (map[string]string, error)
	GlobalKnowledge(context.Context, knowledgemodel.Kind) (map[string]string, error)
	KnowledgeSource(context.Context) (knowledgemodel.Source, error)
}

type ContextBuilder struct {
	store ContextStore
	load  knowledgeapi.Loader
}

func NewContextBuilder(s ContextStore, load knowledgeapi.Loader) *ContextBuilder {
	return &ContextBuilder{store: s, load: load}
}

func (b *ContextBuilder) BuildExecutionContext(ctx context.Context, src runtimeapi.ExecutionContextSource) (runtimeapi.ExecutionContextPreview, error) {
	if err := ctx.Err(); err != nil {
		return runtimeapi.ExecutionContextPreview{}, err
	}
	preview := runtimeapi.ExecutionContextPreview{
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

	if b != nil && b.store != nil && src.Profile.Role != "" {
		roles, err := b.store.Roles(ctx)
		if err != nil {
			return runtimeapi.ExecutionContextPreview{}, fmt.Errorf("load roles: %w", err)
		}
		if instr, ok := roles[src.Profile.Role]; ok {
			preview.RoleInstructions = instr
		}
	}
	if src.RoleInstructions != "" && preview.RoleInstructions == "" {
		preview.RoleInstructions = src.RoleInstructions
	}

	if b != nil && b.store != nil {
		docs, err := b.store.GlobalKnowledge(ctx, knowledgemodel.KindDocument)
		if err != nil {
			return runtimeapi.ExecutionContextPreview{}, fmt.Errorf("load global knowledge: %w", err)
		}
		if len(docs) > 0 {
			preview.GlobalDocuments = docs
		}
	}
	if len(src.GlobalDocuments) > 0 && len(preview.GlobalDocuments) == 0 {
		preview.GlobalDocuments = src.GlobalDocuments
	}

	root := src.KnowledgeRoot
	if root == "" {
		root = src.Profile.KnowledgeRoot
	}
	if root == "" && b != nil && b.store != nil {
		source, err := b.store.KnowledgeSource(ctx)
		if err != nil {
			return runtimeapi.ExecutionContextPreview{}, fmt.Errorf("load knowledge source: %w", err)
		}
		root = source.Root
	}
	preview.KnowledgeRoot = root

	if root != "" {
		req := knowledgeapi.KnowledgeContextRequest{
			MaterializeDir:    src.KnowledgeDirectory,
			AgentID:           src.Profile.ID,
			Task:              src.Task,
			Phase:             src.Phase,
			Root:              root,
			Role:              src.Profile.Role,
			Languages:         src.Profile.Languages,
			Assigned:          src.Profile.Assigned,
			AssignedGroups:    src.Profile.AssignedGroups,
			SkipRoleDocuments: preview.RoleInstructions != "",
			ManifestFirst:     src.ManifestFirst,
			LanguageDirs:      src.RepositoryDirs,
		}
		kctx, err := b.load(ctx, req)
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
					preview.Directory = kctx.Directory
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
						return runtimeapi.ExecutionContextPreview{}, errors.Join(fmt.Errorf("clean preview knowledge directory: %w", rmErr))
					}
				}
			}
		}
	}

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
			preview.ProjectRepositories = append([]projectapi.Repository(nil), p.Repositories...)
		}
		if len(p.Knowledge) > 0 {
			preview.ProjectKnowledge = p.Knowledge
		}
	}

	preview.EffectiveInstructions = effectiveInstructions(preview)
	sum := sha256.Sum256([]byte(preview.EffectiveInstructions))
	preview.ContextDigest = hex.EncodeToString(sum[:])

	preview.EstimatedTokens = int64((len(preview.EffectiveInstructions) + 3) / 4)

	return preview, nil
}

func (b *ContextBuilder) KnowledgeRoot(ctx context.Context, profile teamapi.Profile) (string, error) {
	if strings.TrimSpace(profile.KnowledgeRoot) != "" || b == nil || b.store == nil {
		return profile.KnowledgeRoot, nil
	}
	source, err := b.store.KnowledgeSource(ctx)
	if err != nil {
		return "", err
	}
	return source.Root, nil
}
