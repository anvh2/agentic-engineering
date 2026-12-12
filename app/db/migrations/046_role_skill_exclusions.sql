-- Team module: a role's saved skill exclusions are always read and replaced as
-- a set per (role, harness), so they live on the role as {"CLAUDE":[...],"CODEX":[...]}
-- instead of a row per skill.
-- Skills the Director excluded for this role, per harness; keys CLAUDE and CODEX, values sorted skill names;
-- example {"CLAUDE":["deploy"],"CODEX":[]}.
ALTER TABLE roles ADD COLUMN skill_exclusions TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(skill_exclusions));

UPDATE roles SET skill_exclusions = coalesce((
  SELECT json_group_object(harness, json(skills)) FROM (
    SELECT harness, json_group_array(skill_name) AS skills FROM (
      SELECT harness, skill_name FROM role_skill_preferences WHERE role_name = roles.name ORDER BY harness, skill_name)
    GROUP BY harness)), '{}');

DROP TABLE role_skill_preferences;
