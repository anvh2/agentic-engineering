package memory

import (
	"context"
	"maps"
	"slices"
	"sort"

	"github.com/anvh2/agentic-engineering/app/internal/models/working"
	"github.com/anvh2/agentic-engineering/app/internal/service/issues"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// Board shares the issue lock and relationship registry with project operations.
type Board struct {
	*Issues
	profiles map[string]working.Project
	catalog map[string]working.Repository
	paths map[string]string
	importedProjects bool
	recoveredProjects bool
}

var _ issues.BoardStore = (*Board)(nil)

func NewBoard() *Board {
	return &Board{
		Issues: NewIssues(nil, nil),
		profiles: make(map[string]working.Project),
		catalog: make(map[string]working.Repository),
		paths: make(map[string]string),
	}
}

func copyProject(p working.Project) working.Project {
	p.Knowledge = maps.Clone(p.Knowledge)
	p.Tools = maps.Clone(p.Tools)
	p.Sources = maps.Clone(p.Sources)
	for root, ids := range p.Sources {
		p.Sources[root] = slices.Clone(ids)
	}
	p.Repositories = append([]working.Repository{}, p.Repositories...)
	p.Environments = append([]working.ProjectEnvironment{}, p.Environments...)
	if p.Knowledge == nil {
		p.Knowledge = make(map[string]string)
	}
	if p.Tools == nil {
		p.Tools = make(map[string]working.ProjectTool)
	}
	if p.Sources == nil {
		p.Sources = make(map[string][]string)
	}
	return p
}

func (s *Board) WorkingProject(ctx context.Context, id string) (working.Project, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return working.Project{}, err
	}
	p, ok := s.profiles[id]
	if !ok {
		return working.Project{}, store.ErrMissing
	}
	return copyProject(p), nil
}

func (s *Board) WorkingProjects(ctx context.Context) ([]working.Project, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	result := make([]working.Project, 0, len(s.profiles))
	for _, p := range s.profiles {
		result = append(result, copyProject(p))
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result, nil
}

func (s *Board) SaveWorkingProjects(ctx context.Context, projects []working.Project, importing bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(projects) == 0 {
		return nil
	}
	// Stage the complete batch before publishing any relationship changes.
	profiles := maps.Clone(s.profiles)
	catalog := maps.Clone(s.catalog)
	paths := maps.Clone(s.paths)
	recovering := importing && s.importedProjects
	if recovering && s.recoveredProjects {
		return nil
	}
	for _, input := range projects {
		p := copyProject(input)
		current, exists := profiles[p.ID]
		if recovering {
			if exists {
				profiles[p.ID] = recoverProject(current, p)
			}
			continue
		}
		if importing && exists {
			continue
		}
		aliases := make(map[string]string)
		linked := make(map[string]working.Repository)
		for _, repo := range p.Repositories {
			id, found := paths[repo.Path]
			if !found {
				if _, conflict := catalog[repo.ID]; conflict {
					return store.ErrStale
				}
				id = repo.ID
				catalog[id] = repo
				paths[repo.Path] = id
			}
			aliases[repo.ID] = id
			linked[id] = catalog[id]
		}
		if p.DefaultRepository != "" {
			id, ok := aliases[p.DefaultRepository]
			if !ok {
				return store.ErrStale
			}
			p.DefaultRepository = id
		}
		p.Repositories = p.Repositories[:0]
		for _, repo := range linked {
			p.Repositories = append(p.Repositories, repo)
		}
		sort.Slice(p.Repositories, func(i, j int) bool { return p.Repositories[i].ID < p.Repositories[j].ID })
		for root, ids := range p.Sources {
			canonical := make([]string, 0, len(ids))
			for _, id := range ids {
				if alias, ok := aliases[id]; ok {
					id = alias
				}
				if !slices.Contains(canonical, id) {
					canonical = append(canonical, id)
				}
			}
			p.Sources[root] = canonical
		}
		profiles[p.ID] = p
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.profiles, s.catalog, s.paths = profiles, catalog, paths
	s.projects = make(map[string]map[string]bool, len(profiles))
	s.repositories = make(map[string]bool, len(catalog))
	for id := range catalog {
		s.repositories[id] = true
	}
	for id, p := range profiles {
		links := make(map[string]bool, len(p.Repositories))
		for _, repo := range p.Repositories {
			links[repo.ID] = true
		}
		s.projects[id] = links
	}
	if importing {
		s.importedProjects = true
		s.recoveredProjects = recovering
	}
	return nil
}

// recoverProject mirrors the one-time migration-012 configuration recovery.
func recoverProject(current, legacy working.Project) working.Project {
	current = copyProject(current)
	if current.IssuePrefix == "" {
		current.IssuePrefix = legacy.IssuePrefix
	}
	if current.Profile == (working.ProjectProfile{}) {
		current.Profile = legacy.Profile
	}
	if len(current.Tools) == 0 {
		current.Tools = maps.Clone(legacy.Tools)
	}
	if len(current.Environments) == 0 {
		current.Environments = slices.Clone(legacy.Environments)
	}
	if len(current.Sources) == 0 {
		for root, ids := range legacy.Sources {
			for _, old := range legacy.Repositories {
				if !slices.Contains(ids, old.ID) {
					continue
				}
				for _, repo := range current.Repositories {
					if repo.Path == old.Path {
						current.Sources[root] = append(current.Sources[root], repo.ID)
					}
				}
			}
		}
	}
	return current
}
