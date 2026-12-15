package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	knowledgeapi "github.com/anvh2/agentic-engineering/app/api/knowledge"
	teamapi "github.com/anvh2/agentic-engineering/app/api/team"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	exemodels "github.com/anvh2/agentic-engineering/app/internal/service/execution/models"
)

type ContextStore interface {
	Knowledge(ctx context.Context, status models.KnowledgeStatus) ([]models.Knowledge, error)
	Settings(ctx context.Context) (models.Settings, error)
}

type ContextBuilder struct {
	store ContextStore
	load  knowledgeapi.Loader
}

func NewContextBuilder(s ContextStore, load knowledgeapi.Loader) *ContextBuilder {
	return &ContextBuilder{store: s, load: load}
}

func (b *ContextBuilder) Build(ctx context.Context, src exemodels.ContextSource) (exemodels.ContextPreview, error) {
	if err := ctx.Err(); err != nil {
		return exemodels.ContextPreview{}, err
	}
	member := src.Agent
	preview := exemodels.ContextPreview{
		AgentID:        member.ID,
		AgentName:      member.Name,
		Harness:        member.Harness,
		Role:           member.Role.Name,
		Assigned:       append([]string(nil), member.Metadata.Assigned...),
		AssignedGroups: append([]string(nil), member.Metadata.AssignedGroups...),
		BuiltAt:        time.Now().UTC().Format(time.RFC3339Nano),
		IssueSpecificNote: "Issue-specific instructions (execution title, " +
			"teammate identity and repository worktrees) are only available after execution starts " +
			"and are not shown in the configuration preview.",
		RoleInstructions: member.Role.Instructions,
	}
	if src.RoleInstructions != "" && preview.RoleInstructions == "" {
		preview.RoleInstructions = src.RoleInstructions
	}

	if b != nil && b.store != nil {
		documents, err := b.store.Knowledge(ctx, models.KnowledgeStatusPublished)
		if err != nil {
			return exemodels.ContextPreview{}, fmt.Errorf("load global knowledge: %w", err)
		}
		if len(documents) > 0 {
			preview.GlobalDocuments = make(map[string]string, len(documents))
			for _, document := range documents {
				preview.GlobalDocuments[document.Name] = document.Content
			}
		}
	}
	if len(src.GlobalDocuments) > 0 && len(preview.GlobalDocuments) == 0 {
		preview.GlobalDocuments = src.GlobalDocuments
	}

	root := src.KnowledgeRoot
	if root == "" {
		root = member.Metadata.KnowledgeRoot
	}
	if root == "" && b != nil && b.store != nil {
		settings, err := b.store.Settings(ctx)
		if err != nil {
			return exemodels.ContextPreview{}, fmt.Errorf("load knowledge source: %w", err)
		}
		if settings.Metadata.KnowledgeSource != nil {
			root = settings.Metadata.KnowledgeSource.Root
		}
	}
	preview.KnowledgeRoot = root

	if root != "" {
		req := knowledgeapi.KnowledgeContextRequest{
			MaterializeDir:    src.KnowledgeDirectory,
			AgentID:           strconv.FormatInt(member.ID, 10),
			Task:              src.Task,
			Phase:             src.Phase,
			Root:              root,
			Role:              member.Role.Name,
			Languages:         member.Metadata.Languages,
			Assigned:          member.Metadata.Assigned,
			AssignedGroups:    member.Metadata.AssignedGroups,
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
						return exemodels.ContextPreview{}, errors.Join(fmt.Errorf("clean preview knowledge directory: %w", rmErr))
					}
				}
			}
		}
	}

	if src.Project != nil {
		p := src.Project
		preview.ProjectID = p.ID
		preview.ProjectName = p.Name
		if p.Metadata.Profile != (models.ProjectProfile{}) {
			profile := p.Metadata.Profile
			preview.ProjectProfile = &profile
		}
		if len(p.Metadata.Tools) > 0 {
			preview.ProjectTools = p.Metadata.Tools
		}
		if len(p.Metadata.Environments) > 0 {
			preview.ProjectEnvironments = append([]models.ProjectEnvironment(nil), p.Metadata.Environments...)
		}
		if len(p.Metadata.Sources) > 0 {
			preview.ProjectSources = p.Metadata.Sources
		}
		if len(p.Repositories) > 0 {
			preview.ProjectRepositories = append([]models.Repository(nil), p.Repositories...)
		}
		if len(p.Metadata.Knowledge) > 0 {
			preview.ProjectKnowledge = p.Metadata.Knowledge
		}
	}

	preview.EffectiveInstructions = effectiveInstructions(preview)
	sum := sha256.Sum256([]byte(preview.EffectiveInstructions))
	preview.ContextDigest = hex.EncodeToString(sum[:])

	preview.EstimatedTokens = int64((len(preview.EffectiveInstructions) + 3) / 4)

	return preview, nil
}

func (b *ContextBuilder) KnowledgeRoot(ctx context.Context, member teamapi.Agent) (string, error) {
	if strings.TrimSpace(member.Metadata.KnowledgeRoot) != "" || b == nil || b.store == nil {
		return member.Metadata.KnowledgeRoot, nil
	}
	settings, err := b.store.Settings(ctx)
	if err != nil || settings.Metadata.KnowledgeSource == nil {
		return "", err
	}
	return settings.Metadata.KnowledgeSource.Root, nil
}
