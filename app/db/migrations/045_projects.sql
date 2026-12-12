-- Project module: working_projects is 1:1 with projects (same primary key), so
-- its configuration columns move onto projects. projects is extended in place,
-- not rebuilt: issues and conversations reference it.
ALTER TABLE projects ADD COLUMN default_repository_id TEXT REFERENCES repositories(id) ON DELETE RESTRICT;
ALTER TABLE projects ADD COLUMN knowledge TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(knowledge));
ALTER TABLE projects ADD COLUMN issue_prefix TEXT NOT NULL DEFAULT '';
ALTER TABLE projects ADD COLUMN profile TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(profile));
ALTER TABLE projects ADD COLUMN sources TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(sources));
ALTER TABLE projects ADD COLUMN tools TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(tools));
ALTER TABLE projects ADD COLUMN environments TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(environments));
ALTER TABLE projects ADD COLUMN delivery_policy TEXT NOT NULL DEFAULT 'KEEP_ISOLATED'
  CHECK (delivery_policy IN ('KEEP_ISOLATED', 'EXPORT_PATCHES', 'LOCAL_COMMITS', 'PULL_REQUESTS'));
ALTER TABLE projects ADD COLUMN delivery_dependencies TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(delivery_dependencies));

UPDATE projects SET
  default_repository_id = (SELECT w.default_repository_id FROM working_projects w WHERE w.project_id = projects.id),
  knowledge = coalesce((SELECT w.knowledge FROM working_projects w WHERE w.project_id = projects.id), '{}'),
  issue_prefix = coalesce((SELECT w.issue_prefix FROM working_projects w WHERE w.project_id = projects.id), ''),
  profile = coalesce((SELECT w.profile FROM working_projects w WHERE w.project_id = projects.id), '{}'),
  sources = coalesce((SELECT w.sources FROM working_projects w WHERE w.project_id = projects.id), '{}'),
  tools = coalesce((SELECT w.tools FROM working_projects w WHERE w.project_id = projects.id), '{}'),
  environments = coalesce((SELECT w.environments FROM working_projects w WHERE w.project_id = projects.id), '[]'),
  delivery_policy = coalesce((SELECT w.delivery_policy FROM working_projects w WHERE w.project_id = projects.id), 'KEEP_ISOLATED'),
  delivery_dependencies = coalesce((SELECT w.delivery_dependencies FROM working_projects w WHERE w.project_id = projects.id), '[]');

DROP TABLE working_projects;
