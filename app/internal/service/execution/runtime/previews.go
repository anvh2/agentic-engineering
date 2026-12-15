package runtime

import (
	"context"
	"errors"

	"github.com/go-logr/logr"

	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
	teamapi "github.com/anvh2/agentic-engineering/app/api/team"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	exemodels "github.com/anvh2/agentic-engineering/app/internal/service/execution/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

type PreviewStore interface {
	AgentWithRole(ctx context.Context, id int64) (teamapi.Agent, error)
	Project(ctx context.Context, id int64) (projectapi.Project, error)
}

type Previews struct {
	store   PreviewStore
	builder *ContextBuilder
	log     logr.Logger
}

func NewPreviews(store PreviewStore, builder *ContextBuilder, log logr.Logger) *Previews {
	return &Previews{store: store, builder: builder, log: log}
}

func (p *Previews) Context(ctx context.Context, agentID, projectID int64) (exemodels.ContextPreview, error) {
	logger := p.log.WithName("Previews.Context").WithValues("agent_id", agentID)
	if agentID <= 0 {
		return exemodels.ContextPreview{}, erp.IssueInvalid
	}
	member, err := p.store.AgentWithRole(ctx, agentID)
	if errors.Is(err, store.ErrMissing) {
		return exemodels.ContextPreview{}, erp.IssueNotFound
	}
	if err != nil {
		logger.Error(err, "Store.AgentWithRole")
		return exemodels.ContextPreview{}, erp.Internal
	}
	source := exemodels.ContextSource{Agent: member}
	if projectID > 0 {
		project, err := p.store.Project(ctx, projectID)
		if err != nil && !errors.Is(err, store.ErrMissing) {
			logger.Error(err, "Store.Project")
			return exemodels.ContextPreview{}, erp.Internal
		}
		if err == nil {
			source.Project = &project
			for _, repository := range project.Repositories {
				if repository.LocalPath != "" {
					source.RepositoryDirs = append(source.RepositoryDirs, repository.LocalPath)
				}
			}
		}
	}
	preview, err := p.builder.Build(ctx, source)
	if err != nil {
		logger.Error(err, "ContextBuilder.Build")
		return exemodels.ContextPreview{}, erp.Internal
	}
	if preview.KnowledgeProblem != nil {
		logger.Error(preview.KnowledgeProblem, "BuildKnowledgeContext")
	}
	return preview, nil
}
