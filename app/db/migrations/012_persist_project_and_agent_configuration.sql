-- Human-facing prefix used when assigning issue keys within one project; example 'AEP'.
ALTER TABLE working_projects ADD COLUMN issue_prefix TEXT NOT NULL DEFAULT '';
-- Project technology and instruction profile; example {"application":"desktop","languages":"go,typescript"}.
ALTER TABLE working_projects ADD COLUMN profile TEXT NOT NULL DEFAULT '{}'
  CONSTRAINT chk_working_projects_profile CHECK(json_valid(profile));
-- Repository discovery roots mapped to linked repository IDs; example {"/src":["repository-1"]}.
ALTER TABLE working_projects ADD COLUMN sources TEXT NOT NULL DEFAULT '{}'
  CONSTRAINT chk_working_projects_sources CHECK(json_valid(sources));
-- Project tool enablement and non-secret usage notes; example {"git":{"enabled":true,"notes":"read-only inspection"}}.
ALTER TABLE working_projects ADD COLUMN tools TEXT NOT NULL DEFAULT '{}'
  CONSTRAINT chk_working_projects_tools CHECK(json_valid(tools));
-- Named execution environment references without credentials; example [{"name":"QA","access":"Read-only","target":"cluster-a","tools":"kubectl"}].
ALTER TABLE working_projects ADD COLUMN environments TEXT NOT NULL DEFAULT '[]'
  CONSTRAINT chk_working_projects_environments CHECK(json_valid(environments));

-- Manifest group IDs assigned to an agent; example ["quality","development"].
ALTER TABLE agents ADD COLUMN assigned_groups TEXT NOT NULL DEFAULT '[]'
  CONSTRAINT chk_agents_assigned_groups CHECK(json_valid(assigned_groups));
