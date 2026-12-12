-- ADR-014: the issue is the only source of requirements and assignment, and the
-- execution and its attempts the only source of lifecycle. The one task of each
-- objective repeated both, so it is removed. Executions keep their history; the
-- handoff the task summarised stays in the messages and in the execution view.

-- The execution view showed the task summary as the submitted work.
UPDATE executions
SET checkpoint = json_set(checkpoint, '$.view.submission',
  (SELECT t.summary FROM tasks t WHERE t.objective_id = executions.objective_id ORDER BY t.created_at, t.id LIMIT 1))
WHERE objective_id IS NOT NULL
  AND json_type(checkpoint, '$.view') = 'object'
  AND EXISTS (SELECT 1 FROM tasks t WHERE t.objective_id = executions.objective_id AND t.summary <> '');

-- Acceptance no longer compares the task revision with the submitted one.
UPDATE executions
SET checkpoint = json_remove(checkpoint, '$.submittedRevision')
WHERE json_type(checkpoint, '$.submittedRevision') IS NOT NULL;

-- Acceptance now settles the objective in the same transaction. An accepted task
-- whose objective was left open is settled here, as recovery used to do.
UPDATE sessions
SET state = 'CLOSED', closed_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
WHERE state = 'ACTIVE'
  AND participant_id IN (
    SELECT p.id FROM participants p JOIN objectives o ON o.id = p.objective_id
    WHERE o.status = 'ACTIVE' AND EXISTS (SELECT 1 FROM tasks t WHERE t.objective_id = o.id AND t.status = 'ACCEPTED'));
UPDATE objectives
SET status = 'DONE', updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
WHERE status = 'ACTIVE'
  AND EXISTS (SELECT 1 FROM tasks t WHERE t.objective_id = objectives.id AND t.status = 'ACCEPTED');

DROP INDEX idx_tasks_objective_id;
DROP TABLE tasks;
