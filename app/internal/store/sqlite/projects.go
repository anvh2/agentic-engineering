package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"gorm.io/gorm"

	api "github.com/anvh2/agentic-engineering/app/api/project"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

func (s *Store) Project(ctx context.Context, id int64) (api.Project, error) {
	var project models.Project
	err := models.NewProjectQuerySet(ctx, bind(s.db)).IDEq(id).One(&project)
	if err != nil {
		return api.Project{}, missing(err)
	}
	projects, err := composeProjects(ctx, bind(s.db), []models.Project{project})
	if err != nil {
		return api.Project{}, err
	}
	return projects[0], nil
}

func (s *Store) Projects(ctx context.Context) ([]api.Project, error) {
	var projects []models.Project
	err := models.NewProjectQuerySet(ctx, bind(s.db)).OrderAscByID().All(&projects)
	if err != nil {
		return nil, err
	}
	return composeProjects(ctx, bind(s.db), projects)
}

func (s *Store) SaveProject(ctx context.Context, input api.Project) (int64, error) {
	var id int64
	err := withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		now := time.Now().UTC()
		project := input.Project
		project.UpdatedAt = now
		if project.ID == 0 {
			project.CreatedAt = now
			if err := project.Create(db); err != nil {
				return err
			}
			id = project.ID
			return linkRepositories(ctx, db, id, input.Repositories, now)
		}
		var stored models.Project
		if err := models.NewProjectQuerySet(ctx, db).IDEq(project.ID).One(&stored); err != nil {
			return missing(err)
		}
		columns := []string{"name", "description", "key", "delivery_policy", "metadata", "updated_at"}
		if err := db.WithContext(ctx).Model(&project).Select(columns).Updates(&project).Error; err != nil {
			return err
		}
		id = project.ID
		return linkRepositories(ctx, db, id, input.Repositories, now)
	})
	return id, err
}

func linkRepositories(ctx context.Context, db *gorm.DB, projectID int64, repositories []models.Repository, now time.Time) error {
	keep := make([]int64, 0, len(repositories))
	for _, wanted := range repositories {
		var registered models.Repository
		err := models.NewRepositoryQuerySet(ctx, db).LocalPathEq(wanted.LocalPath).One(&registered)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			registered = models.Repository{Name: wanted.Name, LocalPath: wanted.LocalPath, CreatedAt: now, UpdatedAt: now}
			err = registered.Create(db)
		}
		if err != nil {
			return err
		}
		keep = append(keep, registered.ID)
		linked, err := models.NewProjectRepositoryQuerySet(ctx, db).ProjectIDEq(projectID).RepositoryIDEq(registered.ID).Count()
		if err != nil {
			return err
		}
		if linked > 0 {
			continue
		}
		link := models.ProjectRepository{ProjectID: projectID, RepositoryID: registered.ID, CreatedAt: now}
		if err := link.Create(db); err != nil {
			return err
		}
	}
	stale := models.NewProjectRepositoryQuerySet(ctx, db).ProjectIDEq(projectID)
	if len(keep) > 0 {
		stale = stale.RepositoryIDNotIn(keep...)
	}
	return stale.Delete()
}

func composeProjects(ctx context.Context, db *gorm.DB, projects []models.Project) ([]api.Project, error) {
	var (
		links        []models.ProjectRepository
		repositories []models.Repository
	)
	if err := models.NewProjectRepositoryQuerySet(ctx, db).OrderAscByID().All(&links); err != nil {
		return nil, err
	}
	if err := models.NewRepositoryQuerySet(ctx, db).OrderAscByID().All(&repositories); err != nil {
		return nil, err
	}
	byID := make(map[int64]models.Repository, len(repositories))
	for _, repository := range repositories {
		byID[repository.ID] = repository
	}
	linked := make(map[int64][]models.Repository, len(projects))
	for _, link := range links {
		linked[link.ProjectID] = append(linked[link.ProjectID], byID[link.RepositoryID])
	}
	out := make([]api.Project, 0, len(projects))
	for _, project := range projects {
		repositories := linked[project.ID]
		if repositories == nil {
			repositories = []models.Repository{}
		}
		out = append(out, api.Project{Project: project, Repositories: repositories})
	}
	return out, nil
}
