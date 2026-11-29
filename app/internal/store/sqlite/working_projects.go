package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/anvh2/agentic-engineering/app/internal/models/working"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func (s *Coordination) SaveWorkingProjects(ctx context.Context, projects []working.Project, importing bool) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		if importing {
			result, err := tx.ExecContext(ctx, `INSERT INTO desktop_imports(source, imported_at)
				VALUES ('WORKING_PROJECTS', ?) ON CONFLICT(source) DO NOTHING`, utcNow())
			if err != nil {
				return err
			}
			affected, err := result.RowsAffected()
			if err != nil || affected == 0 {
				return err
			}
		}
		for _, project := range projects {
			if err := saveWorkingProject(ctx, tx, project, importing); err != nil {
				return err
			}
		}
		return nil
	})
}

func saveWorkingProject(ctx context.Context, tx *sql.Tx, project working.Project, importing bool) error {
	if importing {
		var exists bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM working_projects WHERE project_id = ?)", project.ID).Scan(&exists); err != nil || exists {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO projects(id,name,description,created_at) VALUES (?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET name = excluded.name, description = excluded.description`,
		project.ID, project.Name, project.Description, utcNow()); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM project_repositories WHERE project_id = ?", project.ID); err != nil {
		return err
	}
	var primary string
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
		if repo.ID == project.DefaultRepository {
			primary = id
		}
	}
	if project.DefaultRepository != "" && primary == "" {
		return store.ErrStale
	}
	knowledge, err := json.Marshal(project.Knowledge)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO working_projects(project_id,default_repository_id,knowledge)
		VALUES (?,nullif(?,''),?) ON CONFLICT(project_id) DO UPDATE SET
		default_repository_id = excluded.default_repository_id, knowledge = excluded.knowledge`, project.ID, primary, string(knowledge))
	return err
}

func (s *Coordination) WorkingProjects(ctx context.Context) ([]working.Project, error) {
	return s.readWorkingProjects(ctx, "")
}

func (s *Coordination) WorkingProject(ctx context.Context, id string) (working.Project, error) {
	projects, err := s.readWorkingProjects(ctx, id)
	if err != nil {
		return working.Project{}, err
	}
	if len(projects) != 1 {
		return working.Project{}, store.ErrMissing
	}
	return projects[0], nil
}

func (s *Coordination) readWorkingProjects(ctx context.Context, id string) ([]working.Project, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT p.id,p.name,p.description,coalesce(w.default_repository_id,''),w.knowledge,
		(SELECT json_group_array(json_object('id',id,'name',name,'path',local_path))
		 FROM (SELECT r.id,r.name,r.local_path FROM project_repositories l
		 JOIN repositories r ON r.id=l.repository_id WHERE l.project_id=p.id ORDER BY r.id))
		FROM working_projects w JOIN projects p ON p.id=w.project_id WHERE ?='' OR p.id=? ORDER BY p.id`, id, id)
	if err != nil {
		return nil, err
	}
	projects := []working.Project{}
	for rows.Next() {
		var (
			project                 working.Project
			knowledge, repositories string
		)
		if err := rows.Scan(&project.ID, &project.Name, &project.Description, &project.DefaultRepository, &knowledge, &repositories); err != nil {
			return nil, finishRows(rows, "read projects", err)
		}
		if err := json.Unmarshal([]byte(knowledge), &project.Knowledge); err != nil {
			return nil, finishRows(rows, "decode project knowledge", err)
		}
		if err := json.Unmarshal([]byte(repositories), &project.Repositories); err != nil {
			return nil, finishRows(rows, "decode repository links", err)
		}
		projects = append(projects, project)
	}
	return projects, finishRows(rows, "close project rows", rows.Err())
}
