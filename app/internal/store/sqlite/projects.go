package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"gorm.io/gorm"

	api "github.com/anvh2/agentic-engineering/app/api/project"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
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
	var unlinked []models.ProjectRepository
	if err := stale.All(&unlinked); err != nil {
		return err
	}
	if len(unlinked) == 0 {
		return nil
	}
	if err := refuseUnlinkingWork(ctx, db, projectID, unlinked); err != nil {
		return err
	}
	return stale.Delete()
}

// refuseUnlinkingWork keeps a repository linked while an unfinished execution
// of the project works in it. Unlinking it then would leave that execution's
// worktrees and partial work in a repository the project no longer names, so
// retry, resume and review could not reach them. An execution that is still
// preparing has not recorded its repositories yet and uses every linked one.
func refuseUnlinkingWork(ctx context.Context, db *gorm.DB, projectID int64, unlinked []models.ProjectRepository) error {
	removed := make(map[int64]bool, len(unlinked))
	for _, link := range unlinked {
		removed[link.RepositoryID] = true
	}
	var rows []struct {
		Key      string
		Phase    models.ExecutionPhase
		Metadata models.ExecutionMetadata `gorm:"serializer:json"`
	}
	err := db.WithContext(ctx).Table("executions").
		Select("issues.key AS key, executions.phase AS phase, executions.metadata AS metadata").
		Joins("JOIN issues ON issues.id = executions.issue_id").
		Where("issues.project_id = ? AND executions.phase NOT IN "+terminalPhases, projectID).
		Order("issues.id").
		Scan(&rows).Error
	if err != nil {
		return err
	}
	var issues []string
	for _, row := range rows {
		uses := len(row.Metadata.Repositories) == 0
		for _, repository := range row.Metadata.Repositories {
			uses = uses || removed[repository.RepositoryID]
		}
		if uses {
			issues = append(issues, row.Key)
		}
	}
	// An accepted change whose delivery has not completed still needs the
	// repository: a retry of the delivery checks that it is linked.
	repositoryIDs := make([]int64, 0, len(removed))
	for id := range removed {
		repositoryIDs = append(repositoryIDs, id)
	}
	var delivering []string
	err = db.WithContext(ctx).Table("delivery_repositories").
		Distinct("issues.key").
		Joins("JOIN deliveries ON deliveries.id = delivery_repositories.delivery_id").
		Joins("JOIN execution_attempts ON execution_attempts.id = deliveries.attempt_id").
		Joins("JOIN executions ON executions.id = execution_attempts.execution_id").
		Joins("JOIN issues ON issues.id = executions.issue_id").
		Where("issues.project_id = ? AND delivery_repositories.repository_id IN ? AND deliveries.status <> ?",
			projectID, repositoryIDs, models.DeliveryStatusCompleted).
		Order("issues.key").
		Pluck("issues.key", &delivering).Error
	if err != nil {
		return err
	}
	for _, key := range delivering {
		if !slices.Contains(issues, key) {
			issues = append(issues, key)
		}
	}
	if len(issues) > 0 {
		return store.RepositoryInUseError{Issues: issues}
	}
	return nil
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
