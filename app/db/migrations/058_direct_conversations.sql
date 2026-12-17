-- A direct chat holds as many conversations as the Owner starts for an agent
-- and project scope. Only an issue and a harness console keep exactly one
-- conversation per scope; an AGENT conversation is told apart by its id, and
-- its title and archive state live in its metadata.

DROP INDEX uq_conversations_scope;
CREATE UNIQUE INDEX uq_conversations_scope ON conversations(type, ref_id, ifnull(project_id, 0)) WHERE type <> 'AGENT';
CREATE INDEX idx_conversations_agent_scope ON conversations(ref_id, ifnull(project_id, 0), updated_at) WHERE type = 'AGENT';
