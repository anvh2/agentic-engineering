-- Preserve requirements as description text; review history is not rewritten.
UPDATE issues
SET description = CASE
  WHEN trim(acceptance_criteria, char(9,10,11,12,13,32,133,160,5760,8192,8193,8194,8195,8196,8197,8198,8199,8200,8201,8202,8232,8233,8239,8287,12288)) = '' OR instr(description, acceptance_criteria) > 0
  THEN description
  ELSE description || CASE WHEN description = '' THEN '' ELSE char(10)||char(10) END || '## Acceptance criteria' || char(10)||char(10) || acceptance_criteria
END;
UPDATE issues SET record = json_remove(json_set(record, '$.description', description), '$.criteria');
UPDATE objectives
SET description = CASE
  WHEN trim(acceptance_criteria, char(9,10,11,12,13,32,133,160,5760,8192,8193,8194,8195,8196,8197,8198,8199,8200,8201,8202,8232,8233,8239,8287,12288)) = '' OR instr(description, acceptance_criteria) > 0
  THEN description
  ELSE description || CASE WHEN description = '' THEN '' ELSE char(10)||char(10) END || '## Acceptance criteria' || char(10)||char(10) || acceptance_criteria
END;
UPDATE objectives
SET description = CASE
  WHEN trim((SELECT coalesce(json_extract(e.checkpoint, '$.request.acceptanceCriteria'), '') FROM executions e WHERE e.objective_id = objectives.id), char(9,10,11,12,13,32,133,160,5760,8192,8193,8194,8195,8196,8197,8198,8199,8200,8201,8202,8232,8233,8239,8287,12288)) = '' OR instr(description, (SELECT coalesce(json_extract(e.checkpoint, '$.request.acceptanceCriteria'), '') FROM executions e WHERE e.objective_id = objectives.id)) > 0
  THEN description
  ELSE description || CASE WHEN description = '' THEN '' ELSE char(10)||char(10) END || '## Acceptance criteria' || char(10)||char(10) || (SELECT coalesce(json_extract(e.checkpoint, '$.request.acceptanceCriteria'), '') FROM executions e WHERE e.objective_id = objectives.id) END WHERE id IN (SELECT objective_id FROM executions WHERE phase <> 'ACCEPTED');
UPDATE executions SET checkpoint = json_remove(json_set(checkpoint, '$.request.description', CASE WHEN trim(coalesce(json_extract(checkpoint, '$.request.acceptanceCriteria'), ''), char(9,10,11,12,13,32,133,160,5760,8192,8193,8194,8195,8196,8197,8198,8199,8200,8201,8202,8232,8233,8239,8287,12288)) = '' OR instr(coalesce(json_extract(checkpoint, '$.request.description'), ''), coalesce(json_extract(checkpoint, '$.request.acceptanceCriteria'), '')) > 0 THEN coalesce(json_extract(checkpoint, '$.request.description'), '') ELSE coalesce(json_extract(checkpoint, '$.request.description'), '') || CASE WHEN coalesce(json_extract(checkpoint, '$.request.description'), '') = '' THEN '' ELSE char(10)||char(10) END || '## Acceptance criteria' || char(10)||char(10) || coalesce(json_extract(checkpoint, '$.request.acceptanceCriteria'), '') END), '$.request.acceptanceCriteria') WHERE phase <> 'ACCEPTED';
ALTER TABLE issues DROP COLUMN acceptance_criteria;
ALTER TABLE objectives DROP COLUMN acceptance_criteria;
