-- An issue has one worktree per repository, shared by both participants. Open
-- executions continue in the assignee's worktrees; the reviewer's stay on disk.
-- Accepted executions are history and are not rewritten.
UPDATE executions
SET checkpoint = json_remove(
  json_set(checkpoint, '$.checkouts', json(coalesce(json_extract(checkpoint, '$.assignee.checkouts'), '[]'))),
  '$.assignee.checkouts', '$.reviewer.checkouts')
WHERE phase <> 'ACCEPTED';
-- A native session is bound to its directory, so the reviewer's next turn starts
-- a new session in the shared worktree.
UPDATE participants
SET workdir = (SELECT a.workdir FROM participants a WHERE a.objective_id = participants.objective_id AND a.duty = 'ASSIGNEE')
WHERE duty = 'REVIEWER'
  AND objective_id IN (SELECT objective_id FROM executions WHERE phase <> 'ACCEPTED')
  AND EXISTS (SELECT 1 FROM participants a WHERE a.objective_id = participants.objective_id AND a.duty = 'ASSIGNEE');
