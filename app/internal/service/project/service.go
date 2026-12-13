// Package project owns the Director's projects and the repositories linked to
// them.
package project

import (
	"context"
	"fmt"
	"strings"

	projectapi "github.com/anvh2/agentic-engineering/app/internal/service/project/api"

	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// Store is the part of the persistent store the project module uses.
type Store interface {
	WorkingProjects(context.Context) ([]projectapi.Project, error)
	SaveWorkingProjects(context.Context, []projectapi.Project) error
}

// Service reads and saves projects.
type Service struct {
	store Store
	log   logr.Logger
}

// New returns a project service over store.
func New(storage Store, log logr.Logger) *Service {
	return &Service{store: storage, log: log}
}

func (s *Service) translate(operation string, err error) error {
	return store.TranslateAs(s.log.WithName("project"), operation, err, erp.IssueExecutionFailed)
}

// List returns every project with its repositories.
func (s *Service) List(ctx context.Context) ([]projectapi.Project, error) {
	projects, err := s.store.WorkingProjects(ctx)
	return projects, s.translate("list projects", err)
}

// Save validates and stores projects, then returns every project. A project
// replaces the stored one with the same ID.
func (s *Service) Save(ctx context.Context, projects []projectapi.Project) ([]projectapi.Project, error) {
	for _, p := range projects {
		if p.ID == "" || strings.TrimSpace(p.Name) == "" || len(p.Repositories) > projectapi.MaxRepositories {
			return nil, erp.IssueInvalid
		}
		for _, r := range p.Repositories {
			if r.ID == "" || strings.TrimSpace(r.Path) == "" {
				return nil, erp.IssueInvalid
			}
		}
	}
	if err := s.checkNewRepositories(ctx, projects); err != nil {
		return nil, err
	}
	if len(projects) > 0 {
		if err := s.store.SaveWorkingProjects(ctx, projects); err != nil {
			return nil, s.translate("save projects", err)
		}
	}
	return s.List(ctx)
}

// checkNewRepositories applies the repository rule to the links a save adds.
// Links already stored are left alone: a checkout that has since moved must not
// block saving the Director's projects.
func (s *Service) checkNewRepositories(ctx context.Context, projects []projectapi.Project) error {
	if len(projects) == 0 {
		return nil
	}
	stored, err := s.store.WorkingProjects(ctx)
	if err != nil {
		return s.translate("list projects", err)
	}
	linked := map[[2]string]bool{}
	for _, p := range stored {
		for _, r := range p.Repositories {
			linked[[2]string{p.ID, r.Path}] = true
		}
	}
	for _, p := range projects {
		for _, r := range p.Repositories {
			if linked[[2]string{p.ID, r.Path}] {
				continue
			}
			if _, err := workspace.Resolve(ctx, r.Path); err != nil {
				return fmt.Errorf("%w: project %q: %w", erp.RepositoryPathInvalid, p.Name, err)
			}
		}
	}
	return nil
}
