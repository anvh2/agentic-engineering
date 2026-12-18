-- What an issue's execution works on. JSON, example
-- {"repository_ids":[2],"base_branch":"release/1.4"}. An empty object keeps
-- the earlier behaviour: every linked repository, each from its current HEAD.
ALTER TABLE issues ADD COLUMN scope TEXT NOT NULL DEFAULT '{}'
  CONSTRAINT chk_issues_scope CHECK(json_valid(scope) AND json_type(scope) = 'object');
