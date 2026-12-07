-- An issue conversation is independent of the current execution objective.
-- Its public uid is the issue uid; the conversation namespace is distinct.
CREATE TABLE issue_conversations (
  issue_id INTEGER PRIMARY KEY REFERENCES issues(id) ON DELETE CASCADE,
  uid TEXT NOT NULL UNIQUE,
  created_at TEXT NOT NULL
);

-- Retain objective history without copying collaboration messages.
CREATE TABLE issue_conversation_objectives (
  issue_id INTEGER NOT NULL REFERENCES issue_conversations(issue_id) ON DELETE CASCADE,
  objective_id TEXT NOT NULL UNIQUE REFERENCES objectives(id),
  PRIMARY KEY (issue_id, objective_id)
);

-- Recover conversations for existing executions, including their current objective.
INSERT INTO issue_conversations(issue_id, uid, created_at)
SELECT i.id, i.uid, e.created_at FROM executions e JOIN issues i ON i.id = e.issue_id;

INSERT INTO issue_conversation_objectives(issue_id, objective_id)
SELECT issue_id, objective_id FROM executions WHERE objective_id IS NOT NULL AND objective_id <> '';

-- Older objectives can be recovered through durable turn-to-attempt bindings.
INSERT INTO issue_conversation_objectives(issue_id, objective_id)
SELECT DISTINCT e.issue_id, p.objective_id
FROM execution_runs r
JOIN execution_attempts a ON a.id = r.attempt_id
JOIN executions e ON e.id = a.execution_id
JOIN turns t ON t.id = r.turn_id
JOIN sessions s ON s.id = t.session_id
JOIN participants p ON p.id = s.participant_id
WHERE NOT EXISTS (
  SELECT 1 FROM issue_conversation_objectives l
  WHERE l.issue_id = e.issue_id AND l.objective_id = p.objective_id
);
