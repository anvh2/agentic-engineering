package runtime

import (
	"context"
	"errors"
	"fmt"
	"os"

	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"
	knowledgeapi "github.com/anvh2/agentic-engineering/app/internal/service/knowledge/api"

	teammodel "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
)

// pinnedKnowledgeVersion is the engineering knowledge release verified for issue execution.
const pinnedKnowledgeVersion = "1.0.0"

// LoadAgentKnowledge selects the agent's engineering knowledge for the
// languages of every repository it will work in.
func (b *ContextBuilder) LoadAgentKnowledge(ctx context.Context, profile teammodel.Profile, repositoryDirs []string) (runtimeapi.Knowledge, error) {
	request := knowledgeapi.KnowledgeContextRequest{
		AgentID:        profile.ID,
		Root:           profile.KnowledgeRoot,
		Role:           profile.Role,
		Languages:      profile.Languages,
		LanguageDirs:   repositoryDirs,
		Assigned:       profile.Assigned,
		AssignedGroups: profile.AssignedGroups,
	}
	selected, err := b.load(ctx, request)
	if err != nil {
		return runtimeapi.Knowledge{}, fmt.Errorf("load engineering knowledge: %w", err)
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
		return runtimeapi.Knowledge{}, errors.Join(versionErr, release())
	}
	return runtimeapi.Knowledge{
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
