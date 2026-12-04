package issues

import (
	"context"
	"errors"
	"fmt"
	"os"

	model "github.com/anvh2/agentic-engineering/app/internal/models/team"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	"github.com/anvh2/agentic-engineering/app/internal/service/team"
)

// The engineering knowledge release verified for issue execution.
const pinnedKnowledgeVersion = "1.0.0"

// LoadAgentKnowledge selects the agent's engineering knowledge for the
// languages of every repository it will work in.
func LoadAgentKnowledge(ctx context.Context, profile team.Profile, repositoryDirs []string) (Knowledge, error) {
	languages := profile.Languages
	for _, dir := range repositoryDirs {
		languages = knowledge.RepositoryLanguages(dir, languages)
	}
	selected, err := knowledge.BuildKnowledgeContext(ctx, knowledge.KnowledgeContextRequest{
		AgentID:        profile.ID,
		Root:           profile.KnowledgeRoot,
		Role:           profile.Role,
		Languages:      languages,
		Assigned:       profile.Assigned,
		AssignedGroups: profile.AssignedGroups,
	})
	if err != nil {
		return Knowledge{}, fmt.Errorf("load engineering knowledge: %w", err)
	}
	release := func() error {
		if selected.Directory != "" {
			if err := os.RemoveAll(selected.Directory); err != nil {
				// Report failure because the directory contains a temporary knowledge copy.
				return fmt.Errorf("remove temporary knowledge directory: %w", err)
			}
		}
		return nil
	}
	if selected.Version != pinnedKnowledgeVersion {
		versionErr := fmt.Errorf("execution is pinned to engineering-knowledge %s, found %s", pinnedKnowledgeVersion, selected.Version)
		return Knowledge{}, errors.Join(versionErr, release())
	}
	return Knowledge{
		Version:   selected.Version,
		Status:    selected.Status,
		Revision:  selected.Revision,
		Bootstrap: selected.Bootstrap,
		Index:     selected.Index,
		Directory: selected.Directory,
		Release:   release,
	}, nil
}

func initialPurpose(p *participant) string {
	if p.duty == "REVIEWER" {
		return purposeReview
	}
	return purposeImplement
}

// turnKnowledge materializes exactly the task/phase selection advertised for this
// turn. Native sessions retain the original bootstrap; only the on-demand index
// and directory can expand between phases.
func (s *Service) turnKnowledge(ctx context.Context, e *execution, p *participant, dirs []string, phase string) (Knowledge, error) {
	if s.contextBuilder == nil {
		return s.knowledge(ctx, p.profile, dirs)
	}
	preview, err := s.contextBuilder.BuildExecutionContext(ctx, ExecutionContextSource{
		Profile: p.profile, Project: e.projectSnapshot, RepositoryDirs: dirs,
		Task:  e.request.Title + " " + e.request.Description + " " + e.request.AcceptanceCriteria,
		Phase: phase, KeepDirectory: true, ManifestFirst: s.manifestFirst(ctx),
	})
	if err != nil {
		return Knowledge{}, err
	}
	if preview.KnowledgeRoot == "" {
		return s.knowledge(ctx, p.profile, dirs)
	}
	if preview.knowledgeProblem != nil {
		return Knowledge{}, preview.knowledgeProblem
	}
	return Knowledge{Version: preview.KnowledgeVersion, Status: preview.KnowledgeStatus,
		Revision: preview.KnowledgeRevision, Bootstrap: preview.BootstrapContent,
		Index: preview.KnowledgeIndex, Directory: preview.Directory, Release: preview.Release}, nil
}

// manifestFirst reports whether a new native session starts with the minimal
// bootstrap. It is the default; an unreadable setting keeps it, because loading
// less up front never hides a document from discovery.
func (s *Service) manifestFirst(ctx context.Context) bool {
	if s.settings == nil {
		return true
	}
	settings, err := s.settings(ctx)
	return err != nil || settings.Loading() == model.KnowledgeManifestFirst
}
