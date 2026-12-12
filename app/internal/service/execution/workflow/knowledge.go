package issues

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/google/uuid"

	configuration "github.com/anvh2/agentic-engineering/app/internal/service/configuration/model"
	coordination "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	teammodel "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
)

// The engineering knowledge release verified for issue execution.
const pinnedKnowledgeVersion = "1.0.0"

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

func initialPurpose(p *participant) string {
	if p.duty == "REVIEWER" {
		return purposeReview
	}
	return purposeImplement
}

// knowledgeSessionDir belongs to the worktree generation, not an individual
// turn or retry attempt. Fresh starts get a new generation; a retry or app
// recovery uses the same path while its native sessions remain resumable.
func (s *Service) knowledgeSessionDir(e *execution, duty coordination.Duty) (string, error) {
	if _, err := uuid.Parse(e.uid); err != nil {
		return "", fmt.Errorf("invalid execution identity: %w", err)
	}
	return filepath.Join(s.evidenceDir, "knowledge", e.uid, strconv.Itoa(e.firstAttempt()), string(duty)), nil
}

func (s *Service) releaseKnowledgeGeneration(e *execution, generation int) error {
	if generation < 1 {
		return errors.New("invalid knowledge generation")
	}
	if _, err := uuid.Parse(e.uid); err != nil {
		return fmt.Errorf("invalid execution identity: %w", err)
	}
	return os.RemoveAll(filepath.Join(s.evidenceDir, "knowledge", e.uid, strconv.Itoa(generation)))
}

func (s *Service) releaseHistoricalKnowledge(e *execution) error {
	if _, err := uuid.Parse(e.uid); err != nil {
		return fmt.Errorf("invalid execution identity: %w", err)
	}
	root := filepath.Join(s.evidenceDir, "knowledge", e.uid)
	entries, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		generation, err := strconv.Atoi(entry.Name())
		if err == nil && generation > 0 && generation < e.firstAttempt() {
			if err := s.releaseKnowledgeGeneration(e, generation); err != nil {
				return err
			}
		}
	}
	return nil
}

// turnKnowledge materializes exactly the task/phase selection advertised for this
// turn. Native sessions retain the original bootstrap; only the on-demand index
// and directory can expand between phases.
func (s *Service) turnKnowledge(ctx context.Context, e *execution, p *participant, dirs []string, phase string) (Knowledge, error) {
	if s.contextBuilder == nil {
		return s.knowledge(ctx, p.profile, dirs)
	}
	knowledgeDir, err := s.knowledgeSessionDir(e, p.duty)
	if err != nil {
		return Knowledge{}, err
	}
	preview, err := s.contextBuilder.BuildExecutionContext(ctx, ExecutionContextSource{
		Profile: p.profile, Project: e.projectSnapshot, RepositoryDirs: dirs,
		Task:  e.request.Title + " " + e.request.Description,
		Phase: phase, KnowledgeDirectory: knowledgeDir, ManifestFirst: s.manifestFirst(ctx),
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
		Index: preview.KnowledgeIndex, Loaded: preview.LoadedDocuments, Available: preview.AvailableDocuments,
		Directory: preview.Directory, Release: preview.Release}, nil
}

// manifestFirst reports whether a new native session starts with the minimal
// bootstrap. It is the default; an unreadable setting keeps it, because loading
// less up front never hides a document from discovery.
func (s *Service) manifestFirst(ctx context.Context) bool {
	if s.settings == nil {
		return true
	}
	settings, err := s.settings(ctx)
	return err != nil || settings.Loading() == configuration.KnowledgeManifestFirst
}
