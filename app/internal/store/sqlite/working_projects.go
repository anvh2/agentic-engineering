package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"
	projectmodel "github.com/anvh2/agentic-engineering/app/internal/service/project/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// SaveWorkingProjects stores the submitted projects, their repositories and
// links, and their configuration, in one transaction.
func (s *Coordination) SaveWorkingProjects(ctx context.Context, projects []projectmodel.Project) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		for _, project := range projects {
			if err := saveWorkingProject(ctx, tx, project); err != nil {
				return err
			}
		}
		return nil
	})
}

func saveWorkingProject(ctx context.Context, tx *sql.Tx, project projectmodel.Project) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO projects(id,name,description,created_at) VALUES (?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET name = excluded.name, description = excluded.description`,
		project.ID, project.Name, project.Description, utcNow()); err != nil {
		return err
	}
	var primary string
	repositoryIDs := make(map[string]string, len(project.Repositories))
	for _, repo := range project.Repositories {
		// Register the checkout once and use the existing key when another project links it.
		if _, err := tx.ExecContext(ctx, `INSERT INTO repositories(id,canonical_id,name,local_path,created_at)
			VALUES (?,?,?,?,?) ON CONFLICT(canonical_id) DO NOTHING`,
			repo.ID, repo.Path, repo.Name, repo.Path, utcNow()); err != nil {
			return err
		}
		var id string
		if err := tx.QueryRowContext(ctx, "SELECT id FROM repositories WHERE canonical_id = ?", repo.Path).Scan(&id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO project_repositories(project_id,repository_id,created_at)
			VALUES (?,?,?) ON CONFLICT(project_id,repository_id) DO NOTHING`, project.ID, id, utcNow()); err != nil {
			return err
		}
		repositoryIDs[repo.ID] = id
		if repo.ID == project.DefaultRepository {
			primary = id
		}
	}
	if project.DefaultRepository != "" && primary == "" {
		return store.ErrStale
	}
	// Remove only links omitted by the submitted project configuration.
	// Keep unchanged relationships and their original creation timestamps.
	if err := pruneProjectRepositoryLinks(ctx, tx, project.ID, repositoryIDs); err != nil {
		return err
	}
	knowledge, err := marshalProjectField(project.Knowledge, map[string]string{})
	if err != nil {
		return err
	}
	profile, err := marshalProjectField(project.Profile, projectmodel.ProjectProfile{})
	if err != nil {
		return err
	}
	canonicalSources := make(map[string][]string, len(project.Sources))
	for root, ids := range project.Sources {
		canonicalSources[root] = []string{}
		seen := make(map[string]bool, len(ids))
		for _, id := range ids {
			if canonical, ok := repositoryIDs[id]; ok {
				id = canonical
			}
			if !seen[id] {
				canonicalSources[root] = append(canonicalSources[root], id)
				seen[id] = true
			}
		}
	}
	sources, err := marshalProjectField(canonicalSources, map[string][]string{})
	if err != nil {
		return err
	}
	tools, err := marshalProjectField(project.Tools, map[string]projectmodel.ProjectTool{})
	if err != nil {
		return err
	}
	environments, err := marshalProjectField(project.Environments, []projectmodel.ProjectEnvironment{})
	if err != nil {
		return err
	}
	policy := project.DeliveryPolicy
	if policy == "" {
		policy = delivery.KeepIsolated
	}
	dependencies, err := marshalProjectField(canonicalDependencies(project.DeliveryDependencies, repositoryIDs), []delivery.Dependency{})
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE projects SET default_repository_id = nullif(?,''), knowledge = ?,
		issue_prefix = ?, profile = ?, sources = ?, tools = ?, environments = ?,
		delivery_policy = ?, delivery_dependencies = ? WHERE id = ?`, primary, knowledge,
		project.IssuePrefix, profile, sources, tools, environments, policy, dependencies, project.ID)
	return err
}

// canonicalDependencies maps the submitted repository keys to the stored ones,
// as the sources of the same project are, so a repository linked by another
// project keeps one key.
func canonicalDependencies(dependencies []delivery.Dependency, repositoryIDs map[string]string) []delivery.Dependency {
	result := make([]delivery.Dependency, 0, len(dependencies))
	for _, dependency := range dependencies {
		if canonical, ok := repositoryIDs[dependency.Upstream]; ok {
			dependency.Upstream = canonical
		}
		if canonical, ok := repositoryIDs[dependency.Downstream]; ok {
			dependency.Downstream = canonical
		}
		result = append(result, dependency)
	}
	return result
}

// pruneProjectRepositoryLinks preserves unchanged links and their original
// creation timestamps while removing only entries no longer configured.
func pruneProjectRepositoryLinks(ctx context.Context, tx *sql.Tx, projectID string, ids map[string]string) error {
	if len(ids) == 0 {
		_, err := tx.ExecContext(ctx, "DELETE FROM project_repositories WHERE project_id = ?", projectID)
		return err
	}
	arguments := make([]any, 0, len(ids)+1)
	arguments = append(arguments, projectID)
	for _, id := range ids {
		arguments = append(arguments, id)
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	query := "DELETE FROM project_repositories WHERE project_id = ? AND repository_id NOT IN (" + placeholders + ")"
	_, err := tx.ExecContext(ctx, query, arguments...)
	return err
}

func marshalProjectField[T any](value, fallback T) (string, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	if string(data) == "null" {
		data, err = json.Marshal(fallback)
	}
	return string(data), err
}

func (s *Coordination) WorkingProjects(ctx context.Context) ([]projectmodel.Project, error) {
	return s.readWorkingProjects(ctx, "")
}

func (s *Coordination) WorkingProject(ctx context.Context, id string) (projectmodel.Project, error) {
	projects, err := s.readWorkingProjects(ctx, id)
	if err != nil {
		return projectmodel.Project{}, err
	}
	if len(projects) != 1 {
		return projectmodel.Project{}, store.ErrMissing
	}
	return projects[0], nil
}

func (s *Coordination) readWorkingProjects(ctx context.Context, id string) ([]projectmodel.Project, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT p.id,p.name,p.description,coalesce(p.default_repository_id,''),p.knowledge,
		p.issue_prefix,p.profile,p.sources,p.tools,p.environments,p.delivery_policy,p.delivery_dependencies,
		(SELECT json_group_array(json_object('id',id,'name',name,'path',local_path))
		 FROM (SELECT r.id,r.name,r.local_path FROM project_repositories l
		 JOIN repositories r ON r.id=l.repository_id WHERE l.project_id=p.id ORDER BY r.id))
		FROM projects p WHERE ?='' OR p.id=? ORDER BY p.id`, id, id)
	if err != nil {
		return nil, err
	}
	projects := []projectmodel.Project{}
	for rows.Next() {
		var (
			project                                                                      projectmodel.Project
			knowledge, profile, sources, tools, environments, dependencies, repositories string
		)
		if err := rows.Scan(&project.ID, &project.Name, &project.Description, &project.DefaultRepository, &knowledge,
			&project.IssuePrefix, &profile, &sources, &tools, &environments, &project.DeliveryPolicy, &dependencies, &repositories); err != nil {
			return nil, finishRows(rows, "read projects", err)
		}
		if err := json.Unmarshal([]byte(knowledge), &project.Knowledge); err != nil {
			return nil, finishRows(rows, "decode project knowledge", err)
		}
		if err := json.Unmarshal([]byte(repositories), &project.Repositories); err != nil {
			return nil, finishRows(rows, "decode repository links", err)
		}
		for _, field := range []struct {
			name string
			data string
			dest any
		}{
			{name: "profile", data: profile, dest: &project.Profile},
			{name: "sources", data: sources, dest: &project.Sources},
			{name: "tools", data: tools, dest: &project.Tools},
			{name: "environments", data: environments, dest: &project.Environments},
			{name: "delivery dependencies", data: dependencies, dest: &project.DeliveryDependencies},
		} {
			if err := json.Unmarshal([]byte(field.data), field.dest); err != nil {
				return nil, finishRows(rows, "decode project "+field.name, err)
			}
		}
		projects = append(projects, project)
	}
	return projects, finishRows(rows, "close project rows", rows.Err())
}
