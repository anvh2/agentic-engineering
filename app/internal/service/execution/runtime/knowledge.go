package runtime

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	teammodel "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
)

// pinnedKnowledgeVersion is the engineering knowledge release verified for issue execution.
const pinnedKnowledgeVersion = "1.0.0"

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
type KnowledgeLoader func(ctx context.Context, profile teammodel.Profile, repositoryDirs []string) (Knowledge, error)

// LoadAgentKnowledge selects the agent's engineering knowledge for the
// languages of every repository it will work in.
func LoadAgentKnowledge(ctx context.Context, profile teammodel.Profile, repositoryDirs []string) (Knowledge, error) {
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
		Loaded:    selected.Loaded,
		Available: selected.Available,
		Directory: selected.Directory,
		Release:   release,
	}, nil
}
