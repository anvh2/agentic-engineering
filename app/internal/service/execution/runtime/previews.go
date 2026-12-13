package runtime

import (
	"context"
	"errors"
	"slices"
	"strings"

	teamapi "github.com/anvh2/agentic-engineering/app/internal/service/team/api"

	projectapi "github.com/anvh2/agentic-engineering/app/internal/service/project/api"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"
	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// Agents lists the configured Team profiles.
type Agents interface {
	List(context.Context) ([]teamapi.Profile, error)
}

// Projects reads a configured project.
type Projects interface {
	WorkingProject(context.Context, string) (projectapi.Project, error)
}

// Previews composes, without creating an execution or launching an agent, the
// context a configured agent's turn would receive.
type Previews struct {
	agents   Agents
	projects Projects
	builder  *ContextBuilder
	log      logr.Logger
}

// NewPreviews returns Previews that compose with builder, the same
// ContextBuilder execution uses.
func NewPreviews(agents Agents, projects Projects, builder *ContextBuilder, log logr.Logger) *Previews {
	return &Previews{agents: agents, projects: projects, builder: builder, log: log}
}

// Context returns the execution context of an agent within an optional project.
// A project that no longer exists applies no project configuration.
func (p *Previews) Context(ctx context.Context, agentID, projectID string) (runtimeapi.ExecutionContextPreview, error) {
	logger := p.log.WithName("Previews.Context").WithValues("agent_id", agentID)
	if strings.TrimSpace(agentID) == "" {
		return runtimeapi.ExecutionContextPreview{}, erp.IssueInvalid
	}
	agents, err := p.agents.List(ctx)
	if err != nil {
		return runtimeapi.ExecutionContextPreview{}, err
	}
	index := slices.IndexFunc(agents, func(a teamapi.Profile) bool { return a.ID == agentID })
	if index < 0 {
		return runtimeapi.ExecutionContextPreview{}, erp.IssueNotFound
	}
	source := runtimeapi.ExecutionContextSource{Profile: agents[index]}
	if strings.TrimSpace(projectID) != "" {
		project, err := p.projects.WorkingProject(ctx, projectID)
		found := true
		if errors.Is(err, store.ErrMissing) {
			found, err = false, nil
		}
		if err != nil {
			logger.Error(err, "Projects.WorkingProject")
			return runtimeapi.ExecutionContextPreview{}, erp.IssueExecutionFailed
		}
		if found {
			source.Project = &project
			for _, r := range project.Repositories {
				if r.Path != "" {
					source.RepositoryDirs = append(source.RepositoryDirs, r.Path)
				}
			}
		}
	}
	preview, err := p.builder.BuildExecutionContext(ctx, source)
	if err != nil {
		logger.Error(err, "BuildExecutionContext")
		return runtimeapi.ExecutionContextPreview{}, erp.IssueExecutionFailed
	}
	if preview.KnowledgeProblem != nil {
		logger.Error(preview.KnowledgeProblem, "BuildKnowledgeContext")
	}
	return preview, nil
}
