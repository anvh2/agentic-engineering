package runtime

import (
	"context"
	"errors"
	"fmt"
	"os"

	"strconv"

	knowledgeapi "github.com/anvh2/agentic-engineering/app/api/knowledge"
	teamapi "github.com/anvh2/agentic-engineering/app/api/team"
	exemodels "github.com/anvh2/agentic-engineering/app/internal/service/execution/models"
)

const pinnedKnowledgeVersion = "1.0.0"

func (b *ContextBuilder) LoadAgentKnowledge(ctx context.Context, member teamapi.Agent, repositoryDirs []string) (exemodels.Knowledge, error) {
	request := knowledgeapi.KnowledgeContextRequest{
		AgentID:        strconv.FormatInt(member.ID, 10),
		Root:           member.Metadata.KnowledgeRoot,
		Role:           member.Role.Name,
		Languages:      member.Metadata.Languages,
		LanguageDirs:   repositoryDirs,
		Assigned:       member.Metadata.Assigned,
		AssignedGroups: member.Metadata.AssignedGroups,
	}
	selected, err := b.load(ctx, request)
	if err != nil {
		return exemodels.Knowledge{}, fmt.Errorf("load engineering knowledge: %w", err)
	}
	release := func() error {
		if selected.Directory != "" {
			if err := os.RemoveAll(selected.Directory); err != nil {
				return fmt.Errorf("remove temporary knowledge directory: %w", err)
			}
		}
		return nil
	}
	if selected.Version != pinnedKnowledgeVersion {
		versionErr := fmt.Errorf("execution is pinned to engineering-knowledge %s, found %s", pinnedKnowledgeVersion, selected.Version)
		return exemodels.Knowledge{}, errors.Join(versionErr, release())
	}
	return exemodels.Knowledge{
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
