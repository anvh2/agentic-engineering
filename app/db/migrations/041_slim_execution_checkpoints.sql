-- The execution checkpoint is rewritten on every heartbeat of a running turn.
-- The context snapshots it carried are written once, when the execution is
-- prepared, so they move to their own column and are rewritten only when they
-- change. The values are moved, not dropped.
ALTER TABLE executions ADD COLUMN context_snapshots TEXT NOT NULL DEFAULT '' -- JSON object of the execution context built per duty; '' before preparation. Example {"ASSIGNEE":{"agentId":"..."}}.
  CONSTRAINT chk_executions_context_snapshots CHECK (context_snapshots = '' OR json_valid(context_snapshots));

UPDATE executions
SET context_snapshots = json_extract(checkpoint, '$.contextSnapshots'),
    checkpoint = json_remove(checkpoint, '$.contextSnapshots')
WHERE json_type(checkpoint, '$.contextSnapshots') = 'object';

UPDATE executions
SET checkpoint = json_remove(checkpoint, '$.contextSnapshots')
WHERE json_type(checkpoint, '$.contextSnapshots') IS NOT NULL;

-- Nothing reads the issue-to-objective links: each one is the execution's
-- objective_id or an objective in its checkpoint history.
DROP TABLE issue_conversation_objectives;
