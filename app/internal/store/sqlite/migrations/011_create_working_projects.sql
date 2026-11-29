-- Desktop settings for a project and its primary repository.
-- Example {"project_id":"project-1","default_repository_id":"repo-1","knowledge":{"overview":"Go service"}}.
CREATE TABLE working_projects (
  project_id TEXT PRIMARY KEY, -- Existing project key; example 'project-1'.
  default_repository_id TEXT, -- Primary checkout key; NULL until selected, otherwise example 'repo-1'.
  knowledge TEXT NOT NULL DEFAULT '{}', -- Project-scoped documents; example {"overview":"Go service"}, keyed by document title.
  CONSTRAINT fk_working_projects_project_id FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE RESTRICT,
  CONSTRAINT fk_working_projects_default_repository_id FOREIGN KEY(default_repository_id) REFERENCES repositories(id) ON DELETE RESTRICT,
  CONSTRAINT chk_working_projects_knowledge CHECK(json_valid(knowledge))
);
