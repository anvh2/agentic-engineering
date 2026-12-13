package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"

	projectapi "github.com/anvh2/agentic-engineering/app/internal/service/project/api"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"
	projectmodel "github.com/anvh2/agentic-engineering/app/internal/service/project/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// SaveWorkingProjects stores the submitted projects, their repositories and
// links, and their configuration, in one transaction.
func (s *Store) SaveWorkingProjects(ctx context.Context, projects []projectapi.Project) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		for _, project := range projects {
			if err := saveWorkingProject(ctx, tx, project); err != nil {
				return err
			}
		}
		return nil
	})
}

var (
	// replaceProject keeps the creation time of an existing project.
	replaceProject = clause.OnConflict{
		Columns:   []clause.Column{{Name: "uid"}},
		DoUpdates: clause.AssignmentColumns([]string{"name", "description"}),
	}
	// keepRepository leaves a registered checkout as it is.
	keepRepository = clause.OnConflict{
		Columns:   []clause.Column{{Name: "canonical_id"}},
		DoNothing: true,
	}
)

func saveWorkingProject(ctx context.Context, tx *sql.Tx, project projectapi.Project) error {
	db := bind(tx)
	record := projectmodel.Project{
		UID:         project.ID,
		Name:        project.Name,
		Description: project.Description,
		CreatedAt:   utcNow(),
	}
	// The other columns take the table's defaults until the update below.
	if err := record.Create(db.WithContext(ctx).Clauses(replaceProject).Select("uid", "name", "description", "created_at")); err != nil {
		return err
	}
	var stored projectmodel.Project
	if err := projectmodel.NewProjectQuerySet(ctx, db).UIDEq(project.ID).One(&stored); err != nil {
		return err
	}
	var primary *int64
	linked := make([]int64, 0, len(project.Repositories))
	repositoryIDs := make(map[string]string, len(project.Repositories))
	for _, repo := range project.Repositories {
		// Register the checkout once and use the existing key when another project links it.
		checkout := projectmodel.Repository{
			UID:         repo.ID,
			CanonicalID: repo.Path,
			Name:        repo.Name,
			LocalPath:   repo.Path,
			CreatedAt:   utcNow(),
		}
		if err := checkout.Create(db.WithContext(ctx).Clauses(keepRepository)); err != nil {
			return err
		}
		var registered projectmodel.Repository
		if err := projectmodel.NewRepositoryQuerySet(ctx, db).CanonicalIDEq(repo.Path).One(&registered); err != nil {
			return err
		}
		link := projectmodel.RepositoryLink{ProjectID: stored.ID, RepositoryID: registered.ID, CreatedAt: utcNow()}
		if err := link.Create(db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true})); err != nil {
			return err
		}
		repositoryIDs[repo.ID] = registered.UID
		linked = append(linked, registered.ID)
		if repo.ID == project.DefaultRepository {
			primary = &registered.ID
		}
	}
	if project.DefaultRepository != "" && primary == nil {
		return store.ErrStale
	}
	// Remove only links omitted by the submitted project configuration.
	// Keep unchanged relationships and their original creation timestamps.
	if err := pruneProjectRepositoryLinks(ctx, db, stored.ID, linked); err != nil {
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
	return projectmodel.NewProjectQuerySet(ctx, db).IDEq(stored.ID).GetUpdater().
		SetDefaultRepositoryID(primary).SetKnowledge(knowledge).SetIssuePrefix(project.IssuePrefix).
		SetProfile(profile).SetSources(sources).SetTools(tools).SetEnvironments(environments).
		SetDeliveryPolicy(string(policy)).Update()
}

// pruneProjectRepositoryLinks preserves unchanged links and their original
// creation timestamps while removing only entries no longer configured.
func pruneProjectRepositoryLinks(ctx context.Context, db *gorm.DB, projectID int64, keep []int64) error {
	links := projectmodel.NewRepositoryLinkQuerySet(ctx, db).ProjectIDEq(projectID)
	if len(keep) > 0 {
		links = links.RepositoryIDNotIn(keep...)
	}
	return links.Delete()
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

func (s *Store) WorkingProjects(ctx context.Context) ([]projectapi.Project, error) {
	return s.readWorkingProjects(ctx, "")
}

func (s *Store) WorkingProject(ctx context.Context, id string) (projectapi.Project, error) {
	projects, err := s.readWorkingProjects(ctx, id)
	if err != nil {
		return projectapi.Project{}, err
	}
	if len(projects) != 1 {
		return projectapi.Project{}, store.ErrMissing
	}
	return projects[0], nil
}

func (s *Store) readWorkingProjects(ctx context.Context, id string) ([]projectapi.Project, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT p.uid,p.name,p.description,
		coalesce((SELECT d.uid FROM repositories d WHERE d.id=p.default_repository_id),''),p.knowledge,
		p.issue_prefix,p.profile,p.sources,p.tools,p.environments,p.delivery_policy,
		(SELECT json_group_array(json_object('id',uid,'name',name,'path',local_path))
		 FROM (SELECT r.id,r.uid,r.name,r.local_path FROM project_repositories l
		 JOIN repositories r ON r.id=l.repository_id WHERE l.project_id=p.id ORDER BY r.id))
		FROM projects p WHERE ?='' OR p.uid=? ORDER BY p.id`, id, id)
	if err != nil {
		return nil, err
	}
	projects := []projectapi.Project{}
	for rows.Next() {
		var (
			project                                                        projectapi.Project
			knowledge, profile, sources, tools, environments, repositories string
		)
		if err := rows.Scan(&project.ID, &project.Name, &project.Description, &project.DefaultRepository, &knowledge,
			&project.IssuePrefix, &profile, &sources, &tools, &environments, &project.DeliveryPolicy, &repositories); err != nil {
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
		} {
			if err := json.Unmarshal([]byte(field.data), field.dest); err != nil {
				return nil, finishRows(rows, "decode project "+field.name, err)
			}
		}
		projects = append(projects, project)
	}
	return projects, finishRows(rows, "close project rows", rows.Err())
}
