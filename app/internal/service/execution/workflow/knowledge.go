package workflow

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"
	"github.com/google/uuid"

	configuration "github.com/anvh2/agentic-engineering/app/internal/service/configuration/model"

	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
)

func initialPurpose(p *participant) string {
	if p.duty == "REVIEWER" {
		return purposeReview
	}
	return purposeImplement
}

// knowledgeSessionDir belongs to the worktree generation, not an individual
// turn or retry attempt. Fresh starts get a new generation; a retry or app
// recovery uses the same path while its native sessions remain resumable.
func (s *Service) knowledgeSessionDir(e *execution, duty runtimemodel.Duty) (string, error) {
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
func (s *Service) turnKnowledge(ctx context.Context, e *execution, p *participant, dirs []string, phase string) (runtimeapi.Knowledge, error) {
	if s.contextBuilder == nil {
		return s.knowledge(ctx, p.profile, dirs)
	}
	knowledgeDir, err := s.knowledgeSessionDir(e, p.duty)
	if err != nil {
		return runtimeapi.Knowledge{}, err
	}
	previewSource := runtimeapi.ExecutionContextSource{
		Profile:            p.profile,
		Project:            e.projectSnapshot,
		RepositoryDirs:     dirs,
		Task:               e.request.Title + " " + e.request.Description,
		Phase:              phase,
		KnowledgeDirectory: knowledgeDir,
		ManifestFirst:      s.manifestFirst(ctx),
	}
	preview, err := s.contextBuilder.BuildExecutionContext(ctx, previewSource)
	if err != nil {
		return runtimeapi.Knowledge{}, err
	}
	if preview.KnowledgeRoot == "" {
		return s.knowledge(ctx, p.profile, dirs)
	}
	if preview.KnowledgeProblem != nil {
		return runtimeapi.Knowledge{}, preview.KnowledgeProblem
	}
	return runtimeapi.Knowledge{
		Version:   preview.KnowledgeVersion,
		Status:    preview.KnowledgeStatus,
		Revision:  preview.KnowledgeRevision,
		Bootstrap: preview.BootstrapContent,
		Index:     preview.KnowledgeIndex,
		Loaded:    preview.LoadedDocuments,
		Available: preview.AvailableDocuments,
		Directory: preview.Directory,
		Release:   preview.Release,
	}, nil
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
