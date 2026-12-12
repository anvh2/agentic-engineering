-- Project module: working_projects is 1:1 with projects (same primary key), so
-- its configuration columns move onto projects. projects is extended in place,
-- not rebuilt: issues and conversations reference it.
-- Repository the project opens in; NULL when none is chosen; example 'repo-1'.
ALTER TABLE projects ADD COLUMN default_repository_id TEXT REFERENCES repositories(id) ON DELETE RESTRICT;
-- Selected knowledge pack per scope; keys and values are free text; example {"pack":"engineering"}.
ALTER TABLE projects ADD COLUMN knowledge TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(knowledge));
-- Prefix of the project's issue keys; empty until set; example 'AEP'.
ALTER TABLE projects ADD COLUMN issue_prefix TEXT NOT NULL DEFAULT '';
-- Project description given to agents; keys application, architecture, languages, frameworks, storage,
-- capabilities, exclude and instructions; example {"languages":"Go","storage":"SQLite"}.
ALTER TABLE projects ADD COLUMN profile TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(profile));
-- Reference links by category; example {"docs":["https://example.com/spec"]}.
ALTER TABLE projects ADD COLUMN sources TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(sources));
-- Per tool name: whether agents may use it and how; example {"github":{"enabled":true,"notes":"PRs only"}}.
ALTER TABLE projects ADD COLUMN tools TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(tools));
-- Deployment environments as name, access, target and tools;
-- example [{"name":"staging","access":"read","target":"https://staging.example.com","tools":"logs"}].
ALTER TABLE projects ADD COLUMN environments TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(environments));
-- Policy the acceptance dialog preselects; it authorizes nothing by itself; example 'PULL_REQUESTS'.
ALTER TABLE projects ADD COLUMN delivery_policy TEXT NOT NULL DEFAULT 'KEEP_ISOLATED'
  CHECK (delivery_policy IN ('KEEP_ISOLATED', 'EXPORT_PATCHES', 'LOCAL_COMMITS', 'PULL_REQUESTS'));
-- Which linked repositories build on others: upstream and downstream repository IDs, gate kinds,
-- Go module and version; example [{"upstream":"repo-1","downstream":"repo-2","kinds":["UPSTREAM_MERGE"],
-- "module":"","version":""}].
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
