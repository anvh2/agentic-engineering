package project

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	api "github.com/anvh2/agentic-engineering/app/api/project"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

var projectKey = regexp.MustCompile(`^[A-Z][A-Z0-9]{0,7}$`)

func (s *service) Save(ctx context.Context, input api.Project) (api.Project, error) {
	logger := s.log.WithName("Project.Save")
	if err := validate(input); err != nil {
		return api.Project{}, err
	}
	input = normalize(input)

	var (
		current api.Project
		linked  = map[string]bool{}
	)
	if input.ID != 0 {
		stored, err := s.store.Project(ctx, input.ID)
		if errors.Is(err, store.ErrMissing) {
			return api.Project{}, erp.NotFound
		}
		if err != nil {
			logger.Error(err, "Store.Project")
			return api.Project{}, erp.IssueExecutionFailed
		}
		current = stored
	}
	for _, repository := range current.Repositories {
		linked[repository.LocalPath] = true
	}
	for i, repository := range input.Repositories {
		if linked[repository.LocalPath] {
			continue
		}
		resolved, err := workspace.Resolve(ctx, repository.LocalPath)
		if err != nil {
			return api.Project{}, fmt.Errorf("%w: project %q: %w", erp.RepositoryPathInvalid, input.Name, err)
		}
		// Store the path that was checked, so "~/src/api" or a symlinked
		// spelling is kept as the absolute repository root the runtime uses.
		input.Repositories[i].LocalPath = resolved
	}
	input.Repositories = dedupe(input.Repositories)

	id, err := s.store.SaveProject(ctx, input)
	if errors.Is(err, store.ErrStale) {
		return api.Project{}, erp.Conflict
	}
	var inUse store.RepositoryInUseError
	if errors.As(err, &inUse) {
		return api.Project{}, fmt.Errorf("%w: issues %s", erp.RepositoryInUse, strings.Join(inUse.Issues, ", "))
	}
	if err != nil {
		logger.Error(err, "Store.SaveProject")
		return api.Project{}, erp.IssueExecutionFailed
	}
	saved, err := s.store.Project(ctx, id)
	if err != nil {
		logger.Error(err, "Store.Project")
		return api.Project{}, erp.IssueExecutionFailed
	}
	return saved, nil
}

func validate(input api.Project) error {
	if strings.TrimSpace(input.Name) == "" || !projectKey.MatchString(strings.TrimSpace(input.Key)) {
		return erp.IssueInvalid
	}
	if len(input.Repositories) > api.MaxRepositories {
		return erp.IssueInvalid
	}
	for _, repository := range input.Repositories {
		if strings.TrimSpace(repository.LocalPath) == "" {
			return erp.IssueInvalid
		}
	}
	return nil
}

func normalize(input api.Project) api.Project {
	input.Key = strings.TrimSpace(input.Key)
	input.Name = strings.TrimSpace(input.Name)
	if input.DeliveryPolicy == "" {
		input.DeliveryPolicy = models.DeliveryPolicyKeepIsolated
	}
	for i := range input.Repositories {
		input.Repositories[i].LocalPath = filepath.Clean(strings.TrimSpace(input.Repositories[i].LocalPath))
	}
	input.Repositories = dedupe(input.Repositories)
	return input
}

func dedupe(input []models.Repository) []models.Repository {
	seen := make(map[string]bool, len(input))
	repositories := make([]models.Repository, 0, len(input))
	for _, repository := range input {
		if seen[repository.LocalPath] {
			continue
		}
		seen[repository.LocalPath] = true
		repositories = append(repositories, repository)
	}
	return repositories
}
