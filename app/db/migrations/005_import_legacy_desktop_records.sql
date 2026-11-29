-- Import the original JSON-only desktop tables into the relational schema documented in 004_desktop_records.sql.
-- Old tables are retained as recovery evidence. This migration is applied only when desktop_agents and desktop_issues exist.
-- Legacy status/priority labels are normalized to UPPER_SNAKE_CASE in both relational columns and the compatibility record.

INSERT INTO agents (
  uid, status, username, name, role, harness, model, knowledge_root,
  languages, assigned, configuration, updated_at
)
SELECT old.id,
       'ACTIVE',
       COALESCE(NULLIF(json_extract(old.profile, '$.username'), ''), NULLIF(json_extract(old.profile, '$.handle'), ''), old.id),
       COALESCE(json_extract(old.profile, '$.name'), ''),
       COALESCE(json_extract(old.profile, '$.role'), ''),
       COALESCE(json_extract(old.profile, '$.harness'), ''),
       COALESCE(json_extract(old.profile, '$.model'), ''),
       COALESCE(json_extract(old.profile, '$.knowledgeRoot'), ''),
       COALESCE(json_extract(old.profile, '$.languages'), '[]'),
       COALESCE(json_extract(old.profile, '$.assigned'), '[]'),
       json_set(old.profile, '$.username', COALESCE(NULLIF(json_extract(old.profile, '$.username'), ''), NULLIF(json_extract(old.profile, '$.handle'), ''), old.id)),
       strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
FROM desktop_agents AS old
WHERE NOT EXISTS (SELECT 1 FROM agents WHERE uid = old.id);

INSERT INTO issues (
  uid, issue_key, project_id, title, description, acceptance_criteria,
  assignee_id, reviewer_id, repository_id, priority, status,
  created_at, updated_at, record
)
SELECT old.id,
       COALESCE(json_extract(old.record, '$.issueKey'), ''),
       CASE WHEN EXISTS (SELECT 1 FROM projects WHERE id = json_extract(old.record, '$.project'))
            THEN json_extract(old.record, '$.project') ELSE NULL END,
       COALESCE(json_extract(old.record, '$.title'), ''),
       COALESCE(json_extract(old.record, '$.description'), ''),
       COALESCE(json_extract(old.record, '$.criteria'), ''),
       (SELECT id FROM agents WHERE uid = json_extract(old.record, '$.assignee') OR username = json_extract(old.record, '$.assignee') LIMIT 1),
       (SELECT id FROM agents WHERE uid = json_extract(old.record, '$.reviewer') OR username = json_extract(old.record, '$.reviewer') LIMIT 1),
       CASE WHEN EXISTS (SELECT 1 FROM repositories WHERE id = json_extract(old.record, '$.repository'))
            THEN json_extract(old.record, '$.repository') ELSE NULL END,
       CASE UPPER(REPLACE(TRIM(COALESCE(json_extract(old.record, '$.priority'), 'NO_PRIORITY')), ' ', '_'))
         WHEN 'URGENT' THEN 'URGENT' WHEN 'HIGH' THEN 'HIGH' WHEN 'MEDIUM' THEN 'MEDIUM'
         WHEN 'LOW' THEN 'LOW' WHEN 'LOWEST' THEN 'LOWEST' WHEN 'NO_PRIORITY' THEN 'NO_PRIORITY'
         ELSE UPPER(REPLACE(TRIM(json_extract(old.record, '$.priority')), ' ', '_')) END,
       CASE UPPER(REPLACE(TRIM(COALESCE(json_extract(old.record, '$.status'), 'BACKLOG')), ' ', '_'))
         WHEN 'BACKLOG' THEN 'BACKLOG' WHEN 'TODO' THEN 'TODO' WHEN 'IN_PROGRESS' THEN 'IN_PROGRESS'
         WHEN 'IN_REVIEW' THEN 'IN_REVIEW' WHEN 'DONE' THEN 'DONE'
         ELSE UPPER(REPLACE(TRIM(json_extract(old.record, '$.status')), ' ', '_')) END,
       COALESCE(json_extract(old.record, '$.createdAt'), strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
       strftime('%Y-%m-%dT%H:%M:%fZ', 'now'),
       json_set(old.record,
         '$.assignee', COALESCE((SELECT uid FROM agents WHERE uid = json_extract(old.record, '$.assignee') OR username = json_extract(old.record, '$.assignee') LIMIT 1), json_extract(old.record, '$.assignee')),
         '$.reviewer', COALESCE((SELECT uid FROM agents WHERE uid = json_extract(old.record, '$.reviewer') OR username = json_extract(old.record, '$.reviewer') LIMIT 1), json_extract(old.record, '$.reviewer')),
         '$.status', CASE UPPER(REPLACE(TRIM(COALESCE(json_extract(old.record, '$.status'), 'BACKLOG')), ' ', '_'))
           WHEN 'BACKLOG' THEN 'BACKLOG' WHEN 'TODO' THEN 'TODO' WHEN 'IN_PROGRESS' THEN 'IN_PROGRESS'
           WHEN 'IN_REVIEW' THEN 'IN_REVIEW' WHEN 'DONE' THEN 'DONE'
           ELSE UPPER(REPLACE(TRIM(json_extract(old.record, '$.status')), ' ', '_')) END,
         '$.priority', CASE UPPER(REPLACE(TRIM(COALESCE(json_extract(old.record, '$.priority'), 'NO_PRIORITY')), ' ', '_'))
           WHEN 'URGENT' THEN 'URGENT' WHEN 'HIGH' THEN 'HIGH' WHEN 'MEDIUM' THEN 'MEDIUM'
           WHEN 'LOW' THEN 'LOW' WHEN 'LOWEST' THEN 'LOWEST' WHEN 'NO_PRIORITY' THEN 'NO_PRIORITY'
           ELSE UPPER(REPLACE(TRIM(json_extract(old.record, '$.priority')), ' ', '_')) END)
FROM desktop_issues AS old
WHERE NOT EXISTS (SELECT 1 FROM issues WHERE uid = old.id);

INSERT INTO issue_comments (issue_id, seq, actor, body, created_at)
SELECT issue.id, CAST(comment.key AS INTEGER) + 1, 'Director',
       COALESCE(json_extract(comment.value, '$.body'), ''),
       COALESCE(json_extract(comment.value, '$.at'), issue.created_at)
FROM desktop_issues AS old
JOIN issues AS issue ON issue.uid = old.id
JOIN json_each(old.record, '$.comments') AS comment
WHERE NOT EXISTS (SELECT 1 FROM issue_comments WHERE issue_id = issue.id AND seq = CAST(comment.key AS INTEGER) + 1);

INSERT INTO issue_activities (issue_id, seq, kind, actor, summary, created_at)
SELECT issue.id, 1, 'CREATED', 'Director', 'Issue imported from legacy desktop storage', issue.created_at
FROM desktop_issues AS old
JOIN issues AS issue ON issue.uid = old.id
WHERE NOT EXISTS (SELECT 1 FROM issue_activities WHERE issue_id = issue.id AND seq = 1);

INSERT INTO agent_run_snapshots (run_id, agent_id, configuration, created_at)
SELECT legacy.run_id, agent.id, legacy.profile, strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
FROM desktop_agent_snapshots AS legacy
JOIN agents AS agent ON agent.uid = legacy.agent_id OR agent.username = legacy.agent_id
JOIN turns AS turn ON turn.id = legacy.run_id
WHERE NOT EXISTS (
  SELECT 1 FROM agent_run_snapshots AS current
  WHERE current.run_id = legacy.run_id AND current.agent_id = agent.id
);
