-- Team module: the skills a role excludes are configuration of the role, read
-- and replaced whole per harness, so they live on the role as one JSON document
-- ({"CLAUDE":["skill"],"CODEX":[]}) and follow it when it is renamed.
ALTER TABLE roles ADD COLUMN skill_exclusions TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(skill_exclusions)); -- Skills excluded for the role by harness; example {"CLAUDE":["pdf"],"CODEX":[]}, each value is a skill name.

UPDATE roles SET skill_exclusions = (
  SELECT json_group_object(harness, json(skills)) FROM (
    SELECT harness, json_group_array(skill_name) AS skills FROM (
      SELECT harness, skill_name FROM role_skill_preferences p WHERE p.role_name = roles.name ORDER BY skill_name
    ) GROUP BY harness
  )
) WHERE EXISTS (SELECT 1 FROM role_skill_preferences p WHERE p.role_name = roles.name);

DROP TABLE role_skill_preferences;

-- Knowledge module: one table for what the Director keeps. A DOCUMENT is
-- published knowledge, a DRAFT awaits approval, and the one SOURCE row names
-- the engineering-knowledge pack that was selected so it is loaded again at the
-- next start. The content of a SOURCE is a JSON document, the rest is Markdown.
CREATE TABLE knowledge (
  type    TEXT NOT NULL, -- DOCUMENT, DRAFT or SOURCE; example 'DOCUMENT'.
  name    TEXT NOT NULL, -- Document title or source-qualified draft key; 'selected' for the source; example 'Release checklist'.
  content TEXT NOT NULL, -- Markdown of a document or draft; JSON {"root":"/knowledge","repository":"","ref":"main","manifest":"manifest.json"} of the source.
  CONSTRAINT pk_knowledge PRIMARY KEY (type, name),
  CONSTRAINT chk_knowledge_type CHECK (type IN ('DOCUMENT', 'DRAFT', 'SOURCE')),
  CONSTRAINT chk_knowledge_source CHECK (type <> 'SOURCE' OR (name = 'selected' AND json_valid(content)))
);

INSERT INTO knowledge(type, name, content) SELECT kind, name, content FROM global_knowledge;

INSERT INTO knowledge(type, name, content)
  SELECT 'SOURCE', 'selected', json_object('root', root, 'repository', repository, 'ref', ref, 'manifest', manifest)
  FROM knowledge_source;

DROP TABLE global_knowledge;
DROP TABLE knowledge_source;
